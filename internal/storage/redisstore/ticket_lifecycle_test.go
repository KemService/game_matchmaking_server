//go:build integration

package redisstore

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestRotateAndClaimTickets(t *testing.T) {
	addr := os.Getenv("MM_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("requires disposable Redis")
	}
	store := New(Options{Addr: addr})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	const ttl = 6 * time.Second
	suffix := fmt.Sprint(time.Now().UnixNano())
	a, b := "a-"+suffix, "b-"+suffix
	oldOM, newOM, otherOM := "old-"+suffix, "new-"+suffix, "other-"+suffix
	for _, ref := range []TicketRef{{ID: a, OMID: oldOM}, {ID: b, OMID: otherOM}} {
		ok, err := store.AcquireUserTicket(ctx, "game", ref.ID, ref.ID, ttl)
		if !ok || err != nil {
			t.Fatalf("acquire: %v %v", ok, err)
		}
		if err := store.SaveTicketHash(ctx, ref.ID, map[string]string{"state": "queued", "om_ticket_id": ref.OMID, "queued_at": "42"}, ttl); err != nil {
			t.Fatal(err)
		}
		if err := store.SetOMTicketMapping(ctx, ref.OMID, ref.ID, ttl); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(3 * time.Second)
	ok, err := store.RotateQueuedTicket(ctx, a, "game", a, oldOM, newOM, ttl)
	if !ok || err != nil {
		t.Fatalf("rotate: %v %v", ok, err)
	}
	ok, err = store.TransitionTickets(ctx, []TicketRef{{ID: a, OMID: oldOM}, {ID: b, OMID: otherOM}}, "queued", "allocating")
	if ok || err != nil {
		t.Fatalf("claimed stale proposal: %v %v", ok, err)
	}
	other, err := store.GetTicketHash(ctx, b)
	if err != nil || other["state"] != "queued" {
		t.Fatalf("partial claim: %v", err)
	}
	time.Sleep(4 * time.Second)
	fresh, err := store.GetTicketHash(ctx, a)
	if err != nil || fresh["queued_at"] != "42" || fresh["om_ticket_id"] != newOM {
		t.Fatalf("renewed ticket lost: %v", err)
	}
	ref := []TicketRef{{ID: a, OMID: newOM}}
	ok, err = store.TransitionTickets(ctx, ref, "queued", "allocating")
	if !ok || err != nil {
		t.Fatalf("current proposal was not claimed: %v %v", ok, err)
	}
	ok, err = store.TransitionTickets(ctx, ref, "queued", "closed")
	if ok || err != nil {
		t.Fatalf("cancellation overwrote allocation: %v %v", ok, err)
	}
	ok, err = store.RotateQueuedTicket(ctx, a, "game", a, newOM, "later-"+suffix, ttl)
	if ok || err != nil {
		t.Fatalf("rotation overwrote allocation: %v %v", ok, err)
	}
}
