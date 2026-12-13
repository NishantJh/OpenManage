package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestVLANPlanStoreBackedAndHoracoUntestedRecipe(t *testing.T) {
	t.Parallel()
	routerCfg, err := parseUCIExport(vlanPlanRouterConfig)
	if err != nil {
		t.Fatal(err)
	}
	apCfg, err := parseUCIExport(vlanPlanAPConfig)
	if err != nil {
		t.Fatal(err)
	}
	devices := []vlanPlanInput{
		{ID: "r1", Name: "Main Router", Address: "192.168.1.1", Role: "router"},
		{ID: "ap1", Name: "Attic AP", Address: "192.168.1.2", Role: "access_point"},
		{ID: "ap2", Name: "Garage AP", Address: "192.168.1.3", Role: "access_point"},
	}
	obsR := parseVLANObservation(vlanRouterOutput)
	obsR.Neighbours["192.168.1.2"] = "aa:bb:cc:00:00:02"
	obsR.FDB["aa:bb:cc:00:00:02"] = "lan1"
	obsAP := parseVLANObservation(vlanRouterOutput)
	obsAP.Neighbours["192.168.1.1"] = "aa:bb:cc:00:00:01"
	obsAP.FDB["aa:bb:cc:00:00:01"] = "lan1"

	configs := map[string]stateConfig{
		"r1":  {Cfg: routerCfg},
		"ap1": {Cfg: apCfg},
	}
	obsBy := map[string]vlanObservation{
		"r1":  obsR,
		"ap1": obsAP,
	}
	capsBy := map[string]deviceCapabilities{
		"ap1": {SwitchKind: "dsa"},
	}
	filled, extra := fillVLANPlanInputsFromStoreData(devices, configs, obsBy, capsBy)
	if len(extra) != 1 || extra[0] != "192.168.1.0/24" {
		t.Fatalf("extra subnets = %v, want [192.168.1.0/24]", extra)
	}
	if !filled[0].Reachable || !filled[1].Reachable || filled[2].Reachable {
		t.Fatalf("store reachability unexpected: %#v", filled)
	}
	if filled[1].SwitchHint != "dsa" {
		t.Fatalf("switch hint = %q, want dsa", filled[1].SwitchHint)
	}

	req := vlanPlanRequest{
		Preset:       "guest",
		ExtraSubnets: append(extra, "172.24.0.0/24"),
		ManualSwitches: []vlanManualSwitchInfo{{
			Name: "Horaco-Core", Address: "192.168.1.250", PortCount: 8, APNames: []string{"Attic AP"},
		}},
	}
	// Restrict to reachable store devices (r1, ap1) for a blocker-free plan.
	plan, msg := buildVLANPlan(filled[:2], req, time.Unix(1700000000, 0))
	if msg != "" {
		t.Fatal(msg)
	}
	if len(plan.SwitchRecipe) != 1 {
		t.Fatalf("switch recipe len = %d, want 1", len(plan.SwitchRecipe))
	}
	sr := plan.SwitchRecipe[0]
	if !sr.Untested || sr.Name != "Horaco-Core" || !strings.Contains(sr.Warning, "NOT been verified") {
		t.Fatalf("switch recipe must be marked untested with Horaco warning: %#v", sr)
	}
	joinedSteps := strings.Join(sr.Steps, "\n")
	if !strings.Contains(joinedSteps, "Do NOT press Save") || !strings.Contains(joinedSteps, "Path test") {
		t.Fatalf("switch recipe steps missing Save/Path test gate: %s", joinedSteps)
	}

	// Overlapping stored IPAM subnet triggers subnet_clash blocker.
	clashReq := req
	clashReq.Subnet = "172.24.0.0/24"
	clashPlan, msg := buildVLANPlan(filled[:2], clashReq, time.Unix(1700000000, 0))
	if msg != "" {
		t.Fatal(msg)
	}
	foundClash := false
	for _, f := range clashPlan.Findings {
		if f.Code == "subnet_clash" && strings.Contains(f.Text, "172.24.0.0/24") {
			foundClash = true
		}
	}
	if !foundClash {
		t.Fatalf("expected subnet_clash against ExtraSubnets, findings=%#v", clashPlan.Findings)
	}
}

