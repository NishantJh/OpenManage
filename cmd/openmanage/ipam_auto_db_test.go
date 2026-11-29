package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// End-to-end tests of the automatic conflict rule (phase I3b) against PostgreSQL and a fake
// router served over SSH. The fixed-address device is de:ad:be:ef:00:07 at 192.168.1.120 in
// the pool 192.168.1.100-149; nothing may ever write that MAC to a log, audit event or item.

type autoEnv struct {
	t        *testing.T
	a        *app
	routerID string
	f        *fakeRouter
	base     time.Time
	tick     int
}

func newAutoEnv(t *testing.T) *autoEnv {
	t.Helper()
	fastApplyTiming(t)
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	router := ids["AP1"]
	if _, err := a.db.Exec(ctx, `UPDATE devices SET dhcp_host=TRUE, role='router' WHERE id=$1`, router); err != nil {
		t.Fatal(err)
	}
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	ct, err := sealSecret(key, []byte(autoTestExport), configSnapshotAAD(router))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext) VALUES($1,'d',$2,1,$3)`,
		router, len(autoTestExport), ct); err != nil {
		t.Fatal(err)
	}
	f := newPoolFakeRouter()
	open := startFakeRouterSSH(t, f)
	a.reservationDeps = func(context.Context, string) reservationDeps {
		return reservationDeps{open: open, snapshot: func(bool) string { return "" }}
	}
	return &autoEnv{t: t, a: a, routerID: router, f: f, base: time.Now().Add(-10 * time.Minute)}
}

func (e *autoEnv) setRule(enabled bool, action, dest string) {
	e.t.Helper()
	if _, err := e.a.db.Exec(context.Background(), `INSERT INTO ipam_auto_rules(device_id,enabled,action,notify_destination_id) VALUES($1,$2,$3,NULLIF($4,'')::uuid)
		ON CONFLICT (device_id) DO UPDATE SET enabled=EXCLUDED.enabled, action=EXCLUDED.action, notify_destination_id=EXCLUDED.notify_destination_id`,
		e.routerID, enabled, action, dest); err != nil {
		e.t.Fatal(err)
	}
}

type autoNeigh struct{ mac, ip string }

// poll records a client poll of the router (the cache the rule reads) and sets what a fresh
// poll over SSH will answer. leases are mac->ip.
func (e *autoEnv) poll(cachedLeases map[string]string, freshLeases map[string]string, neigh ...autoNeigh) {
	e.t.Helper()
	e.tick++
	obs := ipamObservation{ObservedAt: e.base.Add(time.Duration(e.tick) * time.Second)}
	var out strings.Builder
	out.WriteString("##leases\n##leaseips\n")
	for mac, ip := range freshLeases {
		fmt.Fprintf(&out, "%s %s\n", mac, ip)
	}
	out.WriteString("##neigh\n")
	for _, n := range neigh {
		obs.Neigh = append(obs.Neigh, ipamNeighbour{MAC: n.mac, IP: n.ip})
		fmt.Fprintf(&out, "%s %s\n", n.mac, n.ip)
	}
	for mac, ip := range cachedLeases {
		obs.Leases = append(obs.Leases, ipamLease{MAC: mac, IP: ip})
	}
	e.f.mu.Lock()
	e.f.pollOut = out.String()
	e.f.mu.Unlock()
	e.a.ipamObs.set(e.routerID, obs)
}

func (e *autoEnv) eval() { e.a.evaluateAutoRule(context.Background(), e.routerID, time.Now()) }

func (e *autoEnv) items() []autoItem {
	e.t.Helper()
	rows, err := e.a.db.Query(context.Background(), `SELECT `+autoItemColumns+` FROM ipam_auto_changes ORDER BY ip, id`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []autoItem
	for rows.Next() {
		var it autoItem
		if err := scanAutoItem(rows, &it); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, it)
	}
	return out
}

func (e *autoEnv) item(ip string) autoItem {
	e.t.Helper()
	for _, it := range e.items() {
		if it.IP == ip {
			return it
		}
	}
	e.t.Fatalf("no item for %s: %+v", ip, e.items())
	return autoItem{}
}

func (e *autoEnv) callCount() int {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	return len(e.f.calls)
}

func (e *autoEnv) staged() bool {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	for _, c := range e.f.calls {
		if c == "session create" {
			return true
		}
	}
	return false
}

func (e *autoEnv) hostFor(mac string) *dhcpHost {
	for _, h := range readFake(e.t, e.f) {
		for _, m := range h.MACs {
			if m == mac {
				h := h
				return &h
			}
		}
	}
	return nil
}

func (e *autoEnv) auditActions() []string {
	rows, err := e.a.db.Query(context.Background(), `SELECT action FROM audit_events ORDER BY id`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func hasAction(actions []string, want string) bool {
	for _, a := range actions {
		if a == want {
			return true
		}
	}
	return false
}

// assertNoMAC fails if the full MAC appears anywhere OpenManage stores or returns text.
func (e *autoEnv) assertNoMAC(extra ...string) {
	e.t.Helper()
	var db string
	err := e.a.db.QueryRow(context.Background(), `SELECT
		COALESCE((SELECT string_agg(details::text || action, ' ') FROM audit_events),'') || ' ' ||
		COALESCE((SELECT string_agg(row_to_json(c)::text, ' ') FROM ipam_auto_changes c),'') || ' ' ||
		COALESCE((SELECT string_agg(reservation_change::text || detail, ' ') FROM config_changes WHERE reservation_change IS NOT NULL),'')`).Scan(&db)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, text := range append([]string{db}, extra...) {
		low := strings.ToLower(text)
		if strings.Contains(low, autoFixedMAC) || strings.Contains(low, strings.ReplaceAll(autoFixedMAC, ":", "-")) || strings.Contains(low, "deadbeef0007") {
			e.t.Fatalf("a full MAC reached stored or logged text: %.300s", text)
		}
	}
}

func fixedNeigh() autoNeigh { return autoNeigh{autoFixedMAC, autoFixedIP} }

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

func TestAutoRuleOffDoesNothing(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	for round, setup := range []func(){func() {}, func() { e.setRule(false, autoRuleReservation, "") }} {
		setup()
		for i := 0; i < 3; i++ {
			e.poll(nil, nil, fixedNeigh())
			e.eval()
		}
		if len(e.items()) != 0 || e.callCount() != 0 || e.hostFor(autoFixedMAC) != nil {
			t.Fatalf("round %d: items %+v calls %v", round, e.items(), e.f.calls)
		}
	}
	var n int
	if err := e.a.db.QueryRow(context.Background(), `SELECT count(*) FROM config_changes WHERE reservation_change IS NOT NULL`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("config changes = %d %v", n, err)
	}
}

func TestAutoRuleIgnoresStaleOrMissingPolls(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	e.eval() // never polled
	e.a.ipamObs.set(e.routerID, ipamObservation{ObservedAt: time.Now().Add(-time.Hour), Neigh: []ipamNeighbour{{MAC: autoFixedMAC, IP: autoFixedIP}}})
	e.eval()
	e.eval()
	if len(e.items()) != 0 || e.callCount() != 0 {
		t.Fatalf("acted on unknown data: %+v %v", e.items(), e.f.calls)
	}
}

func TestAutoReservationForFixedIPInPool(t *testing.T) {
	t.Parallel()
	logs := captureLog(t)
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")

	e.poll(nil, nil, fixedNeigh())
	e.eval()
	if it := e.item(autoFixedIP); it.Status != autoStatusConfirming || e.callCount() != 0 {
		t.Fatalf("first sighting: %+v calls %v", it, e.f.calls)
	}
	e.eval() // the same poll again is not a second sighting
	if it := e.item(autoFixedIP); it.Status != autoStatusConfirming || e.callCount() != 0 {
		t.Fatalf("same poll counted twice: %+v", it)
	}
	e.poll(nil, nil, fixedNeigh())
	e.eval()

	it := e.item(autoFixedIP)
	if it.Status != autoStatusApplied || it.ChangeID == nil || it.AppliedAt == nil || it.MACHint != maskMAC(autoFixedMAC) || it.Rule != autoRuleReservation {
		t.Fatalf("item = %+v", it)
	}
	h := e.hostFor(autoFixedMAC)
	if h == nil || h.IP != autoFixedIP || !strings.HasPrefix(h.Section, reservationSectionPref) || len(readFake(t, e.f)) != 2 {
		t.Fatalf("router hosts = %+v", readFake(t, e.f))
	}
	if !e.f.confirmed || e.f.rolledBack {
		t.Fatal("the change was not confirmed through the rollback workflow")
	}
	if got := e.f.params["uci apply"]; !strings.Contains(got, `"rollback":true`) || !strings.Contains(got, `"timeout":60`) {
		t.Fatalf("apply params = %s", got)
	}
	actions := e.auditActions()
	for _, want := range []string{"device.dhcp_reservation.preview", "device.dhcp_reservation.applied", "ipam.auto.applied"} {
		if !hasAction(actions, want) {
			t.Errorf("missing audit action %s in %v", want, actions)
		}
	}
	var details string
	if err := e.a.db.QueryRow(context.Background(), `SELECT details::text FROM audit_events WHERE action='ipam.auto.applied'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{autoFixedIP, maskMAC(autoFixedMAC), `"rule": "reservation"`, `"automatic": true`, fmt.Sprintf(`"item_id": %d`, it.ID)} {
		if !strings.Contains(details, want) {
			t.Errorf("audit details lack %s: %s", want, details)
		}
	}

	// Idempotent: the snapshot is still old, so the device is still a candidate, but the
	// applied item stops a second change.
	calls := e.callCount()
	e.poll(nil, nil, fixedNeigh())
	e.eval()
	e.poll(nil, nil, fixedNeigh())
	e.eval()
	if e.callCount() != calls || len(readFake(t, e.f)) != 2 {
		t.Fatalf("a second change was made: calls %d -> %d", calls, e.callCount())
	}
	e.assertNoMAC(logs.String())
}

