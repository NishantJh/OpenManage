package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const watchcatRouterCfg = `package network

config interface 'wan'
	option proto 'dhcp'
	option device 'eth1'

config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
`

const watchcatAPCfg = `package network

config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.10'
	option gateway '192.168.1.1'
`

func TestWatchcatRecordClass(t *testing.T) {
	t.Parallel()
	cat, ent := recordClass("watchcat", "watchcat")
	if cat != "services" || ent != "watchcat" {
		t.Fatalf("recordClass(watchcat/watchcat) = (%q, %q), want (services, watchcat)", cat, ent)
	}
}

func TestPlanWatchcatGuardsAndUndo(t *testing.T) {
	t.Parallel()
	rCfg, err := parseUCIExport(watchcatRouterCfg)
	if err != nil {
		t.Fatal(err)
	}
	apCfg, err := parseUCIExport(watchcatAPCfg)
	if err != nil {
		t.Fatal(err)
	}

	// Missing package refused.
	if _, msg := planWatchcat(rCfg, "router", false, 0, watchcatRequest{Enabled: true}); !strings.Contains(msg, "package") {
		t.Fatalf("expected missing-package refusal, got %q", msg)
	}

	// 3-restart/24h breaker tripped refuses re-enable.
	if _, msg := planWatchcat(rCfg, "router", true, 3, watchcatRequest{Enabled: true}); !strings.Contains(msg, "3 restarts") {
		t.Fatalf("expected 3-restart breaker refusal, got %q", msg)
	}

	// Minimum 10 min wait enforced.
	if _, msg := planWatchcat(rCfg, "router", true, 0, watchcatRequest{
		Enabled: true, PingHost: "1.1.1.1", PeriodMinutes: 5,
	}); !strings.Contains(msg, "10 and 1440") {
		t.Fatalf("expected period min 10 refusal, got %q", msg)
	}

	// Invalid / injection ping host refused.
	for _, bad := range []string{"1.1.1.1; reboot", "127.0.0.1", "localhost", "0.0.0.0"} {
		if _, msg := planWatchcat(rCfg, "router", true, 0, watchcatRequest{
			Enabled: true, PingHost: bad, PeriodMinutes: 30,
		}); msg == "" {
			t.Errorf("bad ping_host %q must be refused", bad)
		}
	}

	// AP-only device with no WAN must ping local router IP, not 1.1.1.1.
	if _, msg := planWatchcat(apCfg, "access_point", true, 0, watchcatRequest{
		Enabled: true, PingHost: "1.1.1.1", PeriodMinutes: 30,
	}); !strings.Contains(msg, "local router") {
		t.Fatalf("AP-only public ping host must be refused, got %q", msg)
	}
	if _, msg := planWatchcat(apCfg, "access_point", true, 0, watchcatRequest{
		Enabled: true, PingHost: "192.168.1.1", PeriodMinutes: 30,
	}); msg != "" {
		t.Fatalf("AP-only pinging router 192.168.1.1 should succeed, got %q", msg)
	}

	// Valid enable builds forward ops + inverse delete, and disabling removes it cleanly.
	plan, msg := planWatchcat(rCfg, "router", true, 1, watchcatRequest{
		Enabled: true, PingHost: "9.9.9.9", PeriodMinutes: 20, PingPeriodMinutes: 2, ForceDelaySeconds: 45,
	})
	if msg != "" {
		t.Fatal(msg)
	}
	cfg := cloneUCI(rCfg)
	before := cloneUCI(cfg)
	applyOpsForTest(cfg, plan.Ops)
	if cfg["watchcat.om_watchcat.pinghosts"] != "9.9.9.9 1.1.1.1" || cfg["watchcat.om_watchcat_wan.mode"] != "restart_iface" || cfg["watchcat.om_watchcat_wan.interface"] != "wan" || cfg["watchcat.om_watchcat_wan.period"] != "10m" || cfg["watchcat.om_watchcat.period"] != "20m" || cfg["watchcat.om_watchcat.mode"] != "ping_reboot" {
		t.Fatalf("unexpected applied watchcat config: %#v", cfg)
	}
	offPlan, msg := planWatchcat(cfg, "router", true, 0, watchcatRequest{Enabled: false})
	if msg != "" {
		t.Fatal(msg)
	}
	applyOpsForTest(cfg, offPlan.Ops)
	if len(cfg) != len(before) {
		t.Fatalf("disable did not restore original key count: got %#v want %#v", cfg, before)
	}
}

