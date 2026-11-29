package main

import (
	"strings"
	"testing"
)

func sharedCfg(tz, zone string, ntpOn bool, servers string) uciConfig {
	cfg := uciConfig{"system.@system[0]": "system", "system.ntp": "timeserver"}
	if tz != "" {
		cfg["system.@system[0].timezone"] = tz
	}
	if zone != "" {
		cfg["system.@system[0].zonename"] = zone
	}
	if ntpOn {
		cfg["system.ntp.enabled"] = "1"
	} else {
		cfg["system.ntp.enabled"] = "0"
	}
	if servers != "" {
		cfg["system.ntp.server"] = servers
	}
	return cfg
}

func TestResolveSharedNarrowestScopeWins(t *testing.T) {
	t.Parallel()
	p := []sharedSetting{
		{Key: "system.timezone", ScopeKind: scopeAll, Value: "UTC"},
		{Key: "system.timezone", ScopeKind: scopeRole, ScopeRef: "router", Value: "IST-5:30"},
		{Key: "system.timezone", ScopeKind: scopeDevice, ScopeRef: "dev-1", Value: "EST5EDT"},
	}
	cases := []struct{ role, id, want string }{
		{"access_point", "dev-2", "UTC"},
		{"router", "dev-2", "IST-5:30"},
		{"router", "dev-1", "EST5EDT"},
	}
	for _, c := range cases {
		if got, ok := resolveShared(p, "system.timezone", c.role, c.id); !ok || got != c.want {
			t.Errorf("%s/%s = %q %v, want %q", c.role, c.id, got, ok, c.want)
		}
	}
	if _, ok := resolveShared(p, "system.zonename", "router", "dev-1"); ok {
		t.Error("unset key must not resolve")
	}
}

func TestResolveSharedDetailExplainsScope(t *testing.T) {
	t.Parallel()
	p := []sharedSetting{
		{Key: "system.timezone", ScopeKind: scopeAll, Value: "UTC"},
		{Key: "system.timezone", ScopeKind: scopeRole, ScopeRef: "router", Value: "IST-5:30"},
	}
	value, kind, ref, ok := resolveSharedDetail(p, "system.timezone", "router", "d1")
	if !ok || value != "IST-5:30" || kind != scopeRole || ref != "router" {
		t.Fatalf("got %q %q %q %v", value, kind, ref, ok)
	}
	value, kind, ref, ok = resolveSharedDetail(p, "system.timezone", "access_point", "d2")
	if !ok || value != "UTC" || kind != scopeAll || ref != "" {
		t.Fatalf("got %q %q %q %v", value, kind, ref, ok)
	}
}

func TestSharedScopeLabelIncludesWifiKeys(t *testing.T) {
	t.Parallel()
	key := wifiSharedKeyFor("Home", "5g", "ieee80211w")
	if got := sharedScopeLabel(key); got != "Home (5g) ieee80211w" {
		t.Fatalf("label = %q", got)
	}
	if got := sharedScopeLabel("system.timezone"); got == "" {
		t.Fatal("fixed key has no label")
	}
}

func TestValidateSharedSetting(t *testing.T) {
	t.Parallel()
	ok := sharedSetting{Key: "system.timezone", ScopeKind: scopeAll, Value: "UTC"}
	if msg := validateSharedSetting(ok); msg != "" {
		t.Fatal(msg)
	}
	bad := []sharedSetting{
		{Key: "system.hostname", ScopeKind: scopeAll, Value: "x"},
		{Key: "dropbear.port", ScopeKind: scopeAll, Value: "22"},
		{Key: "system.ntp.enabled", ScopeKind: scopeAll, Value: "yes"},
		{Key: "system.timezone", ScopeKind: scopeAll, ScopeRef: "x", Value: "UTC"},
		{Key: "system.timezone", ScopeKind: scopeRole, ScopeRef: "switch", Value: "UTC"},
		{Key: "system.timezone", ScopeKind: scopeDevice, ScopeRef: "not-a-uuid", Value: "UTC"},
		{Key: "system.timezone", ScopeKind: "group", Value: "UTC"},
		{Key: "system.ntp.server", ScopeKind: scopeAll, Value: "a\n\nb"},
	}
	for _, s := range bad {
		if validateSharedSetting(s) == "" {
			t.Errorf("accepted %+v", s)
		}
	}
	for _, key := range []string{"dhcp.dnsmasq.domain", "dhcp.dnsmasq.server", "dhcp.lan.leasetime"} {
		if !sharedKeyAllowed(key) {
			t.Errorf("%s must be shareable", key)
		}
	}
}