func TestAutoLiveLeaseWaitsAndNotifies(t *testing.T) {
	t.Parallel()
	logs := captureLog(t)
	e := newAutoEnv(t)
	var mu sync.Mutex
	var messages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		messages = append(messages, r.URL.Path+" "+string(body))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })
	oldTransport := chatTransport
	chatTransport = srv.Client().Transport
	t.Cleanup(func() { chatTransport = oldTransport })
	var dest string
	if err := e.a.db.QueryRow(context.Background(), `INSERT INTO chat_destinations(kind,label,secret_ciphertext) VALUES('telegram','family','\x00') RETURNING id::text`).Scan(&dest); err != nil {
		t.Fatal(err)
	}
	sealed, err := sealChatSecret(dest, chatSecret{BotToken: "123456:" + strings.Repeat("A", 35), ChatID: "12345"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.db.Exec(context.Background(), `UPDATE chat_destinations SET secret_ciphertext=$2 WHERE id=$1`, dest, sealed); err != nil {
		t.Fatal(err)
	}
	e.setRule(true, autoRuleReservation, dest)

	other := "11:22:33:44:55:66"
	for i := 0; i < 3; i++ {
		e.poll(map[string]string{other: autoFixedIP}, map[string]string{other: autoFixedIP}, fixedNeigh())
		e.eval()
	}
	it := e.item(autoFixedIP)
	if it.Status != autoStatusWaiting || it.Detail != autoWaitLease || it.NotifiedFor != autoStatusWaiting {
		t.Fatalf("item = %+v", it)
	}
	if e.callCount() != 0 || e.hostFor(autoFixedMAC) != nil {
		t.Fatalf("wrote while a live lease held the address: %v", e.f.calls)
	}
	mu.Lock()
	if len(messages) != 1 || !strings.Contains(messages[0], "/sendMessage") || !strings.Contains(messages[0], autoFixedIP) {
		t.Fatalf("notifications = %v", messages)
	}
	if strings.Contains(strings.ToLower(messages[0]), autoFixedMAC) || strings.Contains(strings.ToLower(messages[0]), other) {
		t.Fatalf("notification carries a MAC: %s", messages[0])
	}
	mu.Unlock()
	if !hasAction(e.auditActions(), "ipam.auto.waiting") {
		t.Fatalf("no waiting audit event: %v", e.auditActions())
	}

	// The cached poll shows no lease, but a fresh read of the router does: still no write.
	e.poll(nil, map[string]string{other: autoFixedIP}, fixedNeigh())
	e.eval()
	if e.staged() || e.hostFor(autoFixedMAC) != nil {
		t.Fatalf("staged although the fresh lease table has a lease: %v", e.f.calls)
	}
	if it = e.item(autoFixedIP); it.Status != autoStatusWaiting {
		t.Fatalf("item = %+v", it)
	}

	// Only once the lease is really gone does the rule go ahead, and it says so.
	e.poll(nil, nil, fixedNeigh())
	e.eval()
	if it = e.item(autoFixedIP); it.Status != autoStatusApplied || e.hostFor(autoFixedMAC) == nil {
		t.Fatalf("after the lease cleared: %+v", it)
	}
	mu.Lock()
	if len(messages) != 2 || !strings.Contains(messages[1], "reservation") {
		t.Fatalf("notifications = %v", messages)
	}
	mu.Unlock()
	e.assertNoMAC(logs.String())
}

func TestAutoWaitsWhenImpactIsNotZero(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	// The cached poll shows one device, but the fresh read shows a second one on the address.
	for i := 0; i < 2; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.f.mu.Lock()
		e.f.pollOut += "11:22:33:44:55:66 " + autoFixedIP + "\n"
		e.f.mu.Unlock()
		e.eval()
	}
	it := e.item(autoFixedIP)
	if it.Status != autoStatusWaiting || it.Detail != autoWaitImpact || e.staged() || e.hostFor(autoFixedMAC) != nil {
		t.Fatalf("item = %+v calls %v", it, e.f.calls)
	}
}

