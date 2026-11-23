package main

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"rsc.io/qr"
)

func guestCfg(extra map[string]string) uciConfig {
	cfg := uciConfig{
		"network.lan":                          "interface",
		"network.guest":                        "interface",
		"wireless.gw0":                         "wifi-iface",
		"wireless.gw0.device":                  "radio0",
		"wireless.gw0.mode":                    "ap",
		"wireless.gw0.network":                 "guest",
		"wireless.gw0.ssid":                    "Guest",
		"wireless.gw0.encryption":              "psk2",
		"wireless.gw0.key":                     "correct-horse",
		"wireless.main":                        "wifi-iface",
		"wireless.main.network":                "lan",
		"wireless.main.ssid":                   "Home",
		"wireless.main.encryption":             "sae-mixed",
		"wireless.main.key":                    "main-secret-pass",
		"wireless.@wifi-iface[2]":              "wifi-iface",
		"wireless.@wifi-iface[2].network":      "lan guest",
		"wireless.@wifi-iface[2].ssid":         "Anon",
		"wireless.@wifi-iface[2].encryption":   "sae",
		"wireless.@wifi-iface[2].sae_password": "sae-pass-1",
	}
	for k, v := range extra {
		cfg[k] = v
	}
	return cfg
}

func TestBuildGuestGroupsAcrossDevices(t *testing.T) {
	ap := guestAP{Section: "gw0", SSID: "Guest", Network: "guest", Security: "psk2", passphrase: "same-secret", QRSupported: true, wifiType: "WPA"}
	groups := buildGuestGroups([]guestGroupInput{
		{DeviceID: "d1", DeviceName: "Router", APs: []guestAP{ap}},
		{DeviceID: "d2", DeviceName: "Hall AP", APs: []guestAP{ap}},
	})
	if len(groups) != 1 {
		t.Fatalf("got %d groups", len(groups))
	}
	g := groups[0]
	if !g.Uniform || g.QRDeviceID == "" || len(g.Devices) != 2 {
		t.Fatalf("one uniform code expected, got %#v", g)
	}
	// A different passphrase on one device must block the single-code claim.
	other := ap
	other.passphrase = "different"
	groups = buildGuestGroups([]guestGroupInput{
		{DeviceID: "d1", DeviceName: "Router", APs: []guestAP{ap}},
		{DeviceID: "d2", DeviceName: "Hall AP", APs: []guestAP{other}},
	})
	if groups[0].Uniform || groups[0].Note == "" {
		t.Fatalf("mismatched passwords must be reported, got %#v", groups[0])
	}
}

func TestGuestPayloadEscaping(t *testing.T) {
	ap := guestAP{SSID: `a;b,c:d"e\f`, passphrase: `p;w,d:"\x`, QRSupported: true, wifiType: "WPA"}
	got, err := guestWifiPayload(ap)
	if err != nil {
		t.Fatal(err)
	}
	want := `WIFI:T:WPA;S:a\;b\,c\:d\"e\\f;P:p\;w\,d\:\"\\x;H:false;;`
	if got != want {
		t.Fatalf("payload\n got %s\nwant %s", got, want)
	}
}

func TestGuestPayloadHiddenAndNopass(t *testing.T) {
	got, _ := guestWifiPayload(guestAP{SSID: "Open", Hidden: true, QRSupported: true, wifiType: "nopass", passphrase: "ignored"})
	if got != "WIFI:T:nopass;S:Open;H:true;;" {
		t.Fatalf("got %s", got)
	}
	if _, err := guestWifiPayload(guestAP{SSID: "x", QRSupported: true, wifiType: "WPA"}); err == nil {
		t.Fatal("empty WPA passphrase must be refused")
	}
	if _, err := guestWifiPayload(guestAP{SSID: "x", wifiType: "WPA", passphrase: "p"}); err == nil {
		t.Fatal("unsupported network must be refused")
	}
}

