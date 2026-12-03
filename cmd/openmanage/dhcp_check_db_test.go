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

func TestMACsSeenRecordAndLoad(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	a.recordMACsSeen(ctx, ipamObservation{ObservedAt: now.Add(-48 * time.Hour), Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.5"}}})
	a.recordMACsSeen(ctx, ipamObservation{ObservedAt: now, Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.5"}, {MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.6"}}})
	// A later, older observation (a slow or repeated poll) must not move last_seen backwards.
	a.recordMACsSeen(ctx, ipamObservation{ObservedAt: now.Add(-72 * time.Hour), Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.5"}}})
	key, _ := encryptionKey()
	seen, start, err := a.loadMACsSeen(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := seen[macSeenKey(key, "aa:bb:cc:00:00:01")]; !got.Equal(now) {
		t.Fatalf("last_seen = %v, want %v", got, now)
	}
	if len(seen) != 2 || start == nil || !start.Equal(now.Add(-48*time.Hour)) {
		t.Fatalf("seen=%d start=%v", len(seen), start)
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM ipam_mac_seen WHERE mac_key LIKE '%aa:bb%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("raw MAC stored: %d %v", n, err)
	}
}

func TestDHCPCheckHandler(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	router := ids["AP1"]
	if _, err := a.db.Exec(ctx, `UPDATE devices SET dhcp_host=TRUE, role='router' WHERE id=$1`, router); err != nil {
		t.Fatal(err)
	}
	export := "package network\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '192.168.1.1'\n\toption netmask '255.255.255.0'\npackage dhcp\nconfig dhcp 'lan'\n\toption interface 'lan'\n\toption start '100'\n\toption limit '50'\nconfig host 'h1'\n\toption mac 'aa:bb:cc:00:00:01'\n\toption ip '192.168.1.20'\n"
	key, _ := encryptionKey()
	ct, err := sealSecret(key, []byte(export), configSnapshotAAD(router))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext) VALUES($1,'d',$2,1,$3)`, router, len(export), ct); err != nil {
		t.Fatal(err)
	}
	a.ipamObs.set(router, ipamObservation{ObservedAt: time.Now(), Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.120", Hostname: "x"}}})
	get := func(role, query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := userRequest(http.MethodGet, "/api/devices/"+router+"/dhcp-check"+query, "", role)
		req.SetPathValue("id", router)
		a.getDHCPCheck(rec, req)
		return rec
	}
	if rec := get("operator", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("operator status %d", rec.Code)
	}
	if rec := get("admin", "?stale_days=3"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad stale_days status %d", rec.Code)
	}
	rec := get("admin", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Cards []dhcpCheckCard `json:"cards"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Cards) != 1 || out.Cards[0].Kind != checkNoName || out.Cards[0].Fixes[0].Section != "h1" {
		t.Fatalf("cards = %+v", out.Cards)
	}
	if strings.Contains(rec.Body.String(), "00:00:01") {
		t.Fatal("full MAC in response")
	}
}
