package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSecretOptionPolicyAndRadiusRefusal(t *testing.T) {
	cfg := uciConfig{
		"wireless.home":                 "wifi-iface",
		"wireless.home.key":             "old-wifi-pass",
		"wireless.home.sae_password":    "old-sae-pass",
		"wireless.home.r0kh":            "aa:bb:cc:dd:ee:ff,nas1,00112233",
		"wireless.home.r1kh":            "aa:bb:cc:dd:ee:ff,aa:bb:cc:dd:ee:ff,00112233",
		"wireless.home.auth_secret":     "radius-secret",
		"wireless.home.acct_secret":     "acct-secret",
		"wireless.pskfile":              "wifi-iface",
		"wireless.pskfile.wpa_psk_file": "/etc/hostapd.wpa_psk",
		"network.wan":                   "interface",
		"network.wan.proto":             "pppoe",
		"network.wan.password":          "pppoe-old",
		"network.lan":                   "interface",
		"network.lan.proto":             "static",
		"network.wg0":                   "interface",
		"network.wg0.proto":             "wireguard",
		"network.wg0.private_key":       "wg-priv-old",
		"network.wgpeer":                "wireguard_wg0",
		"network.wgpeer.preshared_key":  "wg-psk-old",
		"ddns.myddns":                   "service",
		"ddns.myddns.password":          "ddns-old",
		"uhttpd.main":                   "uhttpd",
		"uhttpd.main.key":               "/etc/uhttpd.key",
		"snmpd.cfg":                     "agent",
		"snmpd.cfg.community":           "private-comm",
	}

	allowed := []struct {
		cfgName    string
		section    string
		option     string
		wantCurr   string
		disconnect bool
	}{
		{"wireless", "home", "key", "old-wifi-pass", true},
		{"wireless", "home", "sae_password", "old-sae-pass", true},
		{"wireless", "home", "r0kh", "aa:bb:cc:dd:ee:ff,nas1,00112233", true},
		{"wireless", "home", "r1kh", "aa:bb:cc:dd:ee:ff,aa:bb:cc:dd:ee:ff,00112233", true},
		{"network", "wan", "password", "pppoe-old", true},
		{"network", "wg0", "private_key", "wg-priv-old", true},
		{"network", "wgpeer", "preshared_key", "wg-psk-old", true},
		{"ddns", "myddns", "password", "ddns-old", false},
		{"uhttpd", "main", "key", "/etc/uhttpd.key", false},
		{"snmpd", "cfg", "community", "private-comm", false},
	}
	for _, tc := range allowed {
		curr, disc, reason := secretOptionPolicy(cfg, tc.cfgName, tc.section, tc.option)
		if reason != "" || curr != tc.wantCurr || disc != tc.disconnect {
			t.Errorf("%s.%s.%s: got (%q,%v,%q), want (%q,%v,\"\")",
				tc.cfgName, tc.section, tc.option, curr, disc, reason, tc.wantCurr, tc.disconnect)
		}
	}

	refused := []struct {
		name    string
		cfgName string
		section string
		option  string
		wantSub string
	}{
		{"radius auth_secret", "wireless", "home", "auth_secret", "RADIUS"},
		{"radius acct_secret", "wireless", "home", "acct_secret", "RADIUS"},
		{"psk file wireless key", "wireless", "pskfile", "key", "key file"},
		{"non-pppoe network password", "network", "lan", "password", "PPPoE"},
		{"non-wireguard private_key", "network", "lan", "private_key", "WireGuard"},
		{"non-peer preshared_key", "network", "wg0", "preshared_key", "peer"},
		{"anonymous section", "wireless", "@wifi-iface[0]", "key", "invalid"},
		{"unknown config", "system", "cfg", "password", "allow-listed"},
		{"unsupported option", "ddns", "myddns", "username", "password"},
	}
	for _, tc := range refused {
		_, _, reason := secretOptionPolicy(cfg, tc.cfgName, tc.section, tc.option)
		if reason == "" || !strings.Contains(reason, tc.wantSub) {
			t.Errorf("%s: got reason %q, want substring %q", tc.name, reason, tc.wantSub)
		}
	}
}