func TestAutoPoolExclusionAtTheEdge(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRulePoolExclusion, "")
	edge := autoNeigh{autoFixedMAC, "192.168.1.100"}
	e.poll(nil, nil, edge)
	e.eval()
	e.poll(nil, nil, edge)
	e.eval()
	it := e.item("192.168.1.100")
	if it.Status != autoStatusApplied || it.Rule != autoRulePoolExclusion {
		t.Fatalf("item = %+v", it)
	}
	if e.f.pools["lan"]["start"] != "101" || e.f.pools["lan"]["limit"] != "49" {
		t.Fatalf("pool = %+v", e.f.pools["lan"])
	}
	if e.hostFor(autoFixedMAC) != nil || len(readFake(t, e.f)) != 1 {
		t.Fatal("pool exclusion must not add a reservation")
	}
	if !e.f.confirmed || e.f.rolledBack {
		t.Fatal("pool change not confirmed")
	}
	if !hasAction(e.auditActions(), "ipam.auto.applied") {
		t.Fatalf("audit = %v", e.auditActions())
	}
	e.assertNoMAC()
}

func TestAutoPoolExclusionRefusedInTheMiddle(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRulePoolExclusion, "")
	for i := 0; i < 3; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	it := e.item(autoFixedIP)
	if it.Status != autoStatusWaiting || !strings.Contains(it.Detail, "split the pool") {
		t.Fatalf("item = %+v", it)
	}
	if e.staged() || e.f.pools["lan"]["start"] != "100" || e.hostFor(autoFixedMAC) != nil {
		t.Fatalf("changed the router: %v", e.f.calls)
	}
}

