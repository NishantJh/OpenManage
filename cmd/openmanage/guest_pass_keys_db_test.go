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

// fakeGuestIface answers the read-only ubus map op and delegates the rest to the psk fake.
func fakeGuestIface(f *fakePSKDevice, out string) func(string, []byte) (string, uint32) {
	return func(cmd string, stdin []byte) (string, uint32) {
		if cmd == opGuestIfaceMap.command || cmd == opGuestWifiRestart.command {
			return out, 0
		}
		return f.handle(cmd, stdin)
	}
}

func TestGuestPassCreateRemoveExpire(t *testing.T) {
	t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", "1")
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	router := ids["AP1"]
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	export := `package network

config interface 'guest'
	option proto 'static'
	option ipaddr '192.168.2.1'
	option netmask '255.255.255.0'

package wireless

config wifi-iface 'guest2g'
	option device 'radio0'
	option mode 'ap'
	option ssid 'Guests'
	option encryption 'psk2'
	option key 'guestpass123'
	option network 'guest'
	option ieee80211w '0'
	option wpa_psk_file '/etc/hostapd/om-guest.psk'
`
	ct, err := sealSecret(key, []byte(export), configSnapshotAAD(router))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext) VALUES($1,'d',$2,1,$3)`, router, len(export), ct); err != nil {
		t.Fatal(err)
	}
	f := newFakePSK("/etc/hostapd/om-guest.psk", "")
	open := startFakeSSH(t, fakeGuestIface(f, `{"radio0":{"interfaces":[{"section":"guest2g","ifname":"phy0-guest"}]}}`))
	a.guestPassDeps = func(ctx context.Context, deviceID string) (pskDeps, string) { return pskDeps{open: open}, "" }

	call := func(h http.HandlerFunc, method, path, body string, kv ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := asRole(userRequest(method, path, body, "admin"), "admin")
		for i := 0; i+1 < len(kv); i += 2 {
			req.SetPathValue(kv[i], kv[i+1])
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}
	base := "/api/devices/" + router + "/guest-pass-keys"
	rec := call(a.createGuestPassKey, http.MethodPost, base, `{"section":"guest2g","lifetime":"2h"}`, "id", router)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Key == "" || created.ID == "" {
		t.Fatalf("create body: %s", rec.Body.String())
	}
	f.mu.Lock()
	file := f.files["/etc/hostapd/om-guest.psk"]
	f.mu.Unlock()
	if !strings.Contains(file, created.Key) {
		t.Fatalf("key not written to the device file: %q", file)
	}
	var stored []byte
	if err := a.db.QueryRow(ctx, `SELECT key_ciphertext FROM guest_pass_keys WHERE id=$1`, created.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), created.Key) {
		t.Fatal("key stored in clear")
	}

	// The QR for a personal pass is generated server-side and audited without the key.
	var qrUser string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash) VALUES('qr-admin','x') RETURNING id::text`).Scan(&qrUser); err != nil {
		t.Fatal(err)
	}
	qrReq := func() *http.Request {
		req := userRequest(http.MethodGet, base+"/"+created.ID+"/qr.svg", "", "admin")
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: qrUser, Role: "admin"}))
		req.SetPathValue("id", router)
		req.SetPathValue("key", created.ID)
		return req
	}
	qrRec := httptest.NewRecorder()
	a.guestPassQR(qrRec, qrReq())
	if qrRec.Code != http.StatusOK || qrRec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("pass QR: %d %v", qrRec.Code, qrRec.Header())
	}
	if strings.Contains(qrRec.Body.String(), created.Key) {
		t.Fatal("pass QR body contains the key as text")
	}
	var qrAction, qrDetails string
	if err := a.db.QueryRow(ctx, `SELECT action, details::text FROM audit_events
		WHERE resource_id=$1 AND action='guest_pass.qr_fetch'`, router).Scan(&qrAction, &qrDetails); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(qrDetails, created.Key) {
		t.Fatal("pass QR audit contains the key")
	}

	// Expiry removes the key and marks the row.
	if _, err := a.db.Exec(ctx, `UPDATE guest_pass_keys SET expires_at=NOW()-INTERVAL '1 minute' WHERE id=$1`, created.ID); err != nil {
		t.Fatal(err)
	}
	a.expireGuestPassKeys(ctx)
	f.mu.Lock()
	file = f.files["/etc/hostapd/om-guest.psk"]
	f.mu.Unlock()
	if strings.Contains(file, created.Key) {
		t.Fatalf("expired key still on the device: %q", file)
	}
	var removed *time.Time
	if err := a.db.QueryRow(ctx, `SELECT removed_at FROM guest_pass_keys WHERE id=$1`, created.ID).Scan(&removed); err != nil || removed == nil {
		t.Fatalf("removed_at = %v, err = %v", removed, err)
	}

	// A second key can be removed immediately.
	rec = call(a.createGuestPassKey, http.MethodPost, base, `{"section":"guest2g","lifetime":"30m"}`, "id", router)
	if rec.Code != http.StatusCreated {
		t.Fatalf("second create: %d %s", rec.Code, rec.Body.String())
	}
	var second struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if rec := call(a.removeGuestPassKey, http.MethodDelete, base+"/"+second.ID, "", "id", router, "key", second.ID); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	file = f.files["/etc/hostapd/om-guest.psk"]
	f.mu.Unlock()
	if strings.Contains(file, second.Key) {
		t.Fatalf("removed key still on the device: %q", file)
	}

	// Flag off hides the whole surface.
	t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", "")
	if rec := call(a.listGuestPassKeys, http.MethodGet, base, "", "id", router); rec.Code != http.StatusNotFound {
		t.Fatalf("flag off: %d", rec.Code)
	}
}
