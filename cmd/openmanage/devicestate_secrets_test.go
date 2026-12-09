package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Planted values that must never be stored readable (store review R8).
var plantedSecrets = []string{"4321-sim", "snmp-ro-string", "ddns-token-77", "urlpass99", "wps-1234", "listen-on-wan", "encoded-55"}

const fixtureSecrets = uciCoreFixture + `package network

config interface 'wwan'
	option proto 'qmi'
	option pincode '4321-sim'
	option username 'isp-login'

package wireless

config wifi-device 'radio0'
	option band '2g'
	option channel '6'

config wifi-iface 'main'
	option device 'radio0'
	option ssid 'Home'
	option encryption 'wpa2'
	option auth_server '192.168.1.10'
	option auth_port '1812'
	option auth_secret 'radius-shared'
	option wps_pin 'wps-1234'

package dhcp

config dnsmasq
	option authoritative '1'

package snmpd

config com2sec 'public'
	option community 'snmp-ro-string'

package ddns

config service 'home'
	option param_opt 'ddns-token-77'
	option param_enc 'encoded-55'
	option update_url 'https://me:urlpass99@dyn.example.net/update'

package minidlna

config minidlna 'config'
	option listen_http 'listen-on-wan'
`

func TestRecordsHoldNoPlantedSecret(t *testing.T) {
	recs := recordsOf(t, fixtureSecrets)
	raw, err := json.Marshal(recs)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range append(plantedSecrets, "radius-shared") {
		if strings.Contains(string(raw), v) {
			t.Errorf("records hold %q in plain text", v)
		}
	}
	got := map[string]deviceRecord{}
	for _, r := range recs {
		got[recordAddress(r)] = r
	}
	// Names the old test over-matched are readable again; typed categories stay readable.
	ap := got["wifi / network on AP / Home@radio0"]
	if ap.Fields["auth_server"] != "192.168.1.10" || ap.Fields["auth_port"] != "1812" || ap.Fields["auth_secret_digest"] == "" || ap.Fields["wps_pin_digest"] == "" {
		t.Errorf("wifi fields: %v", ap.Fields)
	}
	wwan := got["network / interface / wwan"]
	if wwan.Fields["pincode_digest"] == "" || wwan.Fields["username"] != "isp-login" {
		t.Errorf("wwan fields: %v", wwan.Fields)
	}
	// A package with no typed category keeps option names only.
	web := got["other / uci section / minidlna.minidlna.config"]
	if web.Fields["listen_http_digest"] == "" || web.Fields["listen_http"] != "" || web.Fields["type"] != "minidlna" {
		t.Errorf("other fields: %v", web.Fields)
	}
	snmp := got["other / uci section / snmpd.com2sec.public"]
	if snmp.Fields["community_digest"] == "" || snmp.Fields["community"] != "" || snmp.Fields["type"] != "com2sec" {
		t.Errorf("other fields: %v", snmp.Fields)
	}
}

func TestSecretOptionName(t *testing.T) {
	for opt, want := range map[string]bool{
		"key": true, "password": true, "auth_secret": true, "pincode": true, "pin": true, "wps_pin": true,
		"community": true, "param_opt": true, "param_enc": true, "private_key": true,
		"auth_server": false, "auth_port": false, "authoritative": false, "keepalive": false,
		"ping": false, "mapping": false, "ssid": false, "channel": false, "wpa_group_rekey": false,
	} {
		if got := secretOptionName(opt); got != want {
			t.Errorf("secretOptionName(%q)=%v, want %v", opt, got, want)
		}
	}
	for v, want := range map[string]bool{
		"https://me:pw@host/x": true, "ftp://:pw@host": true,
		"https://host:8080/x": false, "https://user@host/x": false, "10:20@x": false, "http://[::1]:80/": false,
	} {
		if got := hasURLCredentials(v); got != want {
			t.Errorf("hasURLCredentials(%q)=%v, want %v", v, got, want)
		}
	}
}

func TestSecretChangesCarryNoValue(t *testing.T) {
	before := recordsOf(t, fixtureSecrets)
	after := recordsOf(t, strings.NewReplacer("4321-sim", "9999-sim", "urlpass99", "urlpass00", "snmp-ro-string", "other-string", "listen-on-wan", "listen-on-lan").Replace(fixtureSecrets))
	cs := diffDeviceRecords("Hall AP", before, after)
	if len(cs) != 4 {
		t.Fatalf("changes=%d: %+v", len(cs), cs)
	}
	for _, c := range cs {
		line := c.Summary + "|" + c.Old + "|" + c.New
		if c.Old != "" || c.New != "" || !strings.Contains(c.Summary, "(value not shown)") {
			t.Errorf("change carries a value: %+v", c)
		}
		for _, v := range []string{"sim", "urlpass", "string", "listen-on"} {
			if strings.Contains(line, v) {
				t.Errorf("change line leaks %q: %s", v, line)
			}
		}
	}
	// The config history diff redacts the same options.
	b, _ := parseUCIExport(fixtureSecrets)
	a, _ := parseUCIExport(strings.NewReplacer("4321-sim", "9999-sim", "urlpass99", "urlpass00").Replace(fixtureSecrets))
	for _, c := range diffUCI(b, a) {
		if !c.Redacted || c.Old != "" || c.New != "" {
			t.Errorf("diffUCI shows a secret: %+v", c)
		}
	}
}