func TestWifiSecurityMapping(t *testing.T) {
	cases := map[string]string{
		"psk": "WPA", "psk2": "WPA", "psk2+ccmp": "WPA", "psk-mixed": "WPA", "psk-mixed+tkip+ccmp": "WPA",
		"sae": "WPA", "sae-mixed": "WPA", "none": "nopass", "": "nopass", "owe": "nopass",
		"wep": "", "wep-open": "", "wpa": "", "wpa2": "", "wpa3": "", "wpa2+ccmp": "", "wpa3-mixed": "", "owe-transition": "",
	}
	for enc, want := range cases {
		_, got, reason := wifiSecurity(enc)
		if got != want {
			t.Errorf("%q: type %q, want %q", enc, got, want)
		}
		if (want == "") != (reason != "") {
			t.Errorf("%q: reason %q inconsistent", enc, reason)
		}
	}
}

func TestGuestDetection(t *testing.T) {
	aps := guestAccessPoints(guestCfg(nil), "", nil)
	if len(aps) != 2 {
		t.Fatalf("got %d guest APs, want 2: %+v", len(aps), aps)
	}
	for _, ap := range aps {
		if ap.Network != "guest" || !ap.QRSupported {
			t.Errorf("unexpected AP %+v", ap)
		}
	}
	sae := aps[0]
	if sae.Section != "@wifi-iface[2]" || sae.passphrase != "sae-pass-1" {
		t.Errorf("sae AP: %+v", sae)
	}
	if aps[1].passphrase != "correct-horse" {
		t.Errorf("psk AP passphrase wrong")
	}

	// main network, missing network section, station mode and bad names are all rejected.
	if n := len(guestAccessPoints(guestCfg(map[string]string{"network.guest": "", "wireless.@wifi-iface[2].network": "lan"}), "", nil)); n != 0 {
		// network.guest set to "" is treated as missing
		t.Errorf("missing network section accepted: %d", n)
	}
	cfg := guestCfg(map[string]string{"wireless.gw0.mode": "sta"})
	delete(cfg, "wireless.@wifi-iface[2]")
	if n := len(guestAccessPoints(cfg, "", nil)); n != 0 {
		t.Errorf("sta mode accepted: %d", n)
	}
	for _, bad := range []string{"lan", "wan", "guest-1", "Guest", "myguest", "guest" + strings.Repeat("a", 28)} {
		cfg := guestCfg(map[string]string{"network." + bad: "interface", "wireless.gw0.network": bad})
		delete(cfg, "wireless.@wifi-iface[2]")
		if n := len(guestAccessPoints(cfg, "", nil)); n != 0 {
			t.Errorf("network name %q accepted", bad)
		}
	}
	cfg = guestCfg(map[string]string{"wireless.gw0.network": "lan\nguest2", "network.guest2": "interface"})
	delete(cfg, "wireless.@wifi-iface[2]")
	if aps := guestAccessPoints(cfg, "", nil); len(aps) != 1 || aps[0].Network != "guest2" {
		t.Errorf("list value not handled: %+v", aps)
	}
}

func TestGuestUnsupportedAndHidden(t *testing.T) {
	cfg := guestCfg(map[string]string{"wireless.gw0.encryption": "wpa2", "wireless.gw0.hidden": "1", "wireless.gw0.disabled": "1"})
	delete(cfg, "wireless.@wifi-iface[2]")
	ap := guestAccessPoints(cfg, "", nil)[0]
	if ap.QRSupported || ap.Reason == "" || !ap.Hidden || !ap.Disabled {
		t.Fatalf("unexpected %+v", ap)
	}
	cfg = guestCfg(map[string]string{"wireless.gw0.key": ""})
	delete(cfg, "wireless.@wifi-iface[2]")
	if ap := guestAccessPoints(cfg, "", nil)[0]; ap.QRSupported {
		t.Fatal("WPA without passphrase must be unsupported")
	}
}

