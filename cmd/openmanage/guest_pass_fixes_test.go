package main

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGuestPassTargetWaitsForRadio(t *testing.T) {
	// Serial: the test swaps a package-level variable.
	old1, old2 := guestIfaceAttempts, guestIfaceWait
	guestIfaceAttempts, guestIfaceWait = 5, time.Millisecond
	t.Cleanup(func() { guestIfaceAttempts, guestIfaceWait = old1, old2 })

	var calls atomic.Int32
	open := startFakeSSH(t, func(cmd string, _ []byte) (string, uint32) {
		if cmd != opGuestIfaceMap.command {
			return "", 127
		}
		if calls.Add(1) < 3 { // Wi-Fi still restarting: radio listed without interfaces
			return `{"radio0":{"interfaces":[]}}`, 0
		}
		return `{"radio0":{"interfaces":[{"section":"guest2g","ifname":"phy0-guest"}]}}`, 0
	})
	session, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	n := guestPassNetwork{Section: "guest2g", Network: "guest"}
	_, iface, msg := guestPassTarget(uciConfig{}, n, session)
	if msg != "" || iface != "phy0-guest" || calls.Load() != 3 {
		t.Fatalf("iface=%q msg=%q calls=%d", iface, msg, calls.Load())
	}
}

func TestGuestPassTargetGivesUpWithPlainMessage(t *testing.T) {
	// Serial: the test swaps a package-level variable.
	old1, old2 := guestIfaceAttempts, guestIfaceWait
	guestIfaceAttempts, guestIfaceWait = 3, time.Millisecond
	t.Cleanup(func() { guestIfaceAttempts, guestIfaceWait = old1, old2 })
	var calls atomic.Int32
	open := startFakeSSH(t, func(string, []byte) (string, uint32) {
		calls.Add(1)
		return `{"radio0":{"interfaces":[]}}`, 0
	})
	session, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	_, _, msg := guestPassTarget(uciConfig{}, guestPassNetwork{Section: "guest2g", Network: "guest"}, session)
	if !strings.Contains(msg, "still be restarting") || calls.Load() != 3 {
		t.Fatalf("msg=%q calls=%d", msg, calls.Load())
	}
}

func TestGuestHostapdCLICheck(t *testing.T) {
	t.Parallel()
	for _, installed := range []bool{true, false} {
		open := startFakeSSH(t, func(cmd string, _ []byte) (string, uint32) {
			if cmd == opGuestHostapdCli.command && !installed {
				return "", 1
			}
			return "", 0
		})
		session, err := open()
		if err != nil {
			t.Fatal(err)
		}
		if got := guestHostapdCLIPresent(session); got != installed {
			t.Fatalf("installed=%v got %v", installed, got)
		}
		session.Close()
	}
	if !strings.Contains(guestInstallHostapdUtils, "Install hostapd-utils") {
		t.Fatal("message must tell the admin to install hostapd-utils")
	}
}

func TestGuestWizardRefusesExistingNetworkAndOffersName(t *testing.T) {
	t.Parallel()
	in := vlanPlanTestInputs()
	cfg := in[0].Cfg
	cfg["network.guest"] = "interface"
	cfg["network.guest.proto"] = "static"
	in[0].Net = parseNetworkConfig(cfg)

	p, msg := buildGuestWizardPlan(in, guestWizardRequest{}, time.Now())
	if msg != "" || p.Ready || len(p.Steps) != 0 || p.Conflict == "" || p.SuggestedName != "guest2" ||
		!strings.Contains(p.Refusal, "guest2") {
		t.Fatalf("%q %#v", msg, p)
	}
	// The suggested name is accepted; a taken suggestion moves on.
	cfg["network.guest2"] = "interface"
	if _, s := guestNameConflict(in, "guest"); s != "guest3" {
		t.Fatalf("suggest %q", s)
	}
	delete(cfg, "network.guest2")
	p, msg = buildGuestWizardPlan(in, guestWizardRequest{Name: "guest2"}, time.Now())
	if msg != "" || p.Conflict != "" || !p.Ready || p.Name != "guest2" {
		t.Fatalf("%q %#v", msg, p)
	}
	// Any other existing section (here a dhcp section or a non-interface) conflicts too.
	for _, key := range []string{"dhcp.iot", "network.iot"} {
		cfg2 := in[0].Cfg
		cfg2[key] = "dhcp"
		if c, _ := guestNameConflict(in, "iot"); c == "" {
			t.Fatalf("%s must conflict", key)
		}
		delete(cfg2, key)
	}
}

func TestGuestPassBandAndDefaultEnabled(t *testing.T) {
	t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", "")
	if !guestPassKeysEnabled() {
		t.Fatal("guest pass keys should be enabled by default")
	}
	for _, off := range []string{"0", "false", "no", "off"} {
		t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", off)
		if guestPassKeysEnabled() {
			t.Fatalf("OPENMANAGE_GUEST_PASS_KEYS=%q should disable guest pass keys", off)
		}
	}

	cfg := uciConfig{
		"network.lan":                         "interface",
		"wireless.radio0":                     "wifi-device",
		"wireless.radio0.band":                "2g",
		"wireless.radio1":                     "wifi-device",
		"wireless.radio1.band":                "5g",
		"wireless.om_guest_radio0":            "wifi-iface",
		"wireless.om_guest_radio0.device":     "radio0",
		"wireless.om_guest_radio0.mode":       "ap",
		"wireless.om_guest_radio0.ssid":       "Guest-Wifi",
		"wireless.om_guest_radio0.network":    "lan",
		"wireless.om_guest_radio0.encryption": "psk2",
		"wireless.om_guest_radio0.key":        "secretpass",
		"wireless.om_guest_radio1":            "wifi-iface",
		"wireless.om_guest_radio1.device":     "radio1",
		"wireless.om_guest_radio1.mode":       "ap",
		"wireless.om_guest_radio1.ssid":       "Guest-Wifi",
		"wireless.om_guest_radio1.network":    "lan",
		"wireless.om_guest_radio1.encryption": "psk2",
		"wireless.om_guest_radio1.key":        "secretpass",
	}
	labelled := map[string]bool{
		"dev-1|om_guest_radio0": true,
		"dev-1|om_guest_radio1": true,
	}
	nets := guestPassNetworks(cfg, "dev-1", labelled)
	if len(nets) != 2 {
		t.Fatalf("expected 2 networks, got %d", len(nets))
	}
	if nets[0].Band != "2.4 GHz" || nets[1].Band != "5 GHz" {
		t.Fatalf("unexpected bands: %q, %q", nets[0].Band, nets[1].Band)
	}

	f, ok := wirelessField("om_guest_radio0", "wpa_psk_file")
	if !ok {
		t.Fatal("wpa_psk_file field must be registered")
	}
	if !batchEditableField(f) {
		t.Fatal("wpa_psk_file must be batch-editable (PlainOption=true)")
	}
	if msg := f.Validate("/etc/hostapd/om-lan.psk"); msg != "" {
		t.Fatalf("valid wpa_psk_file rejected: %s", msg)
	}
	if msg := f.Validate("/root/evil.psk"); msg == "" {
		t.Fatal("unsafe wpa_psk_file must be rejected")
	}
}