func TestSecretChangeRBACAndAPITokenDenied(t *testing.T) {
	id := "550e8400-e29b-41d4-a716-446655440000"
	a := &app{}
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		method  string
		body    string
	}{
		{"preview", a.previewSecretChange, http.MethodPost, `{"config":"network","section":"wan","option":"password","value":"new-secret"}`},
		{"apply", a.applySecretChange, http.MethodPost, `{"acknowledge_disconnect":true}`},
		{"list", a.listSecretChanges, http.MethodGet, ""},
	} {
		for _, role := range []string{"operator", "readonly"} {
			t.Run(tc.name+"/"+role, func(t *testing.T) {
				req := httptest.NewRequest(tc.method, "/api/devices/"+id+"/secrets", strings.NewReader(tc.body))
				req.SetPathValue("id", id)
				req.SetPathValue("change", "1")
				req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
				rec := httptest.NewRecorder()
				tc.handler.ServeHTTP(rec, req)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("status=%d want 403", rec.Code)
				}
			})
		}
	}
	if apiTokenMayRead(http.MethodGet, "/api/devices/"+id+"/secrets") {
		t.Fatal("API token access to /secrets must be denied")
	}
	if apiTokenMayRead(http.MethodGet, "/api/devices/"+id+"/secrets/7/apply") {
		t.Fatal("API token access to /secrets/{change}/apply must be denied")
	}
}

func TestSecretChangeRawBytesZeroLeak(t *testing.T) {
	const sentinel = "S3cr3t-L5-Sentinel-9911!"
	key := []byte("0123456789abcdef0123456789abcdef")

	digest := secretDigest(key, sentinel)
	if digest == "" || strings.Contains(digest, sentinel) {
		t.Fatalf("digest leaked sentinel or empty: %q", digest)
	}
	aad := secretChangeAAD("network", "new", "550e8400-e29b-41d4-a716-446655440000", 42)
	ct, err := sealSecret(key, []byte(sentinel), aad)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte(sentinel)) {
		t.Fatal("sealed ciphertext contains raw secret bytes")
	}
	viewJSON, err := json.Marshal(secretChangeView{
		ID:        42,
		DeviceID:  "550e8400-e29b-41d4-a716-446655440000",
		Config:    "network",
		Section:   "wan",
		Option:    "password",
		Digest:    digest,
		Status:    "previewed",
		CreatedAt: time.Unix(1700000000, 0).UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(viewJSON, []byte(sentinel)) {
		t.Fatalf("secretChangeView JSON leaked sentinel: %s", viewJSON)
	}

	db := newEnrollmentTestDB(t)
	if db == nil {
		return
	}
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()

	var changeID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,config,section,ssid,options,option_name,secret_digest,generated,status,created_by)
		VALUES($1,'network','wan','',ARRAY['password'],'password',$2,false,'previewed',$3) RETURNING id`,
		deviceID, digest, userID).Scan(&changeID); err != nil {
		t.Fatal(err)
	}
	sealedNew, err := sealSecret(key, []byte(sentinel), secretChangeAAD("network", "new", deviceID, changeID))
	if err != nil {
		t.Fatal(err)
	}
	sealedOld, err := sealSecret(key, []byte("old-pppoe-pw"), secretChangeAAD("network", "old", deviceID, changeID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE wifi_secret_changes SET new_ciphertext=$2, old_ciphertext=$3 WHERE id=$1`, changeID, sealedNew, sealedOld); err != nil {
		t.Fatal(err)
	}
	a.finishSecretChange(ctx, changeID, "applied", "applied cleanly")

	req := httptest.NewRequest(http.MethodGet, "/api/devices/"+deviceID+"/secrets", nil)
	req.SetPathValue("id", deviceID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
	rec := httptest.NewRecorder()
	http.HandlerFunc(a.listSecretChanges).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), sentinel) {
		t.Fatalf("listSecretChanges HTTP body leaked sentinel: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), digest) {
		t.Fatalf("listSecretChanges missing digest %q in %s", digest, rec.Body.String())
	}

	var storedDigest, detail string
	var nct, oct []byte
	if err := db.QueryRow(ctx, `SELECT secret_digest, detail, new_ciphertext, old_ciphertext FROM wifi_secret_changes WHERE id=$1`, changeID).
		Scan(&storedDigest, &detail, &nct, &oct); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedDigest, sentinel) || strings.Contains(detail, sentinel) || bytes.Contains(nct, []byte(sentinel)) || bytes.Contains(oct, []byte(sentinel)) {
		t.Fatal("database columns contain raw sentinel bytes")
	}
	var auditDetails string
	if err := db.QueryRow(ctx, `SELECT details::text FROM audit_events WHERE resource_id=$1 AND action='device.secret_change.applied' ORDER BY id DESC LIMIT 1`, deviceID).
		Scan(&auditDetails); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(auditDetails, sentinel) {
		t.Fatalf("audit event leaked sentinel: %s", auditDetails)
	}
}

