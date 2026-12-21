package redisstore

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestStore(t *testing.T) (*Store, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close redis client: %v", err)
		}
	})
	return NewWithClient(client), mr
}

func TestUserTicketLockSetNX(t *testing.T) {
	store, mr := newTestStore(t)
	ctx := context.Background()
	ttl := 900 * time.Second

	ok, err := store.AcquireUserTicket(ctx, "game_demo_1v1", "u_101", "tkt_first", ttl)
	if err != nil || !ok {
		t.Fatalf("first acquire: ok=%v err=%v", ok, err)
	}
	ok, err = store.AcquireUserTicket(ctx, "game_demo_1v1", "u_101", "tkt_second", ttl)
	if err != nil {
		t.Fatalf("second acquire: %v", err)
	}
	if ok {
		t.Fatal("second acquire succeeded, SET NX should reject it")
	}
	got, err := store.GetUserTicket(ctx, "game_demo_1v1", "u_101")
	if err != nil || got != "tkt_first" {
		t.Fatalf("lock value = %q, err=%v", got, err)
	}
	if gotTTL := mr.TTL(KeyUserTicket("game_demo_1v1", "u_101")); gotTTL != ttl {
		t.Errorf("lock ttl = %v, want %v", gotTTL, ttl)
	}
}

func TestReleaseUserTicketOnlyWhenValueMatches(t *testing.T) {
	store, _ := newTestStore(t)
	ctx := context.Background()

	if _, err := store.AcquireUserTicket(ctx, "g", "u", "tkt_current", time.Minute); err != nil {
		t.Fatal(err)
	}
	released, err := store.ReleaseUserTicket(ctx, "g", "u", "tkt_old")
	if err != nil {
		t.Fatal(err)
	}
	if released {
		t.Fatal("released a lock owned by another ticket")
	}
	if got, err := store.GetUserTicket(ctx, "g", "u"); err != nil || got != "tkt_current" {
		t.Fatalf("lock value = %q, err=%v", got, err)
	}

	released, err = store.ReleaseUserTicket(ctx, "g", "u", "tkt_current")
	if err != nil || !released {
		t.Fatalf("release matching lock: released=%v err=%v", released, err)
	}
	if _, err := store.GetUserTicket(ctx, "g", "u"); err != ErrNotFound {
		t.Fatalf("lock still present: %v", err)
	}
}

func TestRateLimit(t *testing.T) {
	store, mr := newTestStore(t)
	ctx := context.Background()
	key := KeyRateLimitWSUser("u_101", 1797825600)

	for i := 1; i <= 3; i++ {
		count, allowed, err := store.RateLimit(ctx, key, 2)
		if err != nil {
			t.Fatal(err)
		}
		if count != int64(i) {
			t.Errorf("count = %d, want %d", count, i)
		}
		if want := i <= 2; allowed != want {
			t.Errorf("request %d allowed=%v, want %v", i, allowed, want)
		}
	}
	if ttl := mr.TTL(key); ttl != RateLimitTTLSeconds*time.Second {
		t.Errorf("rate limit ttl = %v, want %ds", ttl, RateLimitTTLSeconds)
	}

	mr.FastForward(RateLimitTTLSeconds*time.Second + time.Second)
	count, allowed, err := store.RateLimit(ctx, key, 2)
	if err != nil || count != 1 || !allowed {
		t.Fatalf("after expiry: count=%d allowed=%v err=%v", count, allowed, err)
	}
}

func TestCooldownHasTTL(t *testing.T) {
	store, mr := newTestStore(t)
	ctx := context.Background()

	if err := store.SetCooldown(ctx, "mock-gs-01", "health_timeout", 20*time.Second); err != nil {
		t.Fatal(err)
	}
	reason, remaining, active, err := store.Cooldown(ctx, "mock-gs-01")
	if err != nil || !active || reason != "health_timeout" {
		t.Fatalf("cooldown: reason=%q active=%v err=%v", reason, active, err)
	}
	if remaining <= 0 || remaining > 20*time.Second {
		t.Errorf("remaining = %v", remaining)
	}
	if ttl := mr.TTL(KeyServerCooldown("mock-gs-01")); ttl != 20*time.Second {
		t.Errorf("cooldown ttl = %v, want 20s", ttl)
	}

	mr.FastForward(21 * time.Second)
	_, _, active, err = store.Cooldown(ctx, "mock-gs-01")
	if err != nil || active {
		t.Fatalf("cooldown after ttl: active=%v err=%v", active, err)
	}
}

func TestKeyNames(t *testing.T) {
	cases := map[string]string{
		KeyGameConfig("game_demo_1v1"):                       "mm:cfg:game:game_demo_1v1",
		KeyTicket("tkt_1"):                                   "mm:ticket:tkt_1",
		KeyTicketOM("om1"):                                   "mm:ticket:om:om1",
		KeyUserTicket("g", "u"):                              "mm:user_ticket:g:u",
		KeyServerCooldown("s"):                               "mm:server:cooldown:s",
		KeyServerFailures("s"):                               "mm:server:failures:s",
		KeyServerHealth("s"):                                 "mm:server:health:s",
		KeyAdminSessionByHash("abc"):                         "mm:admin:session:abc",
		KeyAdminSessionsByUser("a"):                          "mm:admin:sessions_by_user:a",
		KeyAdminLoginFail("admin", "127.0.0.1"):              "mm:admin:login_fail:admin:127.0.0.1",
		KeyRateLimitWSIP("127.0.0.1", 120):                   "mm:ratelimit:ws_ip:127.0.0.1:2",
		KeyRateLimitWSUser("u", 179):                         "mm:ratelimit:ws_user:u:2",
		KeyRateLimitRegisterIP("127.0.0.1", 60):              "mm:ratelimit:register_ip:127.0.0.1:1",
		ChannelMatchResult("tkt_1"):                          "mm:match:result:tkt_1",
		QueueMember("game_demo_1v1", "duel", "ap-southeast"): "game_demo_1v1|duel|ap-southeast",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("key = %q, want %q", got, want)
		}
	}
	if SessionHash("token") != "3c469e9d6c5875d37a43f353d4f88e61fcf812c66eee3457465a40b0da4153e0" {
		t.Errorf("unexpected session hash %s", SessionHash("token"))
	}
}