func TestChangeLineWithoutValues(t *testing.T) {
	for _, c := range []struct{ category, entity, key, field, kind, summary, want string }{
		{"wifi", "radio", "radio1", "channel", "changed", "Channel 36 → 44 on Hall AP 5 GHz radio", "Setting channel changed for radio radio1 on Hall AP"},
		{"network", "interface", "wan", "username", "changed", "Network interface wan: username a → b on Hall AP", "Setting username changed for network interface wan on Hall AP"},
		{"wifi", "network on AP", "Home@radio1", "encryption", "changed", "x psk2 → sae", "Setting encryption changed for Wi-Fi network Home on Hall AP"},
		{"wifi", "network on AP", "Home@radio1", "key_digest", "changed", "Password changed for Wi-Fi network Home on Hall AP (value not shown)", "Password changed for Wi-Fi network Home on Hall AP (value not shown)"},
		{"wifi", "network on AP", "Garden@radio1", "", "added", "New Wi-Fi network Garden on Hall AP", "New Wi-Fi network Garden on Hall AP"},
	} {
		if got := changeLineWithoutValues("Hall AP", c.category, c.entity, c.key, c.field, c.kind, c.summary); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// A dump of the store holds none of the planted values, and only an Admin's change list and
// attention card quote setting values.
func TestStoreHoldsNoSecretAndValuesAreAdminOnly(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, fixtureSecrets); fail != nil {
		t.Fatalf("%+v", fail)
	}
	changed := strings.NewReplacer("4321-sim", "9999-sim", "urlpass99", "urlpass00", "snmp-ro-string", "other-string",
		"listen-on-wan", "listen-on-lan", "option channel '6'", "option channel '11'", "isp-login", "isp-other").Replace(fixtureSecrets)
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, deviceID, "", false, changed); fail != nil {
		t.Fatalf("%+v", fail)
	}
	var dump string
	if err := db.QueryRow(ctx, `SELECT COALESCE((SELECT string_agg(fields::text, ' ') FROM device_records), '') || ' ' ||
		COALESCE((SELECT string_agg(summary || ' ' || old_value || ' ' || new_value, ' ') FROM device_changes), '')`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	for _, v := range append(plantedSecrets, "9999-sim", "urlpass00", "other-string", "listen-on-lan", "radius-shared") {
		if strings.Contains(dump, v) {
			t.Errorf("store holds %q in plain text", v)
		}
	}
	admin, err := a.deviceChanges(ctx, deviceID, 50, true)
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := a.deviceChanges(ctx, deviceID, 50, false)
	if err != nil || len(viewer) != len(admin) || len(viewer) != 6 {
		t.Fatalf("lists: admin=%d viewer=%d %v", len(admin), len(viewer), err)
	}
	join := func(vs []deviceChangeView) string {
		var s []string
		for _, v := range vs {
			s = append(s, v.Summary)
		}
		return strings.Join(s, "\n")
	}
	if got := join(admin); !strings.Contains(got, "Channel 6 → 11") || !strings.Contains(got, "isp-login → isp-other") {
		t.Errorf("admin list lost its values:\n%s", got)
	}
	got := join(viewer)
	for _, v := range []string{"→", "isp-login", "isp-other", " 11 "} {
		if strings.Contains(got, v) {
			t.Errorf("viewer list shows a value (%q):\n%s", v, got)
		}
	}
	if !strings.Contains(got, "Setting channel changed for radio radio0 on test-router") || !strings.Contains(got, "Setting username changed for network interface wwan on test-router") {
		t.Errorf("viewer list:\n%s", got)
	}
	items, err := a.attentionDriftItems(ctx, time.Now())
	if err != nil || len(items) != 1 {
		t.Fatalf("drift items: %d %v", len(items), err)
	}
	if !strings.Contains(items[0].Detail, "→") || strings.Contains(items[0].detailNoValues, "→") || !strings.Contains(items[0].detailNoValues, "Changed: ") {
		t.Errorf("card detail: admin=%q others=%q", items[0].Detail, items[0].detailNoValues)
	}

	// Rows written before this fix are blanked once by migration 088; harmless values stay.
	for _, r := range [][4]string{
		{"other", "listen_http", "0.0.0.0:80", "old-plain-value"},
		{"network", "pincode", "1111", "2222-old-pin"},
		{"network", "url", "https://a:hunter7@h/x", "https://h/x"},
		{"network", "ipaddr", "192.168.1.1", "192.168.1.2"},
		{"network", "server", "http://host:8080/a", "http://host:9090/a"},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO device_changes(device_id,category,entity,key,field,kind,summary,old_value,new_value,source,own_change)
			VALUES($1,$2,'e','k',$3,'changed',$4,$5,$6,'poll',false)`, deviceID, r[0], r[1], "x: "+r[2]+" → "+r[3], r[2], r[3]); err != nil {
			t.Fatal(err)
		}
	}
	sql, err := os.ReadFile("migrations/088_scrub_change_values.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT string_agg(summary || ' ' || old_value || ' ' || new_value, ' ') FROM device_changes`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"old-plain-value", "2222-old-pin", "hunter7"} {
		if strings.Contains(dump, v) {
			t.Errorf("migration 088 left %q", v)
		}
	}
	for _, v := range []string{"192.168.1.2", "http://host:9090/a", "Channel 6 → 11"} {
		if !strings.Contains(dump, v) {
			t.Errorf("migration 088 blanked a harmless value %q", v)
		}
	}
}
