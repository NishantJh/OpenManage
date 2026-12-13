package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const vlanSSIDWirelessConfig = `package wireless

config wifi-device 'radio0'
	option band '2g'

config wifi-device 'radio1'
	option band '5g'

config wifi-iface 'default_radio0'
	option device 'radio0'
	option ssid 'Main'
	option network 'lan'
`

func TestVLANSSIDPlan(t *testing.T) {
	cfg, err := parseUCIExport(vlanSSIDWirelessConfig)
	if err != nil {
		t.Fatal(err)
	}
	ops, undo, changes, msg := vlanSSIDPlan(cfg, "guest", "Guest Wi-Fi", "guestwi", true, vlanSSIDEncryption)
	if msg != "" {
		t.Fatal(msg)
	}
	if len(undo) != 2 {
		t.Fatalf("undo %#v", undo)
	}
	added, secret, isolate := 0, 0, 0
	for _, op := range ops {
		if op.Kind == "add_section" {
			added++
		}
		if op.Secret {
			secret++
			if op.Value != vlanSSIDKeyPlaceholder {
				t.Fatalf("secret value leaked: %#v", op)
			}
		}
		if op.Option == "isolate" && op.Value == "1" {
			isolate++
		}
	}
	if added != 2 || secret != 2 || isolate != 2 {
		t.Fatalf("ops added=%d secret=%d isolate=%d", added, secret, isolate)
	}
	for _, c := range changes {
		if strings.HasSuffix(c.Path, ".key") && !c.Redacted {
			t.Fatalf("key change must be redacted: %#v", c)
		}
	}
	if _, _, _, msg := vlanSSIDPlan(cfg, "guest", "Main", "main", false, vlanSSIDEncryption); msg == "" {
		t.Fatal("a duplicate SSID must be refused")
	}
}

func TestVLANSSIDSecretHandling(t *testing.T) {
	cfg, err := parseUCIExport(vlanSSIDWirelessConfig)
	if err != nil {
		t.Fatal(err)
	}
	ops, _, _, msg := vlanSSIDPlan(cfg, "guest", "Guest", "guest", false, vlanSSIDEncryption)
	if msg != "" {
		t.Fatal(msg)
	}
	if v := vlanApplyValues(ops[len(ops)-1], "correct horse battery"); v["key"] != "correct horse battery" {
		t.Fatalf("secret not substituted: %#v", v)
	}
	// Verification ignores the secret value.
	after := cloneUCI(cfg)
	for _, op := range ops {
		if op.Kind == "add_section" {
			after[op.Config+"."+op.Section] = op.Type
		} else if !op.Secret {
			after[op.Config+"."+op.Section+"."+op.Option] = op.Value
		} else {
			after[op.Config+"."+op.Section+"."+op.Option] = "a-real-passphrase"
		}
	}
	if !verifyVLANApply(after, ops, "a-real-passphrase") {
		t.Fatal("verification must compare the real secret value")
	}
	if verifyVLANApply(after, ops, "") || verifyVLANApply(after, ops, "wrong") {
		t.Fatal("verification must fail for an empty or wrong secret")
	}
}

func TestVLANSSIDDigestIgnoresKey(t *testing.T) {
	a := uciConfig{"wireless.sec": "wifi-iface", "wireless.sec.ssid": "Guest", "wireless.sec.key": "one"}
	b := uciConfig{"wireless.sec": "wifi-iface", "wireless.sec.ssid": "Guest", "wireless.sec.key": "two"}
	if vlanApplySectionDigest(a, "wireless", "sec") != vlanApplySectionDigest(b, "wireless", "sec") {
		t.Fatal("the key must not affect a guard digest")
	}
	b["wireless.sec.ssid"] = "Other"
	if vlanApplySectionDigest(a, "wireless", "sec") == vlanApplySectionDigest(b, "wireless", "sec") {
		t.Fatal("a non-secret change must change the digest")
	}
}

func TestVLANSSIDAdminOnly(t *testing.T) {
	for _, role := range []string{"operator", "readonly"} {
		for name, handler := range map[string]http.HandlerFunc{
			"preview": (&app{}).previewVLANSSID,
			"list":    (&app{}).listVLANSSID,
		} {
			req := httptest.NewRequest("POST", "/api/network/vlan-ssid-applies/preview", strings.NewReader(`{"ap_apply_id":1,"ssid":"Guest"}`))
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			handler(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s/%s: status %d", name, role, rec.Code)
			}
		}
	}
}