func TestPlanSharedDevice(t *testing.T) {
	t.Parallel()
	profile := []sharedSetting{
		{Key: "system.timezone", ScopeKind: scopeAll, Value: "IST-5:30"},
		{Key: "system.zonename", ScopeKind: scopeAll, Value: "Asia/Kolkata"},
		{Key: "system.ntp.server", ScopeKind: scopeAll, Value: "0.pool.ntp.org\n1.pool.ntp.org"},
	}
	d := sharedDevice{ID: "a", Name: "ap1", Role: "access_point"}
	// Zone name absent, timezone differs, servers already match.
	e := planSharedDevice(d, sharedCfg("UTC", "", true, "0.pool.ntp.org\n1.pool.ntp.org"), profile)
	if e.Status != entryReady || len(e.Items) != 2 {
		t.Fatalf("entry = %+v", e)
	}
	if e.Items[0].Setting != "system.timezone" || *e.Items[0].Before != "UTC" || *e.Items[0].After != "IST-5:30" {
		t.Errorf("tz item = %+v", e.Items[0])
	}
	if e.Items[1].Setting != "system.zonename" || e.Items[1].Before != nil {
		t.Errorf("absent option must have nil Before: %+v", e.Items[1])
	}
	// Everything matches.
	same := planSharedDevice(d, sharedCfg("IST-5:30", "Asia/Kolkata", true, "0.pool.ntp.org\n1.pool.ntp.org"), profile)
	if same.Status != entryUnchanged || len(same.Items) != 0 {
		t.Errorf("matching device = %+v", same)
	}
	// No ntp section: skipped with a reason.
	cfg := sharedCfg("IST-5:30", "Asia/Kolkata", true, "")
	delete(cfg, "system.ntp")
	delete(cfg, "system.ntp.enabled")
	sk := planSharedDevice(d, cfg, profile[2:])
	if sk.Status != entrySkipped || !strings.Contains(sk.Reason, "NTP servers") {
		t.Errorf("skipped = %+v", sk)
	}
}

func TestWifiSharedKeyAnd80211wPlan(t *testing.T) {
	t.Parallel()
	key := wifiSharedKeyFor("Home Wi-Fi", "5g", "ieee80211w")
	wk, ok := parseWifiSharedKey(key)
	if !ok || wk.SSID != "Home Wi-Fi" || wk.Band != "5g" || wk.Option != "ieee80211w" {
		t.Fatalf("parsed %+v ok=%v", wk, ok)
	}
	if _, ok := parseWifiSharedKey("wifi:bad:9g:ieee80211w"); ok {
		t.Fatal("invalid band must be rejected")
	}
	if !sharedKeyAllowed(key) {
		t.Fatal("wifi key must be shareable")
	}
	cfg := uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g",
		"wireless.default_radio0": "wifi-iface", "wireless.default_radio0.mode": "ap",
		"wireless.default_radio0.device": "radio0", "wireless.default_radio0.ssid": "Home Wi-Fi",
		"wireless.default_radio0.ieee80211w": "0",
	}
	profile := []sharedSetting{{Key: key, ScopeKind: scopeAll, Value: "1"}}
	e := planSharedDevice(sharedDevice{ID: "a", Name: "ap1", Role: "access_point"}, cfg, profile)
	if e.Status != entryReady || len(e.Items) != 1 {
		t.Fatalf("entry = %+v", e)
	}
	if e.Items[0].Setting != "wireless.default_radio0.ieee80211w" || e.Items[0].Before == nil || *e.Items[0].Before != "0" || e.Items[0].After == nil || *e.Items[0].After != "1" {
		t.Fatalf("item = %+v", e.Items[0])
	}
}