func TestSecretChangeCiphertextWipeDB(t *testing.T) {
	db := newEnrollmentTestDB(t)
	if db == nil {
		return
	}
	deviceID, userID := seedDeviceAndUser(t, db)
	key := []byte("0123456789abcdef0123456789abcdef")
	a := &app{db: db}
	ctx := context.Background()

	// Legacy wifi_secret_changes insert keeps defaults intact after migration 096.
	var legacyID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,section,ssid,options,generated,status,created_by)
		VALUES($1,'default_radio0','Home',ARRAY['key'],false,'previewed',$2) RETURNING id`, deviceID, userID).Scan(&legacyID); err != nil {
		t.Fatal(err)
	}
	var legacyCfg, legacyOpt, legacyDig string
	if err := db.QueryRow(ctx, `SELECT config, option_name, secret_digest FROM wifi_secret_changes WHERE id=$1`, legacyID).
		Scan(&legacyCfg, &legacyOpt, &legacyDig); err != nil {
		t.Fatal(err)
	}
	if legacyCfg != "wireless" || legacyOpt != "" || legacyDig != "" {
		t.Fatalf("unexpected migration 096 defaults: (%q,%q,%q)", legacyCfg, legacyOpt, legacyDig)
	}

	assertWiped := func(id int64, wantStatus string) {
		t.Helper()
		var status string
		var nct, oct []byte
		if err := db.QueryRow(ctx, `SELECT status, new_ciphertext, old_ciphertext FROM wifi_secret_changes WHERE id=$1`, id).
			Scan(&status, &nct, &oct); err != nil {
			t.Fatal(err)
		}
		if status != wantStatus || nct != nil || oct != nil {
			t.Fatalf("id=%d: got status=%q new=%v old=%v; want status=%q and both nil", id, status, nct, oct, wantStatus)
		}
	}

	for _, status := range []string{"applied", "rolled_back", "failed"} {
		var id int64
		if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,config,section,ssid,options,option_name,secret_digest,generated,status,created_by,new_ciphertext,old_ciphertext)
			VALUES($1,'ddns','myddns','',ARRAY['password'],'password',$2,false,'applying',$3,'\xdeadbeef','\xcafebabe') RETURNING id`,
			deviceID, secretDigest(key, "pw"), userID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		a.finishSecretChange(ctx, id, status, "ended "+status)
		assertWiped(id, status)
	}

	// Expired preview wipe.
	var expID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,config,section,ssid,options,option_name,secret_digest,generated,status,created_by,created_at,new_ciphertext,old_ciphertext)
		VALUES($1,'uhttpd','main','',ARRAY['key'],'key',$2,false,'previewed',$3,NOW() - INTERVAL '2 hours','\x0102','\x0304') RETURNING id`,
		deviceID, secretDigest(key, "k"), userID).Scan(&expID); err != nil {
		t.Fatal(err)
	}
	a.expireStalePreviews(ctx)
	assertWiped(expID, "expired")

	// Startup recovery wipe on interrupted applying row.
	var recID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,config,section,ssid,options,option_name,secret_digest,generated,status,created_by,applied_at,new_ciphertext,old_ciphertext)
		VALUES($1,'snmpd','cfg','',ARRAY['community'],'community',$2,false,'applying',$3,NOW(),'\x0506','\x0708') RETURNING id`,
		deviceID, secretDigest(key, "comm"), userID).Scan(&recID); err != nil {
		t.Fatal(err)
	}
	a.recoverInterruptedRuns(ctx)
	assertWiped(recID, "failed")
}

func TestSecretOptionListAndPasswordRules(t *testing.T) {
	cfg := uciConfig{
		"wireless.home":      "wifi-iface",
		"wireless.home.r0kh": "aa:bb:cc:dd:ee:ff,nas1,00112233\nff:ee:dd:cc:bb:aa,nas2,44556677",
		"wireless.home.r1kh": "aa:bb:cc:dd:ee:ff,aa:bb:cc:dd:ee:ff,00112233",
	}
	if _, _, reason := secretOptionPolicy(cfg, "wireless", "home", "r0kh"); !strings.Contains(reason, "several entries") {
		t.Errorf("multi-entry list must be refused, got %q", reason)
	}
	if _, _, reason := secretOptionPolicy(cfg, "wireless", "home", "r1kh"); reason != "" {
		t.Errorf("single-entry list must be allowed, got %q", reason)
	}
	if !secretOptionIsList("r0kh") || !secretOptionIsList("r1kh") || secretOptionIsList("key") {
		t.Error("only r0kh and r1kh are list options")
	}
	for _, tc := range []struct {
		cfg, opt string
		want     bool
	}{
		{"uhttpd", "key", true}, {"wireless", "r0kh", true}, {"wireless", "r1kh", true},
		{"network", "private_key", true}, {"network", "preshared_key", true},
		{"wireless", "key", false}, {"network", "password", false}, {"ddns", "password", false}, {"snmpd", "community", false},
	} {
		if got := secretOptionNeedsPassword(tc.cfg, tc.opt); got != tc.want {
			t.Errorf("%s.%s needs password = %v, want %v", tc.cfg, tc.opt, got, tc.want)
		}
	}
}