func TestAutoRollbackIsNotRetried(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	e.f.lieAfterApply = true
	e.poll(nil, nil, fixedNeigh())
	e.eval()
	e.poll(nil, nil, fixedNeigh())
	e.eval()
	if it := e.item(autoFixedIP); it.Status != autoStatusRolledBack || !e.f.rolledBack {
		t.Fatalf("item = %+v", it)
	}
	e.f.lieAfterApply = false
	calls := e.callCount()
	for i := 0; i < 3; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	if e.callCount() != calls || e.hostFor(autoFixedMAC) != nil {
		t.Fatalf("retried a rolled back change: %v", e.f.calls[calls:])
	}
}

func TestAutoAtMostOneChangePerPassAndDailyCap(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	second := autoNeigh{"de:ad:be:ef:00:09", "192.168.1.121"}
	for i := 0; i < 2; i++ {
		e.poll(nil, nil, fixedNeigh(), second)
		e.eval()
	}
	applied := 0
	for _, it := range e.items() {
		if it.Status == autoStatusApplied {
			applied++
		}
	}
	if applied != 1 || e.item(autoFixedIP).Status != autoStatusApplied || e.item("192.168.1.121").Status == autoStatusApplied {
		t.Fatalf("one pass made %d changes: %+v", applied, e.items())
	}
	e.poll(nil, nil, fixedNeigh(), second)
	e.eval()
	if e.item("192.168.1.121").Status != autoStatusApplied {
		t.Fatalf("the next pass did not continue: %+v", e.items())
	}

	// A third device meets the daily cap.
	ctx := context.Background()
	for i := 0; i < autoDailyCap-2; i++ {
		if _, err := e.a.db.Exec(ctx, `INSERT INTO ipam_auto_attempts(device_id) VALUES($1)`, e.routerID); err != nil {
			t.Fatal(err)
		}
	}
	third := autoNeigh{"de:ad:be:ef:00:0a", "192.168.1.140"}
	calls := e.callCount()
	for i := 0; i < 3; i++ {
		e.poll(nil, nil, fixedNeigh(), second, third)
		e.eval()
	}
	if it := e.item("192.168.1.140"); it.Status != autoStatusWaiting || it.Detail != autoWaitDailyLimit {
		t.Fatalf("over the cap: %+v", it)
	}
	if e.callCount() != calls {
		t.Fatalf("touched the router over the cap: %v", e.f.calls[calls:])
	}
}