func TestWifiSharedCountryAndWidthPlan(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g",
		"wireless.default_radio0": "wifi-iface", "wireless.default_radio0.mode": "ap",
		"wireless.default_radio0.device": "radio0", "wireless.default_radio0.ssid": "Home Wi-Fi",
	}
	profile := []sharedSetting{
		{Key: wifiSharedKeyFor("Home Wi-Fi", "5g", "country"), ScopeKind: scopeAll, Value: "US"},
		{Key: wifiSharedKeyFor("Home Wi-Fi", "5g", "htmode"), ScopeKind: scopeAll, Value: "VHT80"},
	}
	if msg := validateSharedSetting(profile[0]); msg != "" {
		t.Fatal(msg)
	}
	if msg := validateSharedSetting(sharedSetting{Key: wifiSharedKeyFor("Home Wi-Fi", "5g", "country"), ScopeKind: scopeAll, Value: "usa"}); msg == "" {
		t.Fatal("bad country accepted")
	}
	e := planSharedDevice(sharedDevice{ID: "a", Name: "ap1", Role: "access_point"}, cfg, profile)
	if e.Status != entryReady || len(e.Items) != 2 {
		t.Fatalf("entry = %+v", e)
	}
	got := map[string]string{}
	for _, it := range e.Items {
		got[it.Setting] = *it.After
	}
	if got["wireless.radio0.country"] != "US" || got["wireless.radio0.htmode"] != "VHT80" {
		t.Fatalf("items = %+v", e.Items)
	}
}

func TestSharedRoamingKeepsDomainAndWarns(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g",
		"wireless.default_radio0": "wifi-iface", "wireless.default_radio0.mode": "ap",
		"wireless.default_radio0.device": "radio0", "wireless.default_radio0.ssid": "Home Wi-Fi",
		"wireless.default_radio0.encryption": "psk2", "wireless.default_radio0.mobility_domain": "abcd",
	}
	profile := []sharedSetting{{Key: wifiSharedKeyFor("Home Wi-Fi", "5g", "roaming"), ScopeKind: scopeAll, Value: "1"}}
	e := planSharedDevice(sharedDevice{ID: "a", Name: "ap1", Role: "access_point", Variant: variantFull}, cfg, profile)
	if e.Status != entryReady {
		t.Fatalf("entry = %+v", e)
	}
	kept, warned := true, false
	for _, it := range e.Items {
		if it.Setting == "wireless.default_radio0.mobility_domain" && (it.After == nil || *it.After != "abcd") {
			kept = false
		}
	}
	for _, w := range e.Warnings {
		if w == iotWarning {
			warned = true
		}
	}
	if !kept || !warned {
		t.Fatalf("domain kept=%v warning=%v items=%+v warnings=%v", kept, warned, e.Items, e.Warnings)
	}
}

func TestSharedRoamingCanBeDisabledOnMini(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g",
		"wireless.default_radio0": "wifi-iface", "wireless.default_radio0.mode": "ap",
		"wireless.default_radio0.device": "radio0", "wireless.default_radio0.ssid": "Home Wi-Fi",
		"wireless.default_radio0.encryption": "psk2", "wireless.default_radio0.ieee80211r": "1",
		"wireless.default_radio0.mobility_domain": "abcd",
	}
	profile := []sharedSetting{{Key: wifiSharedKeyFor("Home Wi-Fi", "5g", "roaming"), ScopeKind: scopeAll, Value: "0"}}
	e := planSharedDevice(sharedDevice{ID: "a", Name: "ap1", Role: "access_point", Variant: variantMini}, cfg, profile)
	if e.Status != entryReady {
		t.Fatalf("disabling roaming must not need the full package: %+v", e)
	}
}

