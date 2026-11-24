package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestListIPAMFromSnapshotAndPoll exercises the handler end to end against PostgreSQL: the
// router's stored snapshot is decrypted for subnets and reservations, the in-memory poll adds
// a lease, full MACs never appear, and read-only users get no hostnames.
func TestListIPAMFromSnapshotAndPoll(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	router := ids["AP1"]
	if _, err := a.db.Exec(ctx, `UPDATE devices SET dhcp_host=TRUE, role='router' WHERE id=$1`, router); err != nil {
		t.Fatal(err)
	}
	export := `package network

config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

package dhcp

config dhcp 'lan'
	option interface 'lan'
	option start '100'
	option limit '50'

config host
	option name 'printer'
	option mac 'aa:bb:cc:00:00:01'
	option ip '192.168.1.20'
`
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := sealSecret(key, []byte(export), configSnapshotAAD(router))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext)
		VALUES($1,'d',$2,1,$3)`, router, len(export), ciphertext); err != nil {
		t.Fatal(err)
	}
	a.ipamObs.set(router, ipamObservation{ObservedAt: time.Now(),
		Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.120", Hostname: "laptop"}}})

	get := func(role string) (ipamView, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		a.listIPAM(rec, userRequest(http.MethodGet, "/api/ipam", "", role))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", role, rec.Code, rec.Body.String())
		}
		var v ipamView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v, rec.Body.String()
	}

	v, body := get("operator")
	if len(v.Subnets) != 1 || v.Subnets[0].CIDR != "192.168.1.0/24" || v.Subnets[0].PoolStart != "192.168.1.100" || v.Subnets[0].PoolEnd != "192.168.1.149" {
		t.Fatalf("subnets = %+v", v.Subnets)
	}
	byIP := map[string]ipamAddress{}
	for _, addr := range v.Addresses {
		byIP[addr.IP] = addr
	}
	if r := byIP["192.168.1.20"]; r.Hostname != "printer" || r.InPool || r.LastSeen != nil {
		t.Fatalf("reservation row = %+v", r)
	}
	if r := byIP["192.168.1.120"]; r.Hostname != "laptop" || !r.InPool || r.LastSeen == nil {
		t.Fatalf("lease row = %+v", r)
	}
	if _, ok := byIP["192.168.1.2"]; !ok {
		t.Fatal("managed device address missing")
	}
	if strings.Contains(body, "00:00:01") || strings.Contains(body, "00:00:02") {
		t.Fatal("full MAC in response")
	}

	ro, body := get("readonly")
	for _, addr := range ro.Addresses {
		if addr.Hostname != "" {
			t.Fatalf("readonly sees hostname for %s", addr.IP)
		}
	}
	if strings.Contains(body, "printer") || strings.Contains(body, "laptop") {
		t.Fatal("hostname leaked to readonly")
	}

	// The correct reservation (outside the pool, no live disagreement) yields no conflict.
	if len(v.Conflicts) != 0 {
		t.Fatalf("unexpected conflicts: %+v", v.Conflicts)
	}

	// The free-address hint never returns the router or an address already in the list.
	free := func(role, query string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		a.ipamFreeAddressHandler(rec, userRequest(http.MethodGet, "/api/ipam/free?"+query, "", role))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, out := free("readonly", "subnet=192.168.1.0/24"); code != http.StatusOK || out["ip"] == nil || byIP[out["ip"].(string)].IP != "" || out["ip"] == "192.168.1.1" {
		t.Fatalf("free hint: %d %v", code, out)
	}
	if code, out := free("operator", "subnet=192.168.1.0/24&from=192.168.1.20"); code != http.StatusOK || out["ip"] == nil || out["ip"].(string) < "192.168.1.21" || byIP[out["ip"].(string)].IP != "" {
		t.Fatalf("free hint with from: %d %v", code, out)
	}
	if code, out := free("admin", "subnet=192.168.1.0/24&from=192.168.1.100&to=192.168.1.149"); code != http.StatusOK || out["ip"] != nil || out["reason"] == "" {
		t.Fatalf("pool-only range: %d %v", code, out)
	}
	for _, q := range []string{"subnet=10.0.0.0/24", "", "subnet=192.168.1.0/24&from=10.0.0.1", "subnet=192.168.1.0/24&from=192.168.1.9&to=192.168.1.5"} {
		if code, _ := free("admin", q); code != http.StatusBadRequest {
			t.Fatalf("query %q: status %d, want 400", q, code)
		}
	}
}

// TestListIPAMQueueFromSnapshot checks the single "Check my addresses" queue end to end: an
// unnamed reservation becomes a DHCP card for administrators only, and read-only users still get
// the endpoint without a full MAC.
func TestListIPAMQueueFromSnapshot(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	router := ids["AP1"]
	if _, err := a.db.Exec(ctx, `UPDATE devices SET dhcp_host=TRUE, role='router' WHERE id=$1`, router); err != nil {
		t.Fatal(err)
	}
	export := `package network

