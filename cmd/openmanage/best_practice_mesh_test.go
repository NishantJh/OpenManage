package main

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func meshAP() uciConfig {
	return uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.country": "DE",
		"wireless.w0": "wifi-iface", "wireless.w0.device": "radio0", "wireless.w0.mode": "ap", "wireless.w0.ssid": "Home", "wireless.w0.encryption": "sae", "wireless.w0.ieee80211w": "2",
		"wireless.m0": "wifi-iface", "wireless.m0.device": "radio0", "wireless.m0.mode": "mesh", "wireless.m0.mesh_id": "mesh", "wireless.m0.key": "meshsecret",
		"wireless.w1": "wifi-iface", "wireless.w1.device": "radio0", "wireless.w1.mode": "ap", "wireless.w1.wds": "1", "wireless.w1.ssid": "Home", "wireless.w1.encryption": "sae", "wireless.w1.ieee80211w": "2",
	}
}

func TestMeshFindingAndFix(t *testing.T) {
	cfg := meshAP()
	got := practiceCodes(practiceChecks(practiceDevice{ID: "1", Name: "a", Role: "access_point", Cfg: cfg}))
	if !strings.Contains(got, "mesh_on_ap:m0") || !strings.Contains(got, "mesh_on_ap:w1") {
		t.Fatalf("codes = %s", got)
	}
	if strings.Contains(practiceCodes(practiceChecks(practiceDevice{ID: "2", Name: "r", Role: "router", Cfg: cfg})), "mesh_on_ap") {
		t.Error("router flagged")
	}
	cfg["wireless.m0.disabled"] = "1"
	if strings.Contains(practiceCodes(practiceChecks(practiceDevice{ID: "1", Name: "a", Role: "access_point", Cfg: cfg})), "mesh_on_ap:m0") {
		t.Error("disabled mesh flagged")
	}
	cfg = meshAP()
	ch, info, ok := practiceFix(cfg, "mesh_on_ap:m0")
	if !ok || len(ch) != 1 || ch[0].Setting != "wireless.m0.disabled" || ch[0].Value != "1" || !info.Disruptive {
		t.Errorf("mesh fix = %+v %+v %v", ch, info, ok)
	}
	ch, _, ok = practiceFix(cfg, "mesh_on_ap:w1")
	if !ok || ch[0].Setting != "wireless.w1.wds" || ch[0].Value != "0" {
		t.Errorf("wds fix = %+v %v", ch, ok)
	}
	if _, _, ok := practiceFix(cfg, "mesh_on_ap:w0"); ok {
		t.Error("plain AP interface got a mesh fix")
	}
	// SSID and key are never part of the fix.
	for _, c := range ch {
		if strings.Contains(c.Setting, "ssid") || strings.Contains(c.Setting, "key") {
			t.Error("fix touches ssid or key")
		}
	}
}

func TestMeshUplinkProof(t *testing.T) {
	cases := []struct {
		name   string
		medium string
		known  bool
		lines  []string
		ok     bool
	}{
		{"cabled, no peers", mediumCable, true, []string{"meshpeers 0", "wdspeers 0"}, true},
		{"Wi-Fi backhaul, no peers", mediumWifiBackhaul, true, []string{"meshpeers 0", "wdspeers 0"}, false},
		{"no stored uplink", "", false, []string{"meshpeers 0", "wdspeers 0"}, false},
		{"cabled, mesh peers connected", mediumCable, true, []string{"meshpeers 2", "wdspeers 0"}, false},
		{"cabled, wds peers", mediumCable, true, []string{"meshpeers 0", "wdspeers 1"}, false},
		{"garbage peer count", mediumCable, true, []string{"meshpeers x", "wdspeers 0"}, false},
		{"unknown medium", "bridge", true, []string{"meshpeers 0", "wdspeers 0"}, false},
	}
	for _, c := range cases {
		u := parseMeshUplink(c.lines)
		u.Medium, u.LinkKnown = c.medium, c.known
		if ok, why := meshUplinkProof(u); ok != c.ok || (!ok && why == "") {
			t.Errorf("%s: ok=%v why=%q", c.name, ok, why)
		}
	}
}

func TestMeshOffAllowedOnlyForDisabled(t *testing.T) {
	cfg := meshAP()
	if f, _ := settingsField("wireless.m0.disabled"); true {
		if _, ok := readSettingFromConfig(cfg, f); !ok {
			t.Error("mesh disabled should be readable")
		}
	}
	f, _ := settingsField("wireless.m0.ssid")
	if _, ok := readSettingFromConfig(cfg, f); ok {
		t.Error("other mesh options must stay locked")
	}
}

func TestMeshProofNeedsPeerCounts(t *testing.T) {
	for _, lines := range [][]string{
		{},
		{"meshpeers 0"},
		{"wdspeers 0"},
		{"meshpeers ?", "wdspeers 0"},
	} {
		u := parseMeshUplink(lines)
		u.Medium, u.LinkKnown = mediumCable, true
		if ok, _ := meshUplinkProof(u); ok {
			t.Errorf("proof passed with %v", lines)
		}
	}
}