func TestSharedRadioWideSettingIsDeduplicated(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g",
		"wireless.a": "wifi-iface", "wireless.a.mode": "ap", "wireless.a.device": "radio0", "wireless.a.ssid": "One",
		"wireless.b": "wifi-iface", "wireless.b.mode": "ap", "wireless.b.device": "radio0", "wireless.b.ssid": "Two",
	}
	profile := []sharedSetting{
		{Key: wifiSharedKeyFor("One", "5g", "country"), ScopeKind: scopeAll, Value: "US"},
		{Key: wifiSharedKeyFor("Two", "5g", "country"), ScopeKind: scopeAll, Value: "CA"},
	}
	e := planSharedDevice(sharedDevice{ID: "a", Name: "ap1", Role: "access_point"}, cfg, profile)
	n, conflict := 0, false
	for _, it := range e.Items {
		if it.Setting == "wireless.radio0.country" {
			n++
		}
	}
	for _, w := range e.Warnings {
		if strings.Contains(w, "both") {
			conflict = true
		}
	}
	if n != 1 || !conflict {
		t.Fatalf("country added %d times, conflict=%v: %+v %v", n, conflict, e.Items, e.Warnings)
	}
}

func TestSharedMobilityDomainsPicksOneForThePreview(t *testing.T) {
	t.Parallel()
	byID := map[string]roamingLive{
		"a": {ID: "a", Cfg: uciConfig{"wireless.a": "wifi-iface", "wireless.a.ssid": "Home", "wireless.a.mobility_domain": "aaaa"}},
		"b": {ID: "b", Cfg: uciConfig{"wireless.b": "wifi-iface", "wireless.b.ssid": "Home", "wireless.b.mobility_domain": "aaaa"}},
		"c": {ID: "c", Cfg: uciConfig{"wireless.c": "wifi-iface", "wireless.c.ssid": "Home", "wireless.c.mobility_domain": "bbbb"}},
	}
	if got := sharedMobilityDomains(byID)["Home"]; got != "aaaa" {
		t.Fatalf("domain = %q, want the most common existing domain", got)
	}
}

func TestWifiSharedRoamingPlan(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g",
		"wireless.default_radio0": "wifi-iface", "wireless.default_radio0.mode": "ap",
		"wireless.default_radio0.device": "radio0", "wireless.default_radio0.ssid": "Home Wi-Fi",
		"wireless.default_radio0.encryption": "psk2",
	}
	profile := []sharedSetting{{Key: wifiSharedKeyFor("Home Wi-Fi", "5g", "roaming"), ScopeKind: scopeAll, Value: "1"}}
	e := planSharedDevice(sharedDevice{ID: "a", Name: "ap1", Role: "access_point", Variant: variantFull}, cfg, profile)
	if e.Status != entryReady || len(e.Items) < 4 {
		t.Fatalf("entry = %+v", e)
	}
	got := map[string]bool{}
	for _, it := range e.Items {
		got[it.Setting] = true
	}
	for _, want := range []string{"wireless.default_radio0.ieee80211r", "wireless.default_radio0.ieee80211k", "wireless.default_radio0.mobility_domain", "wireless.default_radio0.bss_transition"} {
		if !got[want] {
			t.Fatalf("missing %s in %+v", want, e.Items)
		}
	}
}