func TestWatchcatAdminOnlyAndAttention(t *testing.T) {
	t.Parallel()
	id := "00000000-0000-4000-8000-000000000001"
	for _, role := range []string{"operator", "readonly"} {
		for name, h := range map[string]http.HandlerFunc{
			"get":     (&app{}).getDeviceWatchcat,
			"preview": (&app{}).previewDeviceWatchcat,
			"apply":   (&app{}).applyDeviceWatchcat,
			"undo":    (&app{}).undoDeviceWatchcat,
		} {
			req := httptest.NewRequest("POST", "/api/devices/"+id+"/watchcat/preview", strings.NewReader(`{}`))
			req.SetPathValue("id", id)
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			h(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s/%s: status %d", name, role, rec.Code)
			}
		}
	}

	warn := watchcatAttentionItem(id, "Router", 2, time.Now())
	if warn.Severity != "warning" {
		t.Fatalf("2 restarts severity = %q, want warning", warn.Severity)
	}
	prob := watchcatAttentionItem(id, "Router", 3, time.Now())
	if prob.Severity != "problem" || !strings.Contains(prob.Title, "paused") {
		t.Fatalf("3 restarts attention = %#v", prob)
	}
}

func TestUPnPRecordClass(t *testing.T) {
	if cat, ent := recordClass("upnpd", "upnpd"); cat != "services" || ent != "upnp" {
		t.Fatalf("upnpd class = %s / %s", cat, ent)
	}
}

func TestDDNSRecordClass(t *testing.T) {
	if cat, ent := recordClass("ddns", "service"); cat != "services" || ent != "ddns" {
		t.Fatalf("ddns class = %s / %s", cat, ent)
	}
}

func TestDDNSSectionValuesSkipSecrets(t *testing.T) {
	raw := map[string]any{"service_name": "duckdns.org", "domain": "a.example.net", "password": "hunter2", "update_url": "https://u:p@x.example/u"}
	got, err := sectionValuesForConfig("ddns", raw)
	if err != nil || got["service_name"] != "duckdns.org" || got["password"] != "" || got["update_url"] != "" {
		t.Fatalf("ddns values = %v, %v", got, err)
	}
	if _, err := sectionValuesForConfig("firewall", raw); err == nil {
		t.Fatal("other packages must still refuse secret options")
	}
}

func TestNetworkSectionValuesSkipWireGuardPrivateKey(t *testing.T) {
	raw := map[string]any{"proto": "wireguard", "private_key": "AAAA", "listen_port": "51820"}
	got, err := sectionValuesForConfig("network", raw)
	if err != nil || got["proto"] != "wireguard" || got["listen_port"] != "51820" {
		t.Fatalf("network values = %v, %v", got, err)
	}
	if _, has := got["private_key"]; has {
		t.Fatal("private key must not enter read-back values")
	}
}

func TestWatchcatHostListDiverseAndDeduped(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"192.168.1.1": "192.168.1.1 1.1.1.1 9.9.9.9",
		"1.1.1.1":     "1.1.1.1 9.9.9.9",
		"9.9.9.9":     "9.9.9.9 1.1.1.1",
	} {
		if got := watchcatHostList(in); got != want {
			t.Errorf("watchcatHostList(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWatchcatAPKeepsSingleLocalHostAndNoIfaceSection(t *testing.T) {
	t.Parallel()
	apCfg, _ := parseUCIExport(watchcatAPCfg)
	plan, msg := planWatchcat(apCfg, "access_point", true, 0, watchcatRequest{Enabled: true, PingHost: "192.168.1.1", PeriodMinutes: 30})
	if msg != "" {
		t.Fatal(msg)
	}
	cfg := cloneUCI(apCfg)
	applyOpsForTest(cfg, plan.Ops)
	if cfg["watchcat.om_watchcat.pinghosts"] != "192.168.1.1" {
		t.Fatalf("AP pinghosts = %q", cfg["watchcat.om_watchcat.pinghosts"])
	}
	if _, ok := cfg["watchcat."+watchcatIfaceSectionName]; ok {
		t.Fatal("AP must not get a restart_iface section")
	}
}