func TestGuestListJSONHasNoPassphrase(t *testing.T) {
	// The listing struct has no passphrase field; marshal it to prove nothing leaks.
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, guestWifiList{Networks: guestAccessPoints(guestCfg(nil), "", nil)})
	body := rec.Body.String()
	for _, secret := range []string{"correct-horse", "sae-pass-1", "passphrase"} {
		if strings.Contains(body, secret) {
			t.Fatalf("listing leaks %q: %s", secret, body)
		}
	}
}

func TestGuestQRSVGWellFormedAndOpaque(t *testing.T) {
	payload, err := guestWifiPayload(guestAccessPoints(guestCfg(nil), "", nil)[1])
	if err != nil {
		t.Fatal(err)
	}
	svg, err := guestQRSVG(payload)
	if err != nil {
		t.Fatal(err)
	}
	text := string(svg)
	for _, leak := range []string{"correct-horse", "Guest", "WIFI:", "href", "<script", "<text"} {
		if strings.Contains(text, leak) {
			t.Errorf("svg contains %q", leak)
		}
	}
	dec := xml.NewDecoder(strings.NewReader(text))
	for {
		if _, err := dec.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("svg is not well-formed: %v", err)
		}
	}
	code, err := qr.Encode(payload, qr.M)
	if err != nil {
		t.Fatal(err)
	}
	total := code.Size + 8
	if !strings.Contains(text, `viewBox="0 0 `+strconv.Itoa(total)+" "+strconv.Itoa(total)+`"`) {
		t.Errorf("viewBox does not match code size %d", code.Size)
	}
	modules := 0
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				modules++
			}
		}
	}
	if got := strings.Count(text, "h1v1h-1z"); got != modules {
		t.Errorf("svg has %d modules, code has %d", got, modules)
	}
}

func TestGuestEndpointsRejectReadonlyBeforeAnyLookup(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	for _, role := range []string{"readonly", ""} {
		for name, call := range map[string]func(*app, http.ResponseWriter, *http.Request){
			"list": (*app).listGuestWifi, "qr": (*app).guestWifiQR,
		} {
			req := httptest.NewRequest(http.MethodGet, "/api/devices/"+id+"/guest-wifi", nil)
			req.SetPathValue("id", id)
			req.SetPathValue("section", "gw0")
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			call(&app{}, rec, req) // nil db: any lookup would panic
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s as %q: got %d, want 403", name, role, rec.Code)
			}
		}
	}
}

func TestGuestQRAuditDoesNotContainPassphrase(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	rawKey := []byte("01234567890123456789012345678901")
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(rawKey))
	export := `package network

config interface 'guest'
	option proto 'static'

package wireless

config wifi-iface 'gw0'
	option device 'radio0'
	option mode 'ap'
	option network 'guest'
	option ssid 'Guest'
	option encryption 'psk2'
	option key 'sentinel-passphrase-123'
`
	ct, err := sealSecret(rawKey, []byte(export), configSnapshotAAD(deviceID))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext) VALUES($1,'d',1,1,$2)`, deviceID, ct); err != nil {
		t.Fatal(err)
	}
	a := &app{db: db}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetPathValue("id", deviceID)
	req.SetPathValue("section", "gw0")
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "operator"}))
	rec := httptest.NewRecorder()
	a.guestWifiQR(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "image/svg+xml" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers: %v", rec.Header())
	}
	var details, action string
	if err := db.QueryRow(ctx, `SELECT action, details::text FROM audit_events WHERE resource_id=$1`, deviceID).Scan(&action, &details); err != nil {
		t.Fatal(err)
	}
	if action != "guest_wifi.qr_fetch" || strings.Contains(details, "sentinel-passphrase") || strings.Contains(details, "WIFI:") {
		t.Fatalf("audit row %s %s", action, details)
	}
	if !strings.Contains(details, "Guest") {
		t.Fatalf("audit lacks ssid: %s", details)
	}
}

func TestUCITrue(t *testing.T) {
	for v, want := range map[string]bool{"1": true, "true": true, "on": true, "yes": true, "enabled": true, "0": false, "": false, "off": false, "no": false} {
		if got := uciTrue(v); got != want {
			t.Errorf("uciTrue(%q) = %v", v, got)
		}
	}
}