func TestVLANPlanAccessPortsV6(t *testing.T) {
	t.Parallel()
	// Require explicit disconnect acknowledgement.
	inputs := vlanPlanTestInputs()
	noAckPlan, msg := buildVLANPlan(inputs, vlanPlanRequest{
		Preset:      "cameras",
		AccessPorts: []string{"lan2"},
	}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if !hasFindingCode(noAckPlan.Findings, "access_port_ack_required") {
		t.Fatalf("expected access_port_ack_required, got %#v", noAckPlan.Findings)
	}

	// Refuse trunk/uplink port (lan2 carries the AP in vlanPlanTestInputs).
	trunkPlan, msg := buildVLANPlan(inputs, vlanPlanRequest{
		Preset:                "cameras",
		AccessPorts:           []string{"lan2"},
		AcknowledgeDisconnect: true,
	}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if !hasFindingCode(trunkPlan.Findings, "access_port_uplink") {
		t.Fatalf("expected access_port_uplink refusal, got %#v", trunkPlan.Findings)
	}

	// Refuse unknown port not on bridge.
	unknownPlan, msg := buildVLANPlan(inputs, vlanPlanRequest{
		Preset:                "cameras",
		AccessPorts:           []string{"eth99"},
		AcknowledgeDisconnect: true,
	}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if !hasFindingCode(unknownPlan.Findings, "access_port_unknown") {
		t.Fatalf("expected access_port_unknown refusal, got %#v", unknownPlan.Findings)
	}

	// Router-only device with lan2 selected + lan1 still on VLAN 1 succeeds and builds reversible ops.
	routerOnly := []vlanPlanInput{inputs[0]}
	okPlan, msg := buildVLANPlan(routerOnly, vlanPlanRequest{
		Preset:                "cameras",
		AccessPorts:           []string{"lan2"},
		AcknowledgeDisconnect: true,
	}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if hasBlocker(okPlan.Findings) {
		t.Fatalf("unexpected blocker: %#v", okPlan.Findings)
	}
	rChanges := okPlan.Devices[0].Changes
	forward, inverse, opMsg := buildVLANApplyOps(rChanges)
	if opMsg != "" {
		t.Fatal(opMsg)
	}
	cfg, _ := parseUCIExport(vlanPlanRouterConfig)
	before := cloneUCI(cfg)
	applyOpsForTest(cfg, forward)
	if !strings.Contains(cfg["network.vlan40.ports"], "lan2:u*") || strings.Contains(cfg["network.vlan1.ports"], "lan2") {
		t.Fatalf("expected lan2:u* on vlan40 and removed from vlan1: vlan40=%q vlan1=%q",
			cfg["network.vlan40.ports"], cfg["network.vlan1.ports"])
	}
	applyOpsForTest(cfg, inverse)
	for k, v := range before {
		if cfg[k] != v {
			t.Fatalf("inverse mismatch for %s: got %q want %q", k, cfg[k], v)
		}
	}

	// Moving EVERY port off VLAN 1 must be refused to prevent management lockout.
	lockoutPlan, msg := buildVLANPlan(routerOnly, vlanPlanRequest{
		Preset:                "cameras",
		AccessPorts:           []string{"lan1", "lan2"},
		AcknowledgeDisconnect: true,
	}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if !hasFindingCode(lockoutPlan.Findings, "access_port_management") {
		t.Fatalf("expected access_port_management refusal, got %#v", lockoutPlan.Findings)
	}
}

func hasFindingCode(findings []vlanPlanFinding, code string) bool {
	for _, f := range findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

func TestVLANSafetyRule3APReachability(t *testing.T) {
	t.Parallel()
	aps := []vlanAPTarget{
		{ID: "ap1", Name: "Living AP"},
		{ID: "ap2", Name: "Attic AP"},
	}
	if msg := verifyAPsReachable(context.Background(), aps, func(_ context.Context, _ string) error {
		return nil
	}); msg != "" {
		t.Fatalf("all APs reachable returned %q", msg)
	}
	msg := verifyAPsReachable(context.Background(), aps, func(_ context.Context, id string) error {
		if id == "ap2" {
			return errors.New("dial timeout")
		}
		return nil
	})
	if !strings.Contains(msg, "safety rule 3") || !strings.Contains(msg, "Attic AP") {
		t.Fatalf("expected Safety Rule 3 rollback message for Attic AP, got %q", msg)
	}
}

func TestVLANSafetyRule3PollsThroughSTPDelay(t *testing.T) {
	t.Parallel()
	aps := []vlanAPTarget{{ID: "ap1", Name: "Living AP"}}
	calls := 0
	dial := func(context.Context, string) error {
		calls++
		if calls < 4 {
			return errors.New("port still in STP learning")
		}
		return nil
	}
	if msg := verifyAPsReachableWindow(context.Background(), aps, dial, time.Second, time.Millisecond, time.Second); msg != "" {
		t.Fatalf("AP back after 3 failed tries still refused: %q", msg)
	}
	if calls != 4 {
		t.Fatalf("calls = %d, want 4", calls)
	}
	calls = 0
	never := func(context.Context, string) error { calls++; return errors.New("down") }
	msg := verifyAPsReachableWindow(context.Background(), aps, never, 30*time.Millisecond, 10*time.Millisecond, time.Second)
	if !strings.Contains(msg, "safety rule 3") || calls < 2 {
		t.Fatalf("AP that never answers: msg=%q calls=%d", msg, calls)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls = 0
	if msg := verifyAPsReachableWindow(ctx, aps, never, time.Minute, time.Second, time.Second); msg == "" || calls != 1 {
		t.Fatalf("cancelled ctx must stop after one try: msg=%q calls=%d", msg, calls)
	}
}

func TestVLANSSIDGuardsAndMoveV7(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(vlanSSIDWirelessConfig)
	if err != nil {
		t.Fatal(err)
	}
	if msg := checkVLANSSIDSafety(cfg, wifiPackageInfo{Variant: variantUnknown}, "new", "", ""); msg == "" {
		t.Fatal("unknown wpad variant must fail closed")
	}
	dfsCfg := cloneUCI(cfg)
	dfsCfg["wireless.radio1.channel"] = "100"
	if msg := checkVLANSSIDSafety(dfsCfg, wifiPackageInfo{Variant: variantFull}, "new", "", ""); !strings.Contains(msg, "DFS") {
		t.Fatalf("DFS channel 100 must be refused, got %q", msg)
	}
	cfg["wireless.radio1.channel"] = "36"
	if msg := checkVLANSSIDSafety(cfg, wifiPackageInfo{Variant: variantBasic}, "new", "", ""); msg != "" {
		t.Fatalf("non-DFS basic wpad should pass new-SSID check, got %q", msg)
	}
	if enc := vlanSSIDEncryptionFor(wifiPackageInfo{Variant: variantBasic}); enc != "psk2" {
		t.Fatalf("wpad-basic encryption = %q, want psk2", enc)
	}
	if enc := vlanSSIDEncryptionFor(wifiPackageInfo{Variant: variantFull}); enc != "sae-mixed" {
		t.Fatalf("wpad-full encryption = %q, want sae-mixed", enc)
	}
	opsBasic, _, _, msg := vlanSSIDPlan(cfg, "guest", "Guest", "guest", true, vlanSSIDEncryptionFor(wifiPackageInfo{Variant: variantBasic}))
	if msg != "" {
		t.Fatal(msg)
	}
	for _, op := range opsBasic {
		if op.Option == "bss_transition" || op.Option == "auth_server" {
			t.Fatalf("unexpected forbidden option on wpad-basic plan: %#v", op)
		}
	}

	// RADIUS existing section must be refused on move.
	radiusCfg := cloneUCI(cfg)
	radiusCfg["wireless.default_radio0.auth_server"] = "192.168.1.10"
	if msg := checkVLANSSIDSafety(radiusCfg, wifiPackageInfo{Variant: variantFull}, "move", "default_radio0", ""); !strings.Contains(msg, "RADIUS") {
		t.Fatalf("RADIUS section must be refused, got %q", msg)
	}

	// V7 move changes ONLY network option and undo restores old network.
	cfg["wireless.default_radio0.key"] = "existing-pass"
	before := cloneUCI(cfg)
	ssid, moveOps, undoOps, changes, msg := vlanSSIDMovePlan(cfg, "iot", "default_radio0")
	if msg != "" {
		t.Fatal(msg)
	}
	if ssid != "Main" || len(moveOps) != 1 || len(changes) != 1 || changes[0].Path != "wireless.default_radio0.network" {
		t.Fatalf("unexpected move plan: ssid=%q ops=%#v changes=%#v", ssid, moveOps, changes)
	}
	applyOpsForTest(cfg, moveOps)
	if cfg["wireless.default_radio0.network"] != "iot" || cfg["wireless.default_radio0.ssid"] != "Main" || cfg["wireless.default_radio0.key"] != "existing-pass" {
		t.Fatalf("move altered wrong fields: %#v", cfg)
	}
	applyOpsForTest(cfg, undoOps)
	if cfg["wireless.default_radio0.network"] != before["wireless.default_radio0.network"] {
		t.Fatalf("undo did not restore old network: got %q want %q", cfg["wireless.default_radio0.network"], before["wireless.default_radio0.network"])
	}
}

func TestApplyHealthHostapdEnabledCheck(t *testing.T) {
	t.Parallel()
	before := parseApplyHealth("@@dnsmasq\n{}\n@@wireless\n{}\n@@hostapd\n== hostapd.phy0-ap0\n{\"status\":\"ENABLED\"}\n")
	afterOK := parseApplyHealth("@@dnsmasq\n{}\n@@wireless\n{}\n@@hostapd\n== hostapd.phy0-ap0\n{\"status\":\"ENABLED\"}\n== hostapd.phy0-ap1\n{\"status\":\"ENABLED\"}\n")
	if msg := before.compare(afterOK, false, true); msg != "" {
		t.Fatalf("expected enabled BSSes to pass, got %q", msg)
	}
	afterBad := parseApplyHealth("@@dnsmasq\n{}\n@@wireless\n{}\n@@hostapd\n== hostapd.phy0-ap0\n{\"status\":\"ENABLED\"}\n== hostapd.phy0-ap1\n{\"status\":\"DISABLED\"}\n")
	if msg := before.compare(afterBad, false, true); !strings.Contains(msg, "ENABLED") {
		t.Fatalf("expected disabled BSS to fail check, got %q", msg)
	}
}