func TestSharedDNSKeysMapAnonymousSection(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"dhcp.@dnsmasq[0]":        "dnsmasq",
		"dhcp.@dnsmasq[0].domain": "old.lan",
		"dhcp.lan":                "dhcp",
		"dhcp.lan.leasetime":      "12h",
	}
	profile := []sharedSetting{
		{Key: "dhcp.dnsmasq.domain", ScopeKind: scopeAll, Value: "home.lan"},
		{Key: "dhcp.lan.leasetime", ScopeKind: scopeAll, Value: "24h"},
	}
	for _, s := range profile {
		if msg := validateSharedSetting(s); msg != "" {
			t.Fatalf("%s: %s", s.Key, msg)
		}
	}
	e := planSharedDevice(sharedDevice{ID: "d1", Name: "router", Role: "router"}, cfg, profile)
	if e.Status != entryReady || len(e.Items) != 2 {
		t.Fatalf("entry = %+v", e)
	}
	got := map[string]string{}
	for _, it := range e.Items {
		got[it.Setting] = *it.After
	}
	if got["dhcp.@dnsmasq[0].domain"] != "home.lan" || got["dhcp.lan.leasetime"] != "24h" {
		t.Fatalf("items = %+v", e.Items)
	}
	drift := planSharedDrift(sharedDevice{ID: "d1", Name: "router", Role: "router"}, cfg, profile)
	if drift.Status != "drifted" {
		t.Fatalf("drift = %+v", drift)
	}
	if f, ok := sharedDeviceField("dhcp.dnsmasq.server", cfg); !ok || f.Section != "@dnsmasq[0]" {
		t.Fatalf("server field = %+v ok=%v", f, ok)
	}
}

func TestPlanSharedDrift(t *testing.T) {
	t.Parallel()
	profile := []sharedSetting{{Key: "system.timezone", ScopeKind: scopeAll, Value: "IST-5:30"}}
	d := sharedDevice{ID: "a", Name: "ap1", Role: "access_point"}
	e := planSharedDrift(d, sharedCfg("UTC", "", true, ""), profile)
	if e.Status != "drifted" || len(e.Items) != 1 || e.Items[0].Current == nil || *e.Items[0].Current != "UTC" {
		t.Fatalf("drift = %+v", e)
	}
	same := planSharedDrift(d, sharedCfg("IST-5:30", "", true, ""), profile)
	if same.Status != "in_sync" || len(same.Items) != 1 {
		t.Fatalf("in sync = %+v", same)
	}
	none := planSharedDrift(d, sharedCfg("UTC", "", true, ""), nil)
	if none.Status != "no_profile" {
		t.Fatalf("no profile = %+v", none)
	}
}

func TestPlanSharedUndoRestoresAndRemoves(t *testing.T) {
	t.Parallel()
	applied := roamingEntry{DeviceName: "ap1", Items: []sharedItem{
		{Setting: "system.timezone", Label: "Timezone", Before: strPtr("UTC"), After: strPtr("IST-5:30")},
		{Setting: "system.zonename", Label: "Zone name", Before: nil, After: strPtr("Asia/Kolkata")},
	}}
	items, warns := planSharedUndo(applied, sharedCfg("IST-5:30", "Asia/Kolkata", true, ""))
	if len(items) != 2 || len(warns) != 0 {
		t.Fatalf("items %+v warns %v", items, warns)
	}
	if items[0].After == nil || *items[0].After != "UTC" {
		t.Errorf("tz undo = %+v", items[0])
	}
	if items[1].After != nil {
		t.Errorf("absent option must be removed: %+v", items[1])
	}
	in := sharedInputs(items)
	if in[0].Remove || in[0].Value != "UTC" || !in[1].Remove || in[1].Value != "" {
		t.Errorf("inputs = %+v", in)
	}
	// Changed since: warned but still restored; already original: left alone.
	items, warns = planSharedUndo(applied, sharedCfg("UTC", "Europe/Paris", true, ""))
	if len(items) != 1 || items[0].Setting != "system.zonename" || len(warns) != 2 {
		t.Errorf("after manual edit: %+v %v", items, warns)
	}
}

func TestSharedItemsPassBatchValidation(t *testing.T) {
	t.Parallel()
	items := []sharedItem{
		{Setting: "system.timezone", After: strPtr("UTC")},
		{Setting: "system.zonename", After: nil},
		{Setting: "system.ntp.enabled", After: nil},
		{Setting: "system.ntp.server", After: strPtr("pool.ntp.org")},
	}
	req := configBatchRequest{BaseVersions: map[string]string{"system": "v"}, Changes: sharedInputs(items)}
	if _, msg := validateConfigBatch(req); msg != "" {
		t.Fatal(msg)
	}
}