config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

package dhcp

config dhcp 'lan'
	option interface 'lan'
	option start '100'
	option limit '50'

config host
	option mac 'aa:bb:cc:00:00:01'
	option ip '192.168.1.20'
`
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := sealSecret(key, []byte(export), configSnapshotAAD(router))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext)
		VALUES($1,'d',$2,1,$3)`, router, len(export), ciphertext); err != nil {
		t.Fatal(err)
	}
	get := func(role string) ([]queueItem, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		a.listIPAMQueue(rec, userRequest(http.MethodGet, "/api/ipam/queue", "", role))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", role, rec.Code, rec.Body.String())
		}
		var out struct {
			Items []queueItem `json:"items"`
			Count int         `json:"count"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.Count != len(out.Items) {
			t.Fatalf("count %d != %d items", out.Count, len(out.Items))
		}
		return out.Items, rec.Body.String()
	}
	admin, _ := get("admin") // administrators get full MACs in fixes, as on the old endpoints
	var dhcp int
	for _, it := range admin {
		if it.Source == queueDHCP {
			dhcp++
		}
	}
	if dhcp == 0 {
		t.Fatalf("admin queue has no DHCP card for the unnamed reservation: %+v", admin)
	}
	ro, roBody := get("readonly")
	if strings.Contains(roBody, "00:00:01") {
		t.Fatal("full MAC in read-only queue")
	}
	for _, it := range ro {
		if it.Source == queueDHCP {
			t.Fatalf("readonly sees a DHCP card: %+v", it)
		}
	}
}

// P3: Skip and Later are per user and survive a restart; Later comes back after its time.
func TestIPAMQueueDismissalsPersist(t *testing.T) {
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	var uid string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('ipam-queue-test','x','admin') RETURNING id::text`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	const skipID = "conflict|demo|192.168.1.9|192.168.1.0/24"
	const laterID = "conflict|demo|192.168.1.10|192.168.1.0/24"
	call := func(path, body string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		a.dismissIPAMQueueItem(rec, attentionTestRequest(http.MethodPost, path, uid, "admin", body))
		return rec.Code
	}
	if code := call("/api/ipam/queue/dismiss", `{"id":"`+skipID+`","mode":"skip"}`); code != http.StatusOK {
		t.Fatalf("skip: %d", code)
	}
	if code := call("/api/ipam/queue/dismiss", `{"id":"`+laterID+`","mode":"later"}`); code != http.StatusOK {
		t.Fatalf("later: %d", code)
	}
	// A fresh app on the same database is the restart case.
	fresh := &app{db: a.db}
	ds, err := fresh.loadIPAMQueueDismissals(ctx, uid)
	if err != nil || len(ds) != 2 {
		t.Fatalf("after restart: %v %+v", err, ds)
	}
	items := []queueItem{{ID: skipID}, {ID: laterID}}
	visible, hidden := filterIPAMQueue(items, ds, time.Now())
	if len(visible) != 0 || len(hidden) != 2 {
		t.Fatalf("visible=%+v hidden=%+v", visible, hidden)
	}
	// Move the Later row into the past: it is visible again, the Skip row stays hidden.
	if _, err := a.db.Exec(ctx, `UPDATE ipam_queue_dismissals SET hidden_until=NOW()-interval '1 second'
		WHERE user_id=$1 AND item_id=$2`, uid, laterID); err != nil {
		t.Fatal(err)
	}
	ds, _ = a.loadIPAMQueueDismissals(ctx, uid)
	visible, hidden = filterIPAMQueue(items, ds, time.Now())
	if len(visible) != 1 || visible[0].ID != laterID || len(hidden) != 1 || hidden[0].ID != skipID {
		t.Fatalf("after seven days: visible=%+v hidden=%+v", visible, hidden)
	}
	rec := httptest.NewRecorder()
	a.restoreIPAMQueueItem(rec, attentionTestRequest(http.MethodPost, "/api/ipam/queue/restore", uid, "admin", `{"id":"`+skipID+`"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body.String())
	}
	ds, _ = a.loadIPAMQueueDismissals(ctx, uid)
	if _, ok := ds[skipID]; ok {
		t.Fatal("restored item still hidden")
	}
}
