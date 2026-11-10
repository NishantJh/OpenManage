package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Tests of the opt-in stale-reservation removal rule. The router has one reservation, the
// printer aa:bb:cc:00:00:01 at 192.168.1.20.

const staleMAC, staleIP = "aa:bb:cc:00:00:01", "192.168.1.20"

func TestFindStaleCandidates(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	now := time.Now()
	cfg, err := parseUCIExport(autoTestExport)
	if err != nil {
		t.Fatal(err)
	}
	rt := ipamRouterInput{DeviceID: "r", Cfg: cfg}
	tracked := now.Add(-200 * 24 * time.Hour)
	old := map[string]time.Time{macSeenKey(key, staleMAC): now.Add(-90 * 24 * time.Hour)}
	if got := findStaleCandidates(rt, nil, key, old, &tracked, 60, now); len(got) != 1 || got[0].Res.IP != staleIP {
		t.Fatalf("stale candidates = %+v", got)
	}
	if got := findStaleCandidates(rt, nil, key, old, &tracked, 120, now); len(got) != 0 {
		t.Fatalf("seen within the window: %+v", got)
	}
	young := now.Add(-3 * 24 * time.Hour)
	if got := findStaleCandidates(rt, nil, key, map[string]time.Time{}, &young, 60, now); len(got) != 0 {
		t.Fatalf("young tracking must not count as unseen: %+v", got)
	}
	if got := findStaleCandidates(rt, nil, key, old, nil, 60, now); len(got) != 0 {
		t.Fatal("no tracking must find nothing")
	}
	live := []ipamObsInput{{DeviceID: "ap", Obs: ipamObservation{Neigh: []ipamNeighbour{{MAC: staleMAC, IP: "192.168.1.77"}}}}}
	if got := findStaleCandidates(rt, live, key, old, &tracked, 60, now); len(got) != 0 {
		t.Fatalf("live device flagged: %+v", got)
	}
	inUse := []ipamObsInput{{DeviceID: "ap", Obs: ipamObservation{Neigh: []ipamNeighbour{{MAC: "de:ad:be:ef:00:01", IP: staleIP}}}}}
	if got := findStaleCandidates(rt, inUse, key, old, &tracked, 60, now); len(got) != 0 {
		t.Fatalf("address in use flagged: %+v", got)
	}
}

func TestUndoPlanForRemoveReAdds(t *testing.T) {
	old := dhcpHostValues{Name: "printer", IP: staleIP, MACs: []string{staleMAC}}
	plan, ok := undoPlanFor(reservationStored{Op: reservationOpRemove, Section: "s1"}, reservationSecret{Old: &old})
	if !ok || plan.Op != reservationOpAdd || plan.Section != "s1" || plan.New == nil || plan.New.IP != staleIP {
		t.Fatalf("plan = %+v ok=%v", plan, ok)
	}
	if _, ok := undoPlanFor(reservationStored{Op: reservationOpRemove}, reservationSecret{}); ok {
		t.Fatal("undo without the old values")
	}
}

func (e *autoEnv) setStaleRule(enabled bool, days int) {
	e.t.Helper()
	if _, err := e.a.db.Exec(context.Background(), `INSERT INTO ipam_stale_rules(device_id,enabled,days) VALUES($1,$2,$3)
		ON CONFLICT (device_id) DO UPDATE SET enabled=EXCLUDED.enabled, days=EXCLUDED.days`, e.routerID, enabled, days); err != nil {
		e.t.Fatal(err)
	}
}