func TestAutoRestartSafety(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	e.poll(nil, nil, fixedNeigh())
	e.eval() // first sighting, then "restart": a new app value over the same database
	restarted := &app{db: e.a.db, reservationDeps: e.a.reservationDeps}
	e.a = restarted
	e.poll(nil, nil, fixedNeigh()) // the in-memory observation is repopulated by the next poll
	e.eval()
	if it := e.item(autoFixedIP); it.Status != autoStatusApplied {
		t.Fatalf("sightings were lost over a restart: %+v", it)
	}

	// An item left applying by a crash is failed and never retried.
	e2 := newAutoEnv(t)
	e2.setRule(true, autoRuleReservation, "")
	key, _ := encryptionKey()
	if _, err := e2.a.db.Exec(context.Background(), `INSERT INTO ipam_auto_changes(device_id,ip,mac_key,mac_hint,rule,status,seen_count,attempted_at,updated_at)
		VALUES($1,$2,$3,'de:ad:be:••:••:••','reservation','applying',2,NOW() - INTERVAL '1 hour',NOW() - INTERVAL '1 hour')`,
		e2.routerID, autoFixedIP, keyedDigest(key, autoMACLabel, autoFixedMAC)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		e2.poll(nil, nil, fixedNeigh())
		e2.eval()
	}
	if it := e2.item(autoFixedIP); it.Status != autoStatusFailed || e2.callCount() != 0 {
		t.Fatalf("interrupted item: %+v calls %v", it, e2.f.calls)
	}
}

func adminReq(method, path, body string, id string) *http.Request {
	req := userRequest(method, path, body, "admin")
	req.SetPathValue("id", id)
	return req
}

func asRole(req *http.Request, role string) *http.Request {
	return req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "", Role: role}))
}

