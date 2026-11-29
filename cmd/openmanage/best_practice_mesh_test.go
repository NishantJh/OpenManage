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
	t.Parallel()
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
	t.Parallel()
	cases := []struct {
		name  string
		lines []string
		ok    bool
	}{
		{"bridge, gateway on wired port", []string{"default br-lan bridge", "gwport lan1 wired", "meshpeers 0", "wdspeers 0"}, true},
		{"plain wired default", []string{"default eth0 wired", "meshpeers 0", "wdspeers 0"}, true},
		{"gateway via mesh port", []string{"default br-lan bridge", "gwport mesh0 wireless", "meshpeers 1", "wdspeers 0"}, false},
		{"gateway port unknown", []string{"default br-lan bridge", "meshpeers 0", "wdspeers 0"}, false},
		{"default over wifi", []string{"default phy0-sta0 wireless", "meshpeers 0", "wdspeers 0"}, false},
		{"no default route", []string{"meshpeers 0", "wdspeers 0"}, false},
		{"wired but mesh peers connected", []string{"default br-lan bridge", "gwport lan1 wired", "meshpeers 2", "wdspeers 0"}, false},
		{"wired but wds peers", []string{"default br-lan bridge", "gwport lan1 wired", "meshpeers 0", "wdspeers 1"}, false},
		{"garbage peer count", []string{"default br-lan bridge", "gwport lan1 wired", "meshpeers x"}, false},
		{"bad kind ignored", []string{"default br-lan bogus", "meshpeers 0"}, false},
	}
	for _, c := range cases {
		if ok, why := meshUplinkProof(parseMeshUplink(c.lines)); ok != c.ok || (!ok && why == "") {
			t.Errorf("%s: ok=%v why=%q", c.name, ok, why)
		}
	}
}

func TestMeshOffAllowedOnlyForDisabled(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	for _, lines := range [][]string{
		{"default br-lan bridge", "gwport lan1 wired"},
		{"default br-lan bridge", "gwport lan1 wired", "meshpeers 0"},
		{"default br-lan bridge", "gwport lan1 wired", "wdspeers 0"},
		{"default br-lan bridge", "gwport lan1 wired", "meshpeers ?", "wdspeers 0"},
	} {
		if ok, _ := meshUplinkProof(parseMeshUplink(lines)); ok {
			t.Errorf("proof passed with %v", lines)
		}
	}
}

// runMeshProbe runs the real probe script under sh against a fake sysfs and stub tools.
func runMeshProbe(t *testing.T, stubs map[string]string) []string {
	t.Helper()
	root := t.TempDir()
	sys := filepath.Join(root, "sys")
	for _, d := range []string{"br-lan/bridge", "br-lan/brif/lan1", "br-lan/brif/lan2", "lan1", "lan2", "phy0-mesh0/wireless"} {
		if err := os.MkdirAll(filepath.Join(sys, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(sys, "br-lan/brif/lan1/port_no"), []byte("0x1\n"), 0o644)
	os.WriteFile(filepath.Join(sys, "br-lan/brif/lan2/port_no"), []byte("0x2\n"), 0o644)
	bin := filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	all := map[string]string{
		"ip":   "case \"$*\" in *route*) echo 'default via 10.0.0.1 dev br-lan';; *neigh*) echo '10.0.0.1 dev br-lan lladdr aa:bb:cc:dd:ee:ff REACHABLE';; esac",
		"ping": "exit 0",
		"iw":   "exit 1",
	}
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

func TestMeshProbeScriptFailsClosedAndFallsBack(t *testing.T) {
	t.Parallel()
	brctl := `echo 'port no	mac addr		is local?	ageing timer'; echo '  2	aa:bb:cc:dd:ee:ff	no		   1.00'; echo '  1	11:22:33:44:55:66	yes		   0.00'`
	iwOK := `case "$*" in dev) printf 'phy#0\n\tInterface mesh0\n';; *info*) echo 'type mesh point';; *station*) :;; esac`

	// iw errors out: peers must read "?", never 0.
	lines := runMeshProbe(t, map[string]string{"brctl": brctl})
	u := parseMeshUplink(lines)
	if u.GatewayPort != "lan2" || u.PortKind != "wired" {
		t.Errorf("brctl fallback gateway port = %q %q (%v)", u.GatewayPort, u.PortKind, lines)
	}
	if ok, _ := meshUplinkProof(u); ok {
		t.Errorf("iw failure must not prove safety: %v", lines)
	}

	// iw works and shows no peers: proof passes.
	lines = runMeshProbe(t, map[string]string{"brctl": brctl, "iw": iwOK})
	if ok, why := meshUplinkProof(parseMeshUplink(lines)); !ok {
		t.Errorf("clean probe refused: %s (%v)", why, lines)
	}

	// Neither bridge nor brctl can tell: refuse, do not guess.
	lines = runMeshProbe(t, map[string]string{"iw": iwOK})
	if ok, _ := meshUplinkProof(parseMeshUplink(lines)); ok {
		t.Errorf("unknown gateway port was accepted: %v", lines)
	}

	// `bridge fdb` still wins when present.
	lines = runMeshProbe(t, map[string]string{"iw": iwOK, "bridge": "echo 'aa:bb:cc:dd:ee:ff dev lan1 master br-lan'"})
	if u := parseMeshUplink(lines); u.GatewayPort != "lan1" {
		t.Errorf("bridge fdb port = %q", u.GatewayPort)
	}
}

func TestMeshGateBlocksUnprovenMeshOff(t *testing.T) {
	t.Parallel()
	good := func() (meshUplink, bool) {
		return parseMeshUplink([]string{"default br-lan bridge", "gwport lan1 wired", "meshpeers 0", "wdspeers 0"}), true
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
			return parseMeshUplink([]string{"default phy0-sta0 wireless", "meshpeers 0", "wdspeers 0"}), true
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
