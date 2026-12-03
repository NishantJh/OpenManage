package main

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// Turning tracking off must not leave stays open: they end at the last time they were refreshed.
func TestCloseOpenStaysWhenTrackingOff(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	p := phone(8)
	t0 := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	tickStays(t, a, true, ids["AP1"], p, t0)
	tickStays(t, a, true, ids["AP1"], p, t0.Add(10*time.Minute))
	a.closeOpenStays(context.Background())
	st := storedStays(t, a)
	if len(st) != 1 || st[0].Ended == nil || !st[0].Ended.Equal(t0.Add(10*time.Minute)) {
		t.Fatalf("stay must end at its last refresh: %+v", st)
	}
}

// An open stay that was not refreshed (stopped app or batch) counts at most the unseen timeout.
func TestOpenStayTimeIsCapped(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	p := phone(9)
	t0 := time.Now().Add(-5 * time.Hour).Truncate(time.Second)
	tickStays(t, a, true, ids["AP1"], p, t0)
	tickStays(t, a, true, ids["AP1"], p, t0.Add(10*time.Minute))
	now := time.Now()
	resp, err := a.roomStays(context.Background(), now.Add(-24*time.Hour), now, now, "")
	if err != nil {
		t.Fatal(err)
	}
	// 10 minutes refreshed plus the 15 minute timeout (the poll interval is 300 s here).
	if len(resp.Rooms) != 1 || resp.Rooms[0].Seconds != 1500 {
		t.Fatalf("%+v", resp.Rooms)
	}
}

// A save that turns publishing off while moving the broker is refused until the old topics are
// cleared, so a failed clear can always be retried against the right broker.
func TestHomeAssistantRefusesMoveWhileDisabling(t *testing.T) {
	t.Parallel()
	a, _, _, adminID := haTestApp(t)
	ctx := context.Background()
	enableHA(t, a, adminID)
	a.publishRoomPresence(ctx, time.Minute, time.Now())
	if rec := putHA(t, a, adminID, `{"enabled":false,"host":"other.local"}`); rec.Code != http.StatusConflict {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if s, _ := a.loadHASettings(ctx); !s.Enabled || s.Host != "ha.local" || len(s.PublishedRooms) != 2 {
		t.Fatalf("a refused save changes nothing: %+v", s)
	}
	if rec := putHA(t, a, adminID, `{"enabled":false}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := putHA(t, a, adminID, `{"host":"other.local"}`); rec.Code != http.StatusOK {
		t.Fatalf("once cleared the broker may change: %d %s", rec.Code, rec.Body)
	}
}