// Apply refuses without the typed device name and, for TLS/roaming/VPN keys, without the
// signed-in user's password; the legacy Wi-Fi passphrase routes never see these rows.
func TestSecretChangeApplyGuardsDB(t *testing.T) {
	db := newEnrollmentTestDB(t)
	if db == nil {
		return
	}
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()
	insert := func(cfgName, section, option string) int64 {
		var id int64
		if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,config,section,ssid,options,option_name,secret_digest,generated,status,created_by)
			VALUES($1,$2,$3,'',ARRAY[$4::text],$4,'d',false,'previewed',$5) RETURNING id`, deviceID, cfgName, section, option, userID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	apply := func(h http.HandlerFunc, id int64, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/devices/"+deviceID+"/secrets/x/apply", strings.NewReader(body))
		req.SetPathValue("id", deviceID)
		req.SetPathValue("change", strconv.FormatInt(id, 10))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	status := func(id int64) string {
		var s string
		if err := db.QueryRow(ctx, `SELECT status FROM wifi_secret_changes WHERE id=$1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	ddns := insert("ddns", "myddns", "password")
	if code := apply(a.applySecretChange, ddns, `{"confirm_name":"wrong"}`); code != http.StatusBadRequest || status(ddns) != "previewed" {
		t.Fatalf("wrong device name: code=%d status=%s", code, status(ddns))
	}
	if code := apply(a.applySecretChange, ddns, `{}`); code != http.StatusBadRequest || status(ddns) != "previewed" {
		t.Fatalf("missing device name: code=%d status=%s", code, status(ddns))
	}

	tls := insert("uhttpd", "main", "key")
	if code := apply(a.applySecretChange, tls, `{"confirm_name":"test-router","admin_password":"not-the-password"}`); code != http.StatusForbidden || status(tls) != "previewed" {
		t.Fatalf("wrong password must stop a TLS key change: code=%d status=%s", code, status(tls))
	}
	if code := apply(a.applySecretChange, tls, `{"confirm_name":"test-router"}`); code != http.StatusForbidden || status(tls) != "previewed" {
		t.Fatalf("missing password must stop a TLS key change: code=%d status=%s", code, status(tls))
	}

	// The Wi-Fi passphrase apply route cannot pick up a general secret row.
	if code := apply(a.applyWifiSecret, ddns, `{"acknowledge_disconnect":true}`); code != http.StatusNotFound || status(ddns) != "previewed" {
		t.Fatalf("legacy route on a general row: code=%d status=%s", code, status(ddns))
	}

	// Bad bodies are refused instead of being half-read.
	for _, body := range []string{`{"confirm_name":"test-router","password":"x"}`, `{"confirm_name":`, `{"confirm_name":"test-router"} {}`, ``} {
		if code := apply(a.applySecretChange, ddns, body); code != http.StatusBadRequest || status(ddns) != "previewed" {
			t.Fatalf("body %q: code=%d status=%s", body, code, status(ddns))
		}
	}

	// And the general routes cannot pick up a Wi-Fi passphrase row.
	var legacy int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,section,ssid,options,generated,status,created_by)
		VALUES($1,'default_radio0','Home',ARRAY['key'],false,'previewed',$2) RETURNING id`, deviceID, userID).Scan(&legacy); err != nil {
		t.Fatal(err)
	}
	if code := apply(a.applySecretChange, legacy, `{"confirm_name":"test-router","acknowledge_disconnect":true}`); code != http.StatusNotFound || status(legacy) != "previewed" {
		t.Fatalf("general route on a passphrase row: code=%d status=%s", code, status(legacy))
	}
	list := func(h http.HandlerFunc) string {
		req := httptest.NewRequest(http.MethodGet, "/api/devices/"+deviceID+"/x", nil)
		req.SetPathValue("id", deviceID)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	if body := list(a.listSecretChanges); strings.Contains(body, `"default_radio0"`) || !strings.Contains(body, `"myddns"`) {
		t.Fatalf("general list must show only general rows: %s", body)
	}
	if body := list(a.listWifiSecrets); strings.Contains(body, `"myddns"`) || !strings.Contains(body, "default_radio0") {
		t.Fatalf("passphrase list must show only passphrase rows: %s", body)
	}
}
