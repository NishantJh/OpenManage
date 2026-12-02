package main

import (
	"strings"
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

// India DFS (docs/dfs-india.md IN1): the radar region from `iw reg get` decides whether a DFS
// channel can start. UNSET and unreadable fail closed; the gate keeps today's behaviour.

const indiaReg = `@@reg
global
country IN: DFS-UNSET
phy#1
country IN: DFS-UNSET
`

func TestParseACScanRegDomain(t *testing.T) {
	cases := []struct {
		name    string
		output  string
		phy     string
		country string
		dfs     string
	}{
		{"india unset", indiaReg, "phy1", "IN", "UNSET"},
		{"germany etsi", strings.ReplaceAll(indiaReg, "IN: DFS-UNSET", "DE: DFS-ETSI"), "phy1", "DE", "ETSI"},
		{"us fcc", strings.ReplaceAll(indiaReg, "IN: DFS-UNSET", "US: DFS-FCC"), "phy1", "US", "FCC"},
		{"japan", strings.ReplaceAll(indiaReg, "IN: DFS-UNSET", "JP: DFS-JP"), "phy1", "JP", "JP"},
		{"unknown word", strings.ReplaceAll(indiaReg, "IN: DFS-UNSET", "IN: DFS-WEIRD"), "phy1", "IN", "unknown"},
		{"global fallback", "@@reg\nglobal\ncountry IN: DFS-UNSET\n", "phy1", "IN", "UNSET"},
		{"unreadable", "", "phy1", "", "unknown"},
	}
	for _, c := range cases {
		reg := parseACScan(c.output).regFor(c.phy)
		if reg.Country != c.country || reg.DFS != c.dfs {
			t.Errorf("%s: got %+v, want country %q dfs %q", c.name, reg, c.country, c.dfs)
		}
	}
	// A phy block wins over the global block.
	both := "@@reg\nglobal\ncountry DE: DFS-ETSI\nphy#1\ncountry IN: DFS-UNSET\n"
	if reg := parseACScan(both).regFor("phy1"); reg.Country != "IN" || reg.DFS != "UNSET" {
		t.Fatalf("per-phy block ignored: %+v", reg)
	}
	// Renamed phys: block "phy#1" is the wiphy with index 1, whose name is phy0.
	renamed := "@@phyidx phy0\n1\n@@phyidx phy1\n0\n@@reg\nglobal\ncountry DE: DFS-ETSI\nphy#1\ncountry IN: DFS-UNSET\n"
	rd := parseACScan(renamed)
	if r := rd.regFor("phy0"); r.Country != "IN" || r.DFS != "UNSET" {
		t.Fatalf("index not mapped to phy name: %+v", r)
	}
	if r := rd.regFor("phy1"); r.Country != "DE" {
		t.Fatalf("wrong phy got the block: %+v", r)
	}
	// Self-managed phys print "phy#N (self-managed)"; their block must still win.
	self := "@@reg\nglobal\ncountry DE: DFS-ETSI\nphy#1 (self-managed)\ncountry IN: DFS-UNSET\n"
	if reg := parseACScan(self).regFor("phy1"); reg.Country != "IN" || reg.DFS != "UNSET" {
		t.Fatalf("self-managed phy block ignored: %+v", reg)
	}
}

func TestDFSRegionBlocksGate(t *testing.T) {
	for _, region := range []string{"", "UNSET", "unknown"} {
		if !dfsRegionBlocks(region, true) {
			t.Errorf("%q must block while unlocked", region)
		}
		if dfsRegionBlocks(region, false) {
			t.Errorf("%q must not block while locked", region)
		}
	}
	for _, region := range []string{"ETSI", "FCC", "JP"} {
		if dfsRegionBlocks(region, true) {
			t.Errorf("%q must not block", region)
		}
	}
}

func TestDFSChannelGuardRegion(t *testing.T) {
	cfg := healthRadioCfg()
	cfg["wireless.radio1.htmode"] = "VHT20"
	item := []configBatchItem{{Setting: "wireless.radio1.channel", NewValue: "100"}}
	india := strings.ReplaceAll(dfsChannelInfo, "DE: DFS-ETSI", "IN: DFS-UNSET")
	on := dfsGuard{Unlocked: true, AllowDFS: true, ChannelList: india}
	msg := dfsChannelGuard(cfg, item, on)
	if !strings.Contains(msg, "country (IN)") || !strings.Contains(msg, "no radar rules") {
		t.Fatalf("India UNSET not refused with the plain reason: %q", msg)
	}
	// A country with a radar region keeps working.
	etsi := dfsGuard{Unlocked: true, AllowDFS: true, ChannelList: dfsChannelInfo}
	if msg := dfsChannelGuard(cfg, item, etsi); msg != "" {
		t.Fatalf("ETSI channel refused: %q", msg)
	}
	// An unreadable region fails closed with its own reason.
	unknown := dfsGuard{Unlocked: true, AllowDFS: true, ChannelList: strings.ReplaceAll(dfsChannelInfo, "@@reg\nglobal\ncountry DE: DFS-ETSI\nphy#1\ncountry DE: DFS-ETSI\n", "")}
	if msg := dfsChannelGuard(cfg, item, unknown); !strings.Contains(msg, "could not read") {
		t.Fatalf("unknown region accepted: %q", msg)
	}
	// While locked the message is exactly today's, even with an India device.
	locked := dfsGuard{ChannelList: india}
	want := "channel 100 needs radar checking (DFS), which keeps the radio off for about a minute; pick a channel from 36 to 48 or 149 to 165"
	if got := dfsChannelGuard(cfg, item, locked); got != want {
		t.Fatalf("locked message changed:\n got %q\nwant %q", got, want)
	}
}

func TestWithoutDFSChannels(t *testing.T) {
	allowed := map[int]autochannel.Channel{
		36:  {},
		52:  {DFS: true},
		100: {DFS: true},
		149: {},
	}
	out := withoutDFSChannels("5g", allowed)
	if !out[52].Unavailable || !out[100].Unavailable {
		t.Fatal("DFS channel not marked unavailable")
	}
	if out[36].Unavailable || out[149].Unavailable {
		t.Fatal("non-DFS channel marked unavailable")
	}
	if allowed[52].Unavailable {
		t.Fatal("the original map was changed")
	}
	// 2.4 GHz channel 52 is not DFS.
	if out := withoutDFSChannels("2g", map[int]autochannel.Channel{52: {}}); out[52].Unavailable {
		t.Fatal("2.4 GHz channel treated as DFS")
	}
}

func TestDFSRegionNote(t *testing.T) {
	if got := dfsRegionNote(acRegDomain{Country: "IN", DFS: "UNSET"}); !strings.Contains(got, "country (IN)") {
		t.Fatalf("India note: %q", got)
	}
	if got := dfsRegionNote(acRegDomain{DFS: "unknown"}); !strings.Contains(got, "could not read") {
		t.Fatalf("unknown note: %q", got)
	}
	if got := dfsRegionNote(acRegDomain{Country: "DE", DFS: "ETSI"}); got != "" {
		t.Fatalf("ETSI radio got a note: %q", got)
	}
	if got := dfsRegionNote(acRegDomain{}); got != "" {
		t.Fatalf("empty region got a note: %q", got)
	}
}
