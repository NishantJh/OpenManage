package main

import (
	"net/url"
	"strings"
	"testing"
)

const dfsReadIN = `@@sha
aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
@@orig
@@p7s
@@signed
0
@@pending
@@ifaces
2
@@reg
global
country IN: DFS-UNSET
	(2402 - 2482 @ 40), (20)

phy#1
country IN: DFS-UNSET
`

func TestParseDFSRulesView(t *testing.T) {
	v := parseDFSRulesView(dfsReadIN)
	if v.Country != "IN" || v.Region != "UNSET" || v.Interfaces != 2 || v.HasOrig || v.HasP7S || v.SignedReq || v.Pending {
		t.Fatalf("view = %+v", v)
	}
	if len(v.PhysUnset) != 1 || v.PhysUnset[0] != "phy1" {
		t.Fatalf("phys unset = %v", v.PhysUnset)
	}
	s := strings.NewReplacer("country IN: DFS-UNSET", "country IN: DFS-ETSI").Replace(dfsReadIN)
	if v := parseDFSRulesView(s); v.Region != "ETSI" || len(v.PhysUnset) != 0 {
		t.Fatalf("etsi view = %+v", v)
	}
	if v := parseDFSRulesView(""); v.Region != "unknown" {
		t.Fatalf("unreadable must fail closed: %+v", v)
	}
	if v := parseDFSRulesView(strings.Replace(dfsReadIN, "@@p7s\n", "@@p7s\nyes\n", 1)); !v.HasP7S {
		t.Fatal("p7s not seen")
	}
}

func TestDFSRulesStatusBranches(t *testing.T) {
	in := parseDFSRulesView(dfsReadIN)
	if st := dfsRulesFor(in, "UNSET", ""); st.State != dfsRulesAvailable || st.Fix != "ETSI" || st.Note == nil || st.IssueURL != "" {
		t.Fatalf("IN: %+v", st)
	}
	if st := dfsRulesFor(in, "UNSET", "uplink"); st.State != dfsRulesBlocked || st.Reason != "uplink" {
		t.Fatalf("blocked: %+v", st)
	}
	applied := in
	applied.Region, applied.HasOrig = "ETSI", true
	if st := dfsRulesFor(applied, "ETSI", ""); st.State != dfsRulesApplied {
		t.Fatalf("applied: %+v", st)
	}
	reset := in
	reset.HasOrig = true
	if st := dfsRulesFor(reset, "UNSET", ""); st.State != dfsRulesReset {
		t.Fatalf("reset: %+v", st)
	}
	de := parseDFSRulesView(strings.ReplaceAll(strings.ReplaceAll(dfsReadIN, "IN: DFS-UNSET", "DE: DFS-ETSI"), "\nphy#1\ncountry DE: DFS-ETSI", ""))
	if st := dfsRulesFor(de, "ETSI", ""); st.State != dfsRulesReady {
		t.Fatalf("DE: %+v", st)
	}
	xx := parseDFSRulesView(strings.ReplaceAll(dfsReadIN, "IN: DFS-UNSET", "XX: DFS-UNSET"))
	st := dfsRulesFor(xx, "UNSET", "")
	if st.State != dfsRulesNoInfo || st.IssueURL == "" || st.Fix != "" {
		t.Fatalf("XX must be no_info with an issue link and no fix: %+v", st)
	}
	if st := dfsRulesFor(parseDFSRulesView("country 00: DFS-UNSET"), "", ""); st.State != dfsRulesUnknown && st.State != dfsRulesNoCountry {
		t.Fatalf("world domain: %+v", st)
	}
	if st := dfsRulesFor(dfsRulesView{Country: "00", Region: "UNSET"}, "", ""); st.State != dfsRulesNoCountry {
		t.Fatalf("world: %+v", st)
	}
	if st := dfsRulesFor(dfsRulesView{Region: "unknown"}, "", ""); st.State != dfsRulesUnknown && st.State != dfsRulesNoCountry {
		t.Fatalf("unreadable: %+v", st)
	}
}

func TestDFSBlockReasons(t *testing.T) {
	ok := parseDFSRulesView(dfsReadIN)
	if r := dfsRulesBlockReason(ok, ""); r != "" {
		t.Fatalf("plain AP blocked: %q", r)
	}
	for name, v := range map[string]dfsRulesView{"p7s": {HasP7S: true}, "signed": {SignedReq: true}, "pending": {Pending: true}} {
		if dfsRulesBlockReason(v, "") == "" {
			t.Errorf("%s must block", name)
		}
	}
	if dfsRulesBlockReason(ok, "mesh") == "" {
		t.Error("uplink must block")
	}
}

func TestDFSWifiUplinkMessage(t *testing.T) {
	ap := uciConfig{"wireless.a": "wifi-iface", "wireless.a.mode": "ap"}
	if dfsWifiUplinkMessage(ap) != "" {
		t.Fatal("ap blocked")
	}
	sta := uciConfig{"wireless.a": "wifi-iface", "wireless.a.mode": "sta"}
	if dfsWifiUplinkMessage(sta) == "" {
		t.Fatal("uplink must block")
	}
	off := uciConfig{"wireless.a": "wifi-iface", "wireless.a.mode": "mesh", "wireless.a.disabled": "1"}
	if dfsWifiUplinkMessage(off) != "" {
		t.Fatal("disabled mesh blocked")
	}
}

func TestDFSIssueURLCarriesOnlyCountryAndRegion(t *testing.T) {
	u := dfsIssueURL("BR", "UNSET")
	pu, err := url.Parse(u)
	if err != nil || pu.Host != "github.com" || pu.Path != "/NishantJh/OpenManage/issues/new" {
		t.Fatalf("url = %q (%v)", u, err)
	}
	q := pu.Query()
	if !strings.Contains(q.Get("title"), "BR") || !strings.Contains(q.Get("body"), "DFS-UNSET") || q.Get("labels") != "dfs-region" {
		t.Fatalf("query = %v", q)
	}
	if dfsIssueURL("00", "UNSET") != "" || dfsIssueURL("", "UNSET") != "" {
		t.Fatal("no issue link without a country")
	}
}

func TestDFSRadioFix(t *testing.T) {
	cases := []struct{ country, region, fix string }{
		{"IN", "UNSET", "available"}, {"BR", "UNSET", "none"}, {"DE", "ETSI", ""}, {"00", "UNSET", ""}, {"IN", "unknown", ""},
	}
	for _, c := range cases {
		fix, issue := dfsRadioFix(c.country, c.region)
		if fix != c.fix || (fix == "none") != (issue != "") {
			t.Errorf("%s/%s: fix %q issue %q", c.country, c.region, fix, issue)
		}
	}
}

func TestDFSOperationsAreFixedPaths(t *testing.T) {
	for _, op := range []operation{dfsRulesInstallOperation, dfsRulesRestoreOperation, dfsRulesConfirmOperation} {
		if op.Class != operationWrite || op.command == "" || strings.Contains(op.command, "$1") {
			t.Errorf("%s: bad operation", op.Name)
		}
	}
	if !strings.Contains(dfsRulesInstallOperation.command, "regulatory.db.om-orig") || !strings.Contains(dfsRulesInstallOperation.command, "om-regdb-pending") {
		t.Error("install must keep the original and arm the revert marker")
	}
	// the marker and the revert hook must exist before the database file is replaced
	c := dfsRulesInstallOperation.command
	if strings.Index(c, "echo pending") > strings.Index(c, "mv "+regdbNewFile) {
		t.Error("revert marker must be armed before the swap")
	}
}