// runMeshProbe runs the real peer-count script under sh with stub tools.
func runMeshProbe(t *testing.T, stubs map[string]string) []string {
	t.Helper()
	root := t.TempDir()
	sys := filepath.Join(root, "sys")
	if err := os.MkdirAll(filepath.Join(sys, "phy0-mesh0"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	all := map[string]string{"iw": "exit 1"}
	for k, v := range stubs {
		all[k] = v
	}
	for name, body := range all {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("/bin/sh", "-c", meshProbeScript(sys))
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	return splitInventorySections(string(out))["uplink"]
}

func TestMeshProbeScriptCountsPeersFailsClosed(t *testing.T) {
	// iw errors out: peers must read "?", never 0, and the app must refuse.
	u := parseMeshUplink(runMeshProbe(t, nil))
	u.Medium, u.LinkKnown = mediumCable, true
	if u.MeshPeers != 1<<20 {
		t.Fatalf("iw failure = %+v", u)
	}
	if ok, _ := meshUplinkProof(u); ok {
		t.Fatal("iw failure must not prove safety")
	}

	// iw works and shows no peers: the proof depends only on the stored medium.
	iwOK := `case "$*" in dev) printf 'phy#0\n\tInterface mesh0\n';; *info*) echo 'type mesh point';; *station*) : ;; esac`
	u = parseMeshUplink(runMeshProbe(t, map[string]string{"iw": iwOK}))
	u.Medium, u.LinkKnown = mediumCable, true
	if !u.MeshSeen || !u.WDSSeen || u.MeshPeers != 0 {
		t.Fatalf("clean probe = %+v", u)
	}
	if ok, why := meshUplinkProof(u); !ok {
		t.Fatalf("clean probe refused: %s", why)
	}

	// A connected mesh station is counted.
	withPeer := `case "$*" in dev) printf 'phy#0\n\tInterface mesh0\n';; *info*) echo 'type mesh point';; *station*) echo Station aa:bb:cc:dd:ee:ff;; esac`
	u = parseMeshUplink(runMeshProbe(t, map[string]string{"iw": withPeer}))
	u.Medium, u.LinkKnown = mediumCable, true
	if u.MeshPeers != 1 {
		t.Fatalf("peer count = %+v", u)
	}
	if ok, _ := meshUplinkProof(u); ok {
		t.Fatal("a connected mesh peer must keep meshing on")
	}
}

func TestMeshGateBlocksUnprovenMeshOff(t *testing.T) {
	good := func() (meshUplink, bool) {
		return meshUplink{Medium: mediumCable, LinkKnown: true, MeshSeen: true, WDSSeen: true}, true
	}
	never := func() (meshUplink, bool) { t.Fatal("probe ran for a non-mesh change"); return meshUplink{}, false }
	cfg := meshAP()
	offMesh := []configBatchItem{{Setting: "wireless.m0.disabled", OldValue: "", NewValue: "1"}}
	offWDS := []configBatchItem{{Setting: "wireless.w1.wds", OldValue: "1", NewValue: "0"}}

	// Ordinary edits (including turning a plain network off, or WDS on) never probe.
	for _, items := range [][]configBatchItem{
		{{Setting: "wireless.w0.disabled", NewValue: "1"}},
		{{Setting: "wireless.w0.ssid", NewValue: "x"}},
		{{Setting: "wireless.w1.wds", OldValue: "0", NewValue: "1"}},
	} {
		if st, _ := meshGate(cfg, items, never); st != 0 {
			t.Errorf("gated %+v", items)
		}
	}
	// Meshing off needs the probe, whichever way it is written.
	for _, items := range [][]configBatchItem{offMesh, offWDS, {{Setting: "wireless.w1.disabled", NewValue: "1"}}} {
		if st, _ := meshGate(cfg, items, func() (meshUplink, bool) { return meshUplink{}, false }); st != http.StatusBadGateway {
			t.Errorf("probe failure status = %d for %+v", st, items)
		}
		wifi := func() (meshUplink, bool) {
			return meshUplink{Medium: mediumWifiBackhaul, LinkKnown: true, MeshSeen: true, WDSSeen: true}, true
		}
		if st, msg := meshGate(cfg, items, wifi); st != http.StatusConflict || msg == "" {
			t.Errorf("wireless uplink status = %d for %+v", st, items)
		}
		if st, msg := meshGate(cfg, items, good); st != 0 {
			t.Errorf("proven wired refused: %d %s", st, msg)
		}
	}
	// A mesh that is already off is not a mesh-off write.
	cfg["wireless.m0.disabled"] = "1"
	if st, _ := meshGate(cfg, offMesh, never); st != 0 {
		t.Error("already-disabled mesh was gated")
	}
}
