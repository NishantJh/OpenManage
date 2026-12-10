package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeGuestIface answers the read-only ubus map op and delegates the rest to the psk fake.
func fakeGuestIface(f *fakePSKDevice, out string) func(string, []byte) (string, uint32) {
	return func(cmd string, stdin []byte) (string, uint32) {
		if cmd == opGuestIfaceMap.command || cmd == opGuestHostapdCli.command || cmd == opGuestWifiRestart.command {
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

// One device that cannot be reached must not stop keys on other devices from expiring.
func TestGuestPassExpiryOfflineDeviceDoesNotStarveOthers(t *testing.T) {
	t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", "1")
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	offline, online := ids["AP1"], ids["AP2"]
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	export := "package network\n\nconfig interface 'guest'\n\toption proto 'static'\n\toption ipaddr '192.168.2.1'\n\toption netmask '255.255.255.0'\n\npackage wireless\n\nconfig wifi-iface 'guest2g'\n\toption device 'radio0'\n\toption mode 'ap'\n\toption ssid 'Guests'\n\toption encryption 'psk2'\n\toption key 'guestpass123'\n\toption network 'guest'\n\toption ieee80211w '0'\n\toption wpa_psk_file '/etc/hostapd/om-guest.psk'\n"
	ct, err := sealSecret(key, []byte(export), configSnapshotAAD(online))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext) VALUES($1,'d',$2,1,$3)`, online, len(export), ct); err != nil {
		t.Fatal(err)
	}
	f := newFakePSK("/etc/hostapd/om-guest.psk", "")
	open := startFakeSSH(t, fakeGuestIface(f, `{"radio0":{"interfaces":[{"section":"guest2g","ifname":"phy0-guest"}]}}`))
	a.guestPassDeps = func(ctx context.Context, deviceID string) (pskDeps, string) {
		if deviceID == offline {
			return pskDeps{}, "could not connect to the device"
		}
		return pskDeps{open: open}, ""
	}

	// 50 due keys on the offline device (more than one pass window).
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		ct, err := sealGuestPassKey(id, fmt.Sprintf("offlinekey%d", i))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.db.Exec(ctx, `INSERT INTO guest_pass_keys(id,device_id,section,network,path,iface,key_ciphertext,expires_at)
			VALUES($1,$2,'guest2g','guest','/etc/hostapd/om-guest.psk','phy0-guest',$3,NOW()-INTERVAL '1 hour')`, id, offline, ct); err != nil {
			t.Fatal(err)
		}
	}
	// One key created through the API on the reachable device, then made due.
	req := asRole(userRequest(http.MethodPost, "/api/devices/"+online+"/guest-pass-keys", `{"section":"guest2g","lifetime":"2h"}`, "admin"), "admin")
	req.SetPathValue("id", online)
	rec := httptest.NewRecorder()
	a.createGuestPassKey(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE guest_pass_keys SET expires_at=NOW()-INTERVAL '1 minute' WHERE id=$1`, created.ID); err != nil {
		t.Fatal(err)
	}

	a.expireGuestPassKeys(ctx)

	var removed *time.Time
	if err := a.db.QueryRow(ctx, `SELECT removed_at FROM guest_pass_keys WHERE id=$1`, created.ID).Scan(&removed); err != nil || removed == nil {
		t.Fatalf("key on the reachable device was not expired: removed_at=%v err=%v", removed, err)
	}
	var left int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM guest_pass_keys WHERE device_id=$1 AND removed_at IS NULL`, offline).Scan(&left); err != nil || left != 50 {
		t.Fatalf("offline device keys left = %d, err = %v", left, err)
	}

	// The stuck keys show in the attention feed.
	items, err := a.attentionGuestKeyItems(ctx, time.Now())
	if err != nil || len(items) != 1 || items[0].Devices[0].ID != offline {
		t.Fatalf("attention items = %+v, err = %v", items, err)
	}
}

func TestBackfillGuestPassChatIDHashes(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	router := ids["Router"]
	var id string
	if err := a.db.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	sealed, err := sealGuestPassKey(id, "ABCDEFGHJKLMNPQR")
	if err != nil {
		t.Fatal(err)
	}
	rawChat := "-100987654321"
	if _, err := a.db.Exec(ctx, `INSERT INTO guest_pass_keys(id,device_id,section,network,ssid,path,iface,key_ciphertext,source,chat_id,expires_at)
		VALUES($1,$2,'guest2g','guest','Guest','/etc/hostapd/om-guest.psk','phy0-guest',$3,'bot',$4,NOW()+INTERVAL '1 hour')`,
		id, router, sealed, rawChat); err != nil {
		t.Fatal(err)
	}
	if err := backfillGuestPassChatIDHashes(ctx, a.db); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	// Idempotent second call.
	if err := backfillGuestPassChatIDHashes(ctx, a.db); err != nil {
		t.Fatalf("second backfill: %v", err)
	}
	var storedChat string
	var storedHash []byte
	if err := a.db.QueryRow(ctx, `SELECT chat_id, chat_id_hash FROM guest_pass_keys WHERE id=$1`, id).Scan(&storedChat, &storedHash); err != nil {
		t.Fatal(err)
	}
	if storedChat != "" {
		t.Fatalf("legacy chat_id not cleared: %q", storedChat)
	}
	encKey, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	wantHash := guestPassChatIDHash(encKey, rawChat)
	if string(storedHash) != string(wantHash) {
		t.Fatalf("chat_id_hash mismatch: got %x want %x", storedHash, wantHash)
	}
	var foundID string
	if err := a.db.QueryRow(ctx, `SELECT id::text FROM guest_pass_keys WHERE chat_id_hash=$1`, wantHash).Scan(&foundID); err != nil || foundID != id {
		t.Fatalf("lookup by chat_id_hash: id=%q err=%v", foundID, err)
	}
}
