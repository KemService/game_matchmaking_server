package frontend

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/alicebob/miniredis/v2"
)

func TestInviteCodesAcrossFrontends(t *testing.T) {
	redis := miniredis.RunT(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	frontends := make([]*Server, 2)
	for i := range frontends {
		store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
		t.Cleanup(func() {
			if err := store.Close(); err != nil {
				t.Error(err)
			}
		})
		frontends[i] = &Server{redis: store}
	}
	// Leave exactly one sequence at the minimum encoded length.
	if err := redis.Set("mm:invite:sequence:C:game", "46654"); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var codes [2]string
	for i, server := range frontends {
		wg.Go(func() {
			code, err := server.newInviteCode(ctx, "game", customInvitePrefix)
			if err != nil {
				t.Error(err)
				return
			}
			codes[i] = strings.ToLower(code)
		})
	}
	wg.Wait()

	got := make(map[string]bool)
	for _, code := range codes {
		normalized, ok := normalizeInviteCode(code, customInvitePrefix)
		if !ok {
			t.Fatalf("invalid generated code format or lowercase normalization: length %d", len(code))
		}
		got[normalized[:len(normalized)-inviteSuffixLength]] = true
	}
	if !got["CZZZ"] || !got["C1000"] {
		t.Fatal("expected distinct counters on either side of the length boundary")
	}

	firstTeam, err := frontends[1].newInviteCode(ctx, "game", teamInvitePrefix)
	if err != nil {
		t.Fatal(err)
	}
	if len(firstTeam) != inviteMinLength || !strings.HasPrefix(firstTeam, "T001") {
		t.Fatal("expected an independent Team Match counter")
	}
}

func TestInviteCodeFormatWithIdenticalSuffix(t *testing.T) {
	first := formatInviteCode(customInvitePrefix, 1, 0)
	second := formatInviteCode(customInvitePrefix, 2, 0)
	if first != "C0010000" || second != "C0020000" {
		t.Fatal("expected zero-padded counters and four zero-padded suffix characters")
	}
}
