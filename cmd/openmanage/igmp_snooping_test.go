package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const igmpRouterCfg = `package network

config device 'br_lan_dev'
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'
	list ports 'lan2'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
`

const igmpAPCfg = `package network

config device 'br_lan_dev'
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.10'
`

func TestDetectMDNSAndIPTVClients(t *testing.T) {
	t.Parallel()
	mdns, iptv := detectMDNSAndIPTVClients([]string{"Living Room Apple TV", "Brother Printer", "IPTV Box 1", "Laptop"})
	if len(mdns) != 2 {
		t.Fatalf("mdns = %v, want 2 items", mdns)
	}
	if len(iptv) != 1 || iptv[0] != "IPTV Box 1" {
		t.Fatalf("iptv = %v, want [IPTV Box 1]", iptv)
	}
	plainM, plainI := detectMDNSAndIPTVClients([]string{"Laptop", "Phone"})
	if len(plainM) != 0 || len(plainI) != 0 {
		t.Fatalf("normal home should not trigger mDNS/IPTV: mdns=%v iptv=%v", plainM, plainI)
	}
}

func TestPlanIGMPSnoopingGuardsAndUndo(t *testing.T) {
	t.Parallel()
	rCfg, err := parseUCIExport(igmpRouterCfg)
	if err != nil {
		t.Fatal(err)
	}
	apCfg, err := parseUCIExport(igmpAPCfg)
	if err != nil {
		t.Fatal(err)
	}

	// Non-bridge section refused.
	if _, msg := planIGMPSnooping(rCfg, "router", nil, true, igmpSnoopingRequest{
		Section: "lan", Enabled: true,
	}); msg == "" {
		t.Fatal("non-bridge section must be refused")
	}

	// AP without a router querier refuses enabling unless querier is set.
	if _, msg := planIGMPSnooping(apCfg, "access_point", nil, false, igmpSnoopingRequest{
		Section: "br_lan_dev", Enabled: true,
	}); !strings.Contains(msg, "querier") {
		t.Fatalf("AP without querier must be refused, got %q", msg)
	}

	// mDNS devices require explicit acknowledgement.
	if _, msg := planIGMPSnooping(rCfg, "router", []string{"Chromecast"}, true, igmpSnoopingRequest{
		Section: "br_lan_dev", Enabled: true,
	}); !strings.Contains(msg, "mDNS") {
		t.Fatalf("mDNS devices without ack must be refused, got %q", msg)
	}

	// Router enable with mDNS ack sets igmp_snooping=1 and multicast_querier=1, undo restores cleanly.
	plan, msg := planIGMPSnooping(rCfg, "router", []string{"Chromecast"}, false, igmpSnoopingRequest{
		Section: "br_lan_dev", Enabled: true, AcknowledgeMDNS: true,
	})
	if msg != "" {
		t.Fatal(msg)
	}
	cfg := cloneUCI(rCfg)
	applyOpsForTest(cfg, plan.Ops)
	if cfg["network.br_lan_dev.igmp_snooping"] != "1" || cfg["network.br_lan_dev.multicast_querier"] != "1" {
		t.Fatalf("unexpected enabled bridge state: %#v", cfg)
	}
	applyOpsForTest(cfg, plan.UndoOps)
	if _, ok := cfg["network.br_lan_dev.igmp_snooping"]; ok {
		t.Fatalf("undo should remove newly added igmp_snooping option, got %#v", cfg)
	}
}

func TestIGMPSnoopingAdminOnlyAndAttention(t *testing.T) {
	t.Parallel()
	id := "00000000-0000-4000-8000-000000000002"
	for _, role := range []string{"operator", "readonly"} {
		for name, h := range map[string]http.HandlerFunc{
			"get":     (&app{}).getDeviceIGMPSnooping,
			"preview": (&app{}).previewDeviceIGMPSnooping,
			"apply":   (&app{}).applyDeviceIGMPSnooping,
			"undo":    (&app{}).undoDeviceIGMPSnooping,
		} {
			req := httptest.NewRequest("POST", "/api/devices/"+id+"/igmp-snooping/preview", strings.NewReader(`{}`))
			req.SetPathValue("id", id)
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			h(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s/%s: status %d", name, role, rec.Code)
			}
		}
	}

	item := igmpAttentionItem(id, "Router", "IPTV interface detected.", time.Now())
	if item.Severity != "note" || !strings.Contains(item.Title, "IGMP") {
		t.Fatalf("unexpected igmp attention item: %#v", item)
	}
}