func TestSortSharedEntriesRouterLast(t *testing.T) {
	t.Parallel()
	e := []roamingEntry{{DeviceID: "r", DeviceName: "a-router"}, {DeviceID: "2", DeviceName: "z-ap"}, {DeviceID: "1", DeviceName: "b-ap"}}
	sortSharedEntries(e, map[string]string{"r": "router", "1": "access_point", "2": "access_point"})
	if e[0].DeviceName != "b-ap" || e[1].DeviceName != "z-ap" || e[2].DeviceName != "a-router" {
		t.Errorf("order = %+v", e)
	}
}

func TestSharedSummaryAndAnnotate(t *testing.T) {
	t.Parallel()
	es := []roamingEntry{{Status: entryReady}, {Status: entryReady}, {Status: entryReady}, {Status: entryUnchanged}}
	if got := sharedSummary(es); got != "3 devices change, 1 already matches" {
		t.Errorf("summary = %q", got)
	}
	ap := []roamingEntry{{Status: entryApplied}}
	src := int64(2)
	runs := []sharedRun{
		{ID: 4, Kind: "undo", Status: "applied", SourceRunID: &src, Entries: ap},
		{ID: 3, Kind: "apply", Status: "applied", Entries: ap},
		{ID: 2, Kind: "apply", Status: "applied", Entries: ap},
	}
	annotateSharedRuns(runs)
	if runs[1].CanUndo != true || runs[2].CanUndo || !runs[2].Undone {
		t.Errorf("annotate = %+v", runs)
	}
}

func TestPlanSharedDeviceOutOfScopeAndUnrestorable(t *testing.T) {
	t.Parallel()
	d := sharedDevice{ID: "a", Name: "ap1", Role: "access_point"}
	routerOnly := []sharedSetting{{Key: "system.timezone", ScopeKind: scopeRole, ScopeRef: "router", Value: "UTC"}}
	e := planSharedDevice(d, sharedCfg("EST5EDT", "", true, ""), routerOnly)
	if e.Status != entrySkipped || e.Reason == "" {
		t.Errorf("out of scope device = %+v", e)
	}
	nine := "a.example\nb.example\nc.example\nd.example\ne.example\nf.example\ng.example\nh.example\ni.example"
	all := []sharedSetting{{Key: "system.ntp.server", ScopeKind: scopeAll, Value: "pool.ntp.org"}}
	e = planSharedDevice(d, sharedCfg("UTC", "", true, nine), all)
	if e.Status != entrySkipped || len(e.Items) != 0 {
		t.Errorf("unrestorable original = %+v", e)
	}
}

func TestNormalizeSharedScopeAndReapedRunUndo(t *testing.T) {
	t.Parallel()
	if got := normalizeSharedScope(scopeDevice, "ABCDEF00-0000-0000-0000-00000000000A"); got != "abcdef00-0000-0000-0000-00000000000a" {
		t.Errorf("device ref = %q", got)
	}
	if got := normalizeSharedScope(scopeRole, "router"); got != "router" {
		t.Errorf("role ref = %q", got)
	}
	runs := []sharedRun{{ID: 1, Kind: "apply", Status: "failed", Entries: []roamingEntry{{Status: entryApplied}}}}
	annotateSharedRuns(runs)
	if !runs[0].CanUndo {
		t.Errorf("a reaped run with applied devices must stay undoable: %+v", runs[0])
	}
	none := []sharedRun{{ID: 2, Kind: "apply", Status: "failed", Entries: []roamingEntry{{Status: entryFailed}}}}
	annotateSharedRuns(none)
	if none[0].CanUndo {
		t.Error("a failed run that changed nothing has nothing to undo")
	}
}