func TestVLANSSIDRunStoredAndWiped(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var apRun int64
	if err := a.db.QueryRow(ctx, `INSERT INTO vlan_ap_apply_runs
		(vlan_id,name,preset,ap_device_id,ap_name,status,expires_at)
		VALUES (20,'guest','guest',$1,'Attic AP','applied',NOW()+INTERVAL '10 minutes') RETURNING id`,
		ids["AP1"]).Scan(&apRun); err != nil {
		t.Fatal(err)
	}
	changes, _ := json.Marshal([]configChange{{Path: "wireless.omv_guest_radio0", Kind: "added", New: "wifi-iface"}})
	var id int64
	if err := a.db.QueryRow(ctx, `INSERT INTO vlan_ssid_runs
		(ap_apply_id,ap_device_id,ap_name,vlan_id,name,ssid,generated,status,secret_ciphertext,changes,expires_at)
		VALUES ($1,$2,'Attic AP',20,'guest','Guest',TRUE,'previewed',$4,$3,NOW()+INTERVAL '10 minutes') RETURNING id`,
		apRun, ids["AP1"], string(changes), []byte{1}).Scan(&id); err != nil {
		t.Fatal(err)
	}
	run, err := scanVLANSSIDRun(a.db.QueryRow(ctx, `SELECT `+vlanSSIDColumns+` FROM vlan_ssid_runs WHERE id=$1`, id))
	if err != nil {
		t.Fatal(err)
	}
	if run.SSID != "Guest" || !run.Generated || len(run.Changes) != 1 {
		t.Fatalf("run %#v", run)
	}
	a.finishVLANSSID(id, 20, ids["AP1"], "applied", "applied and verified", map[string]string{"wireless.omv_guest_radio0": "abc"}, false, "")
	run, err = scanVLANSSIDRun(a.db.QueryRow(ctx, `SELECT `+vlanSSIDColumns+` FROM vlan_ssid_runs WHERE id=$1`, id))
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "applied" || run.FinishedAt == nil || run.appliedGuard["wireless.omv_guest_radio0"] != "abc" {
		t.Fatalf("finished run %#v", run)
	}
	var secret []byte
	if err := a.db.QueryRow(ctx, `SELECT secret_ciphertext FROM vlan_ssid_runs WHERE id=$1`, id).Scan(&secret); err != nil {
		t.Fatal(err)
	}
	if len(secret) != 0 {
		t.Fatal("the sealed passphrase must be wiped after a terminal state")
	}
	var previewID int64
	if err := a.db.QueryRow(ctx, `INSERT INTO vlan_ssid_runs
		(ap_apply_id,ap_device_id,ap_name,vlan_id,name,ssid,generated,status,secret_ciphertext,expires_at)
		VALUES ($1,$2,'Attic AP',20,'guest','Guest Two',TRUE,'previewed',$3,NOW()+INTERVAL '10 minutes') RETURNING id`,
		apRun, ids["AP1"], []byte{2}).Scan(&previewID); err != nil {
		t.Fatal(err)
	}
	a.wipeVLANSSIDSecret(ctx, previewID)
	if err := a.db.QueryRow(ctx, `SELECT secret_ciphertext FROM vlan_ssid_runs WHERE id=$1`, previewID).Scan(&secret); err != nil {
		t.Fatal(err)
	}
	if len(secret) != 0 {
		t.Fatal("a stale preview must not keep its sealed passphrase")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/network/vlan-ssid-applies", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
	a.listVLANSSID(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
}

func TestVLANSSIDMoveBySSIDPlan(t *testing.T) {
	cfg, err := parseUCIExport(`package wireless

config wifi-device 'radio0'
	option band '2g'

config wifi-device 'radio1'
	option band '5g'

config wifi-iface 'om_guest_radio0'
	option device 'radio0'
	option mode 'ap'
	option ssid 'Guest-Wifi'
	option network 'lan'
	option encryption 'psk2'

config wifi-iface 'om_guest_radio1'
	option device 'radio1'
	option mode 'ap'
	option ssid 'Guest-Wifi'
	option network 'lan'
	option encryption 'psk2'

config wifi-iface 'default_radio0'
	option device 'radio0'
	option mode 'ap'
	option ssid 'Home'
	option network 'lan'
`)
	if err != nil {
		t.Fatal(err)
	}
	if msg := checkVLANSSIDSafety(cfg, wifiPackageInfo{Variant: variantFull}, "move", "", "Guest-Wifi"); msg != "" {
		t.Fatalf("unexpected safety error: %s", msg)
	}
	ssid, secs, ops, undo, changes, msg := vlanSSIDMoveBySSIDPlan(cfg, "guest", "Guest-Wifi")
	if msg != "" {
		t.Fatalf("unexpected move error: %s", msg)
	}
	if ssid != "Guest-Wifi" {
		t.Fatalf("ssid=%q", ssid)
	}
	if secs != "om_guest_radio0,om_guest_radio1" {
		t.Fatalf("secs=%q", secs)
	}
	if len(ops) != 2 || len(undo) != 2 || len(changes) != 2 {
		t.Fatalf("expected 2 ops/undo/changes, got %d/%d/%d", len(ops), len(undo), len(changes))
	}
	for i, op := range ops {
		if op.Option != "network" || op.Value != "guest" {
			t.Fatalf("op[%d]=%#v", i, op)
		}
		if undo[i].Option != "network" || undo[i].Value != "lan" {
			t.Fatalf("undo[%d]=%#v", i, undo[i])
		}
	}
	if _, _, _, _, _, msg := vlanSSIDMoveBySSIDPlan(cfg, "lan", "Guest-Wifi"); !strings.Contains(msg, "already points to lan") {
		t.Fatalf("expected already-points error, got %q", msg)
	}
	if _, _, _, _, _, msg := vlanSSIDMoveBySSIDPlan(cfg, "guest", "Missing"); msg == "" {
		t.Fatal("expected error for missing SSID")
	}
}