func TestAutoUndoRestoresAndIsNotRetried(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	adminID := e.adminUser()
	e.setRule(true, autoRuleReservation, "")
	for i := 0; i < 2; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	it := e.item(autoFixedIP)
	if it.Status != autoStatusApplied {
		t.Fatalf("item = %+v", it)
	}
	idStr := fmt.Sprint(it.ID)
	undo := func(role, body string) *httptest.ResponseRecorder {
		req := asRole(adminReq(http.MethodPost, "/x", body, idStr), role)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: role}))
		rr := httptest.NewRecorder()
		e.a.undoAutoChange(rr, req)
		return rr
	}

	if rr := undo("operator", "{}"); rr.Code != http.StatusForbidden {
		t.Fatalf("operator undo: %d", rr.Code)
	}
	if rr := undo("readonly", "{}"); rr.Code != http.StatusForbidden {
		t.Fatalf("readonly undo: %d", rr.Code)
	}
	// The device is live at the address, so removing its reservation needs the opt-in.
	rr := undo("admin", "{}")
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), reservationAckCode) {
		t.Fatalf("undo without the opt-in: %d %s", rr.Code, rr.Body.String())
	}
	if e.hostFor(autoFixedMAC) == nil || e.item(autoFixedIP).Status != autoStatusApplied {
		t.Fatal("a refused undo changed something")
	}
	rr = undo("admin", `{"acknowledge_client_impact":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("undo: %d %s", rr.Code, rr.Body.String())
	}
	if e.hostFor(autoFixedMAC) != nil || len(readFake(t, e.f)) != 1 {
		t.Fatalf("the reservation survived the undo: %+v", readFake(t, e.f))
	}
	it = e.item(autoFixedIP)
	if it.Status != autoStatusUndone || it.UndoneAt == nil || it.UndoChangeID == nil {
		t.Fatalf("item = %+v", it)
	}
	if !hasAction(e.auditActions(), "ipam.auto.undone") {
		t.Fatalf("audit = %v", e.auditActions())
	}
	if strings.Contains(strings.ToLower(rr.Body.String()), autoFixedMAC) {
		t.Fatalf("response carries a MAC: %s", rr.Body.String())
	}
	if rr := undo("admin", `{"acknowledge_client_impact":true}`); rr.Code != http.StatusConflict {
		t.Fatalf("undo twice: %d", rr.Code)
	}

	// The device is still fixed in the pool, but an undone address is not touched again.
	calls := e.callCount()
	for i := 0; i < 3; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	if e.callCount() != calls || e.hostFor(autoFixedMAC) != nil || e.item(autoFixedIP).Status != autoStatusUndone {
		t.Fatalf("re-applied after undo: %v", e.f.calls[calls:])
	}

	// Re-enabling that address (administrators only) lets the rule act on it again.
	rearm := func(role string) *httptest.ResponseRecorder {
		req := asRole(adminReq(http.MethodPost, "/x", "", idStr), role)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: role}))
		rr := httptest.NewRecorder()
		e.a.rearmAutoChange(rr, req)
		return rr
	}
	if rr := rearm("operator"); rr.Code != http.StatusForbidden {
		t.Fatalf("operator rearm: %d", rr.Code)
	}
	if rr := rearm("admin"); rr.Code != http.StatusOK {
		t.Fatalf("rearm: %d %s", rr.Code, rr.Body.String())
	}
	if rr := rearm("admin"); rr.Code != http.StatusConflict {
		t.Fatalf("rearm twice: %d", rr.Code)
	}
	for i := 0; i < 2; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	if e.item(autoFixedIP).Status != autoStatusApplied || e.hostFor(autoFixedMAC) == nil {
		t.Fatalf("not applied after re-enabling: %+v", e.items())
	}
	e.assertNoMAC()
}

func TestAutoUndoRestoresPool(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	adminID := e.adminUser()
	e.setRule(true, autoRulePoolExclusion, "")
	edge := autoNeigh{autoFixedMAC, "192.168.1.149"}
	for i := 0; i < 2; i++ {
		e.poll(nil, nil, edge)
		e.eval()
	}
	if e.f.pools["lan"]["start"] != "100" || e.f.pools["lan"]["limit"] != "49" {
		t.Fatalf("pool = %+v", e.f.pools["lan"])
	}
	it := e.item("192.168.1.149")
	req := adminReq(http.MethodPost, "/x", "", fmt.Sprint(it.ID))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: "admin"}))
	rr := httptest.NewRecorder()
	e.a.undoAutoChange(rr, req)
	if rr.Code != http.StatusOK || e.f.pools["lan"]["start"] != "100" || e.f.pools["lan"]["limit"] != "50" {
		t.Fatalf("undo: %d %s pool %+v", rr.Code, rr.Body.String(), e.f.pools["lan"])
	}
	if e.item("192.168.1.149").Status != autoStatusUndone {
		t.Fatalf("item = %+v", e.item("192.168.1.149"))
	}
}

func TestAutoUndoRefusedWhenRouterDiffers(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	adminID := e.adminUser()
	e.setRule(true, autoRuleReservation, "")
	for i := 0; i < 2; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	h := e.hostFor(autoFixedMAC)
	e.f.mu.Lock()
	e.f.hosts[h.Section]["name"] = "renamed-by-hand"
	e.f.mu.Unlock()
	it := e.item(autoFixedIP)
	req := adminReq(http.MethodPost, "/x", `{"acknowledge_client_impact":true}`, fmt.Sprint(it.ID))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: "admin"}))
	rr := httptest.NewRecorder()
	e.a.undoAutoChange(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("undo: %d %s", rr.Code, rr.Body.String())
	}
	got := e.item(autoFixedIP)
	if got.Status != autoStatusApplied || !strings.Contains(got.Detail, "did not complete") || e.hostFor(autoFixedMAC) == nil {
		t.Fatalf("a stale undo changed the router: %+v", got)
	}
}

func (e *autoEnv) adminUser() string {
	var id string
	if err := e.a.db.QueryRow(context.Background(), `INSERT INTO users(username,password_hash,role) VALUES('adm','x','admin') RETURNING id::text`).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func TestAutoRuleSettingsAndRoles(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	adminID := e.adminUser()
	put := func(role, id, body string) *httptest.ResponseRecorder {
		req := adminReq(http.MethodPut, "/x", body, id)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: role}))
		rr := httptest.NewRecorder()
		e.a.putAutoRule(rr, req)
		return rr
	}
	for _, role := range []string{"operator", "readonly"} {
		if rr := put(role, e.routerID, `{"enabled":true}`); rr.Code != http.StatusForbidden {
			t.Fatalf("%s put: %d", role, rr.Code)
		}
	}
	var n int
	if err := e.a.db.QueryRow(context.Background(), `SELECT count(*) FROM ipam_auto_rules`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rules = %d %v", n, err)
	}
	if rr := put("admin", e.routerID, `{"enabled":true,"action":"delete_everything"}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("bad action: %d", rr.Code)
	}
	var other string
	if err := e.a.db.QueryRow(context.Background(), `SELECT id::text FROM devices WHERE id<>$1 LIMIT 1`, e.routerID).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if rr := put("admin", other, `{"enabled":true}`); rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-router: %d", rr.Code)
	}
	if rr := put("admin", "550e8400-e29b-41d4-a716-446655440000", `{"enabled":true}`); rr.Code != http.StatusNotFound {
		t.Fatalf("unknown device: %d", rr.Code)
	}
	if rr := put("admin", e.routerID, `{"enabled":true,"notify_destination_id":"550e8400-e29b-41d4-a716-446655440000"}`); rr.Code != http.StatusNotFound {
		t.Fatalf("unknown destination: %d", rr.Code)
	}
	// Default action is the reservation.
	if rr := put("admin", e.routerID, `{"enabled":true}`); rr.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rr.Code, rr.Body.String())
	}
	rule, found, err := e.a.loadAutoRule(context.Background(), e.routerID)
	if err != nil || !found || !rule.Enabled || rule.Action != autoRuleReservation {
		t.Fatalf("rule = %+v %v %v", rule, found, err)
	}
	if !hasAction(e.auditActions(), "ipam.auto_rule.update") {
		t.Fatalf("audit = %v", e.auditActions())
	}
	if rr := put("admin", e.routerID, `{"enabled":false,"action":"pool_exclusion"}`); rr.Code != http.StatusOK {
		t.Fatalf("put: %d", rr.Code)
	}
	if rule, _, _ = e.a.loadAutoRule(context.Background(), e.routerID); rule.Enabled || rule.Action != autoRulePoolExclusion {
		t.Fatalf("rule = %+v", rule)
	}

	// The list: administrators and operators only; read-only users get nothing.
	list := func(role string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		e.a.listAutoIPAM(rr, asRole(userRequest(http.MethodGet, "/x", "", role), role))
		return rr
	}
	if rr := list("readonly"); rr.Code != http.StatusForbidden {
		t.Fatalf("readonly list: %d", rr.Code)
	}
	e.setRule(true, autoRuleReservation, "")
	for i := 0; i < 2; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	for _, role := range []string{"admin", "operator"} {
		rr := list(role)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s list: %d", role, rr.Code)
		}
		var body struct {
			Rules   []autoRuleJSON   `json:"rules"`
			Changes []autoChangeJSON `json:"changes"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Rules) != 1 || !body.Rules[0].Enabled || len(body.Changes) != 1 || !body.Changes[0].CanUndo || body.Changes[0].MACHint != maskMAC(autoFixedMAC) {
			t.Fatalf("%s body = %s", role, rr.Body.String())
		}
		if strings.Contains(strings.ToLower(rr.Body.String()), autoFixedMAC) {
			t.Fatalf("list carries a MAC: %s", rr.Body.String())
		}
	}
}

// Another DHCP host whose leases are unknown makes the client impact unknown: nothing happens.
func TestAutoWaitsForEveryDHCPHostsLeases(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	other := ""
	if err := e.a.db.QueryRow(context.Background(), `UPDATE devices SET dhcp_host=TRUE WHERE name='AP2' RETURNING id::text`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	if len(e.items()) != 0 || e.callCount() != 0 {
		t.Fatalf("acted without the other host's leases: %+v %v", e.items(), e.f.calls)
	}
	e.a.ipamObs.set(other, ipamObservation{ObservedAt: time.Now()})
	e.poll(nil, nil, fixedNeigh())
	e.eval()
	e.poll(nil, nil, fixedNeigh())
	e.eval()
	if it := e.item(autoFixedIP); it.Status != autoStatusApplied {
		t.Fatalf("item = %+v", it)
	}
}

// A change that ran but whose config_changes row could not be finished still settles the item,
// so a rolled back change is never tried again.
func TestAutoUnrecordedRollbackIsNotRetried(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	e.f.lieAfterApply = true
	// The database refuses to record the outcome, as after a lost connection.
	if _, err := e.a.db.Exec(context.Background(), `CREATE FUNCTION om_test_refuse() RETURNS trigger LANGUAGE plpgsql AS
		$$BEGIN RAISE EXCEPTION 'refused'; END$$;
		CREATE TRIGGER om_test_refuse BEFORE UPDATE ON config_changes FOR EACH ROW
		WHEN (NEW.status = 'rolled_back') EXECUTE FUNCTION om_test_refuse()`); err != nil {
		t.Fatal(err)
	}
	e.poll(nil, nil, fixedNeigh())
	e.eval()
	e.poll(nil, nil, fixedNeigh())
	e.eval()
	if it := e.item(autoFixedIP); it.Status != autoStatusRolledBack || !e.f.rolledBack {
		t.Fatalf("item = %+v", it)
	}
	e.f.lieAfterApply = false
	calls := e.callCount()
	for i := 0; i < 3; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	if e.callCount() != calls || e.hostFor(autoFixedMAC) != nil {
		t.Fatalf("retried: %v", e.f.calls[calls:])
	}
}

func TestAutoRearmKeepsTheDailyCount(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	adminID := e.adminUser()
	e.setRule(true, autoRuleReservation, "")
	e.f.lieAfterApply = true // every attempt rolls back
	rearm := func(id int64) {
		req := adminReq(http.MethodPost, "/x", "", fmt.Sprint(id))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: "admin"}))
		rr := httptest.NewRecorder()
		e.a.rearmAutoChange(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("rearm: %d %s", rr.Code, rr.Body.String())
		}
	}
	for round := 0; round < autoDailyCap+2; round++ {
		for i := 0; i < 2; i++ {
			e.poll(nil, nil, fixedNeigh())
			e.eval()
		}
		it := e.item(autoFixedIP)
		if round < autoDailyCap && it.Status != autoStatusRolledBack {
			t.Fatalf("round %d: %+v", round, it)
		}
		if round >= autoDailyCap {
			if it.Status != autoStatusWaiting || it.Detail != autoWaitDailyLimit {
				t.Fatalf("re-enabling beat the daily cap in round %d: %+v", round, it)
			}
			break
		}
		rearm(it.ID)
	}
}

func TestAutoReservationNeedsTheAddressInTheLivePool(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	e.f.pools["lan"]["start"] = "200" // the pool moved since the saved snapshot
	for i := 0; i < 3; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.eval()
	}
	if it := e.item(autoFixedIP); it.Status != autoStatusWaiting || it.Detail != autoWaitNotInPool || e.staged() {
		t.Fatalf("item %+v calls %v", it, e.f.calls)
	}
}

func TestAutoTruncatedLeaseListWaits(t *testing.T) {
	t.Parallel()
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	for i := 0; i < 2; i++ {
		e.poll(nil, nil, fixedNeigh())
		e.f.mu.Lock()
		var b strings.Builder
		b.WriteString("##leases\n##leaseips\n")
		for n := 0; n < ipamObsMax; n++ {
			fmt.Fprintf(&b, "02:00:00:00:%02x:%02x 192.168.1.%d\n", n/256, n%256, 150+n%100)
		}
		b.WriteString("##neigh\n" + autoFixedMAC + " " + autoFixedIP + "\n")
		e.f.pollOut = b.String()
		e.f.mu.Unlock()
		e.eval()
	}
	if it := e.item(autoFixedIP); it.Status != autoStatusWaiting || it.Detail != autoWaitLeasesIncomplete || e.staged() {
		t.Fatalf("item %+v calls %v", it, e.f.calls)
	}
	if !leaseTablesTruncated("##leases\n##leaseips\n"+strings.Repeat("a b\n", ipamObsMax)) || leaseTablesTruncated("##leaseips\na b\n##neigh\nx y\n") {
		t.Fatal("truncation detection")
	}
}