// track records that tracking began long ago, the printer was last seen lastSeen ago, and
// something else was seen just now (tracking is alive).
func (e *autoEnv) track(lastSeen time.Duration) {
	e.t.Helper()
	key, _ := encryptionKey()
	ctx := context.Background()
	_, _ = e.a.db.Exec(ctx, `DELETE FROM ipam_mac_seen`)
	for k, ls := range map[string]time.Time{
		macSeenKey(key, staleMAC):            time.Now().Add(-lastSeen),
		macSeenKey(key, "de:ad:be:ef:00:99"): time.Now(),
	} {
		if _, err := e.a.db.Exec(ctx, `INSERT INTO ipam_mac_seen(mac_key,first_seen,last_seen) VALUES($1,$2,$3)`, k, time.Now().Add(-300*24*time.Hour), ls); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *autoEnv) evalStale() { e.a.evaluateStaleRule(context.Background(), e.routerID, time.Now()) }

func TestStaleRuleRemovesAfterGraceAndUndoRestores(t *testing.T) {
	e := newAutoEnv(t)
	adminID := e.adminUser()
	e.track(90 * 24 * time.Hour)

	e.poll(nil, nil)
	e.evalStale() // rule off
	if len(e.items()) != 0 || e.callCount() != 0 {
		t.Fatalf("rule off did something: %+v", e.items())
	}
	e.setStaleRule(true, 60)
	e.setRule(true, autoRuleReservation, "") // the conflict rule must leave stale items alone
	for i := 0; i < 2; i++ {
		e.poll(nil, nil)
		e.evalStale()
		e.eval()
	}
	it := e.item(staleIP)
	if it.Status != autoStatusConfirming || it.Rule != autoRuleStaleRemoval || it.SeenCount < 2 || e.callCount() != 0 {
		t.Fatalf("before the grace period: %+v calls %v", it, e.f.calls)
	}
	if _, err := e.a.db.Exec(context.Background(), `UPDATE ipam_auto_changes SET created_at=NOW()-INTERVAL '2 days'`); err != nil {
		t.Fatal(err)
	}
	e.poll(nil, nil)
	e.evalStale()
	it = e.item(staleIP)
	if it.Status != autoStatusApplied || it.ChangeID == nil || it.MACHint != maskMAC(staleMAC) {
		t.Fatalf("item = %+v", it)
	}
	if e.hostFor(staleMAC) != nil || len(readFake(t, e.f)) != 0 || !e.f.confirmed {
		t.Fatalf("reservation still there: %+v", readFake(t, e.f))
	}
	if !hasAction(e.auditActions(), "ipam.auto.applied") {
		t.Fatalf("audit = %v", e.auditActions())
	}
	e.assertNoMAC()

	// Not retried, even though the snapshot still lists it.
	calls := e.callCount()
	e.poll(nil, nil)
	e.evalStale()
	if e.callCount() != calls {
		t.Fatal("a second removal was attempted")
	}

	// Undo puts it back.
	req := asRole(adminReq(http.MethodPost, "/x", "{}", fmt.Sprint(it.ID)), "admin")
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: "admin"}))
	rr := httptest.NewRecorder()
	e.a.undoAutoChange(rr, req)
	if rr.Code != http.StatusOK || strings.Contains(strings.ToLower(rr.Body.String()), staleMAC) {
		t.Fatalf("undo: %d %s", rr.Code, rr.Body.String())
	}
	if h := e.hostFor(staleMAC); h == nil || h.IP != staleIP || e.item(staleIP).Status != autoStatusUndone {
		t.Fatalf("not restored: %+v %+v", readFake(t, e.f), e.item(staleIP))
	}
}

func TestStaleRuleLeavesReturningDeviceAlone(t *testing.T) {
	e := newAutoEnv(t)
	e.setStaleRule(true, 60)
	e.track(90 * 24 * time.Hour)
	e.poll(nil, nil)
	e.evalStale()
	if len(e.items()) != 1 {
		t.Fatalf("items = %+v", e.items())
	}
	e.track(2 * time.Hour) // the device came back
	e.poll(nil, nil)
	e.evalStale()
	if len(e.items()) != 0 || e.callCount() != 0 {
		t.Fatalf("returning device kept: %+v", e.items())
	}
}

func TestStaleRuleNeedsLiveTrackingAndFreshPolls(t *testing.T) {
	e := newAutoEnv(t)
	e.setStaleRule(true, 60)
	e.track(90 * 24 * time.Hour)
	if _, err := e.a.db.Exec(context.Background(), `UPDATE ipam_mac_seen SET last_seen=NOW()-INTERVAL '3 hours' WHERE last_seen > NOW()-INTERVAL '1 day'`); err != nil {
		t.Fatal(err)
	}
	e.poll(nil, nil)
	e.evalStale()
	if len(e.items()) != 0 {
		t.Fatalf("tracking was idle but the rule looked: %+v", e.items())
	}
	e.track(90 * 24 * time.Hour)
	e.a.ipamObs.set(e.routerID, ipamObservation{ObservedAt: time.Now().Add(-time.Hour)}) // stale poll
	e.evalStale()
	if len(e.items()) != 0 {
		t.Fatalf("stale poll but the rule looked: %+v", e.items())
	}
}

func TestStaleRuleSettings(t *testing.T) {
	e := newAutoEnv(t)
	adminID := e.adminUser()
	put := func(role, body string) *httptest.ResponseRecorder {
		req := asRole(adminReq(http.MethodPut, "/x", body, e.routerID), role)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: role}))
		rr := httptest.NewRecorder()
		e.a.putStaleRule(rr, req)
		return rr
	}
	if rr := put("operator", `{"enabled":true,"days":60}`); rr.Code != http.StatusForbidden {
		t.Fatalf("operator: %d", rr.Code)
	}
	if rr := put("admin", `{"enabled":true,"days":3}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("days too low: %d", rr.Code)
	}
	if rr := put("admin", `{"enabled":true,"days":45}`); rr.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rr.Code, rr.Body.String())
	}
	var d int
	var on bool
	if err := e.a.db.QueryRow(context.Background(), `SELECT enabled, days FROM ipam_stale_rules WHERE device_id=$1`, e.routerID).Scan(&on, &d); err != nil || !on || d != 45 {
		t.Fatalf("saved = %v %d %v", on, d, err)
	}
	if !hasAction(e.auditActions(), "ipam.stale_rule.update") {
		t.Fatalf("audit = %v", e.auditActions())
	}
}
