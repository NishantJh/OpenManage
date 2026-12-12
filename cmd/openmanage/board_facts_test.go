package main

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

const dsaBoard = `@@board
{"model":{"id":"tplink,archer-ax23-v1","name":"TP-Link Archer AX23 v1"},
 "network":{"lan":{"ports":["lan1","lan2","lan3","lan4"],"protocol":"static"},"wan":{"device":"wan","protocol":"dhcp"}},
 "led":{"led_running":{"name":"Status","sysfs":"green:status"}}}
@@leds
green:status|none [timer] heartbeat|255
amber:wlan|phy0tpt none|0
`

const swconfigBoard = `@@board
{"model":{"id":"tplink,tl-wr1043nd-v3"},
 "switch":{"switch0":{"enable":true,"reset":true,"ports":[{"num":0,"role":"cpu","device":"eth0"},{"num":1,"role":"lan","index":1}],"roles":[{"role":"lan","ports":"1 0t"}]}},
 "network":{"lan":{"device":"eth0.1","protocol":"static"},"wan":{"device":"eth0.2","protocol":"dhcp"}}}
@@leds
`

const noSwitchBoard = `@@board
{"model":{"id":"generic"},"network":{"lan":{"ports":["eth0"]},"wan":{"device":"eth1"}}}
@@leds
`

func TestParseBoardFactsSwitchKinds(t *testing.T) {
	for name, tc := range map[string]struct {
		in, kind, name string
	}{
		"dsa":      {dsaBoard, switchDSA, ""},
		"swconfig": {swconfigBoard, switchSwconfig, "switch0"},
		"none":     {noSwitchBoard, switchNone, ""},
	} {
		l := parseBoardFacts(tc.in)
		if !l.Known || l.SwitchKind != tc.kind || l.SwitchName != tc.name {
			t.Errorf("%s: kind %q name %q known %v, want %q %q", name, l.SwitchKind, l.SwitchName, l.Known, tc.kind, tc.name)
		}
	}
	if l := parseBoardFacts(swconfigBoard); l.CPUPort != "0" {
		t.Errorf("cpu port %q, want 0", l.CPUPort)
	}
	if l := parseBoardFacts("not json"); l.Known || len(boardRecords(l)) != 0 {
		t.Error("junk output must store nothing")
	}
}

func TestParseBoardFactsLEDs(t *testing.T) {
	l := parseBoardFacts(dsaBoard)
	if len(l.LEDs) != 2 || l.LEDs[0].Role != "running" || !l.LEDs[0].InBoard || l.LEDs[0].Trigger != "timer" {
		t.Fatalf("leds %+v", l.LEDs)
	}
	if l.LEDs[1].Role != "wifi" || l.LEDs[1].Trigger != "phy0tpt none" && l.LEDs[1].Trigger == "" {
		t.Fatalf("second led %+v", l.LEDs[1])
	}
}

func TestCapabilitiesFromRecords(t *testing.T) {
	recs := boardRecords(parseBoardFacts(dsaBoard))
	recs = append(recs,
		deviceRecord{Category: "wifi", Entity: "radio", Key: "radio0", Fields: map[string]string{"band": "2g"}},
		deviceRecord{Category: "wifi", Entity: "radio", Key: "radio1", Fields: map[string]string{"band": "5g"}},
		deviceRecord{Category: "device", Entity: entityPackage, Key: "wpad-basic-mbedtls", Fields: map[string]string{}})
	c := capabilities(recs)
	if !c.SwitchKnown || c.SwitchKind != switchDSA || c.LocateLED != "green:status" || len(c.Bands) != 2 || c.FullWpad || !c.WpadKnown {
		t.Fatalf("caps %+v", c)
	}
	recs = append(recs, deviceRecord{Category: "device", Entity: entityPackage, Key: "wpad-openssl", Fields: map[string]string{}})
	if !capabilities(recs).FullWpad {
		t.Error("wpad-openssl is a full build")
	}
	if !guestUtilsNeeded(capabilities(recs)) {
		t.Error("wpad known, no hostapd-utils: install needed")
	}
	recs = append(recs, deviceRecord{Category: "device", Entity: entityPackage, Key: "hostapd-utils", Fields: map[string]string{}})
	if guestUtilsNeeded(capabilities(recs)) {
		t.Error("hostapd-utils present: nothing to install")
	}
	if guestUtilsNeeded(capabilities(nil)) {
		t.Error("package list unknown: do not block")
	}
	if c := capabilities(nil); c.SwitchKnown || c.LocateLED != "" {
		t.Errorf("no records: %+v", c)
	}
	if c := capabilities(boardRecords(parseBoardFacts(noSwitchBoard))); !c.SwitchKnown || c.SwitchKind != switchNone {
		t.Errorf("none: %+v", c)
	}
}

// Every word must be a shell builtin or stock BusyBox cat (store review R1).
func TestBoardFactsCommandUsesOnlyStockTools(t *testing.T) {
	allowed := map[string]bool{"echo": true, "board": true, "leds": true, "cat": true, "etc": true, "json": true, "for": true, "d": true,
		"in": true, "sys": true, "class": true, "do": true, "if": true, "e": true, "trigger": true, "then": true, "brightness": true,
		"fi": true, "done": true, "true": true, "max_brightness": true, "multi_index": true, "dev": true, "null": true}
	for _, w := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(boardFactsOperation.command, -1) {
		if !allowed[w] {
			t.Errorf("board command uses %q", w)
		}
	}
}

func TestBoardFactsCommandRunsInShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	out, err := exec.Command(sh, "-c", boardFactsOperation.command).Output()
	if err != nil || !strings.HasPrefix(string(out), "@@board") {
		t.Fatalf("command must exit 0 and print @@board: %v %q", err, out)
	}
}

func TestBoardFactsRoundTripThroughStore(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	l := parseBoardFacts(dsaBoard)
	a.ingestBoardFacts(ctx, ingestSourcePoll, deviceID, l)
	c, err := a.loadCapabilities(ctx, deviceID)
	if err != nil || !c.SwitchKnown || c.SwitchKind != switchDSA || c.LocateLED != "green:status" {
		t.Fatalf("stored caps %+v err %v", c, err)
	}
	// An unknown read keeps the stored layout; a new read replaces it.
	a.ingestBoardFacts(ctx, ingestSourcePoll, deviceID, boardLayout{})
	if c, _ = a.loadCapabilities(ctx, deviceID); c.SwitchKind != switchDSA {
		t.Fatal("unknown read dropped the layout")
	}
	a.ingestBoardFacts(ctx, ingestSourcePoll, deviceID, parseBoardFacts(noSwitchBoard))
	if c, _ = a.loadCapabilities(ctx, deviceID); c.SwitchKind != switchNone || c.LocateLED != "" {
		t.Fatalf("replace failed: %+v", c)
	}
}
