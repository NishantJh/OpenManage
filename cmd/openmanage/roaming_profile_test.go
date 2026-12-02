package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRoamingPackageFromInventory(t *testing.T) {
	t.Parallel()
	const head = "@@board\n{\"release\":{\"version\":\"24.10.4\"}}\n@@manager\nopkg\n@@installed\n"
	full, space, msg := roamingPackageFromInventory(head + "wpad-openssl\t2024.03.12-r1\tok\n@@df\noverlay 1000 200 300 60% /\n@@mem\nMemTotal: 2000 kB\nMemAvailable: 500 kB\n")
	if msg != "" || full.Variant != variantFull || full.Package != "wpad-openssl" || full.Upgrade != nil {
		t.Fatalf("full = %+v, msg %q", full, msg)
	}
	if space == nil || space.FlashTotalKB != 1000 || space.FlashFreeKB != 300 || space.TmpFreeKB != 500 {
		t.Fatalf("space = %+v", space)
	}
	basic, _, msg := roamingPackageFromInventory(head + "wpad-basic-mbedtls\t2024.03.12-r1\tok\n")
	if msg != "" || basic.Variant != variantBasic || basic.Upgrade == nil || basic.Upgrade.To != "wpad-mbedtls" {
		t.Fatalf("basic = %+v, msg %q", basic, msg)
	}
	unknown, _, msg := roamingPackageFromInventory(head)
	if msg != "" || unknown.Variant != variantUnknown || unknown.Package != "" {
		t.Fatalf("empty list = %+v, msg %q", unknown, msg)
	}
	if _, _, msg := roamingPackageFromInventory("@@board\n{\"release\":{\"version\":\"24.10.4\"}}\n@@installed\nwpad-openssl\t2024\tok\n"); msg == "" {
		t.Fatal("a missing package manager must be reported, not guessed")
	}
}

func TestClassifyHostapdVariants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		pkgs    []string
		variant hostapdVariant
		upgrade string // suggested package, "" for none
	}{
		{[]string{"wpad-basic-mbedtls", "hostapd-common", "busybox"}, variantBasic, "wpad-mbedtls"},
		{[]string{"wpad-basic-wolfssl"}, variantBasic, "wpad-wolfssl"},
		{[]string{"wpad-basic-openssl"}, variantBasic, "wpad-openssl"},
		{[]string{"hostapd-basic-mbedtls"}, variantBasic, "hostapd-mbedtls"},
		{[]string{"wpad-mbedtls"}, variantFull, ""},
		{[]string{"wpad-openssl"}, variantFull, ""},
		{[]string{"wpad-mesh-wolfssl"}, variantFull, ""},
		{[]string{"wpad-mini"}, variantMini, "wpad-mbedtls"},
		{[]string{"hostapd-mini"}, variantMini, "hostapd-mbedtls"},
		{[]string{"wpad"}, variantUnknown, ""},
		{[]string{"hostapd-common", "hostapd-utils"}, variantUnknown, ""},
		{[]string{"busybox"}, variantUnknown, ""},
		{nil, variantUnknown, ""},
		{[]string{"wpad-basic-mbedtls", "hostapd-mbedtls"}, variantUnknown, ""},
	}
	for _, tc := range cases {
		got := classifyHostapd(tc.pkgs)
		if got.Variant != tc.variant {
			t.Errorf("%v: variant %s, want %s", tc.pkgs, got.Variant, tc.variant)
		}
		to := ""
		if got.Upgrade != nil {
			to = got.Upgrade.To
		}
		if to != tc.upgrade {
			t.Errorf("%v: upgrade %q, want %q", tc.pkgs, to, tc.upgrade)
		}
	}
	basic := classifyHostapd([]string{"wpad-basic-mbedtls"})
	if basic.Package != "wpad-basic-mbedtls" || basic.Upgrade.From != "wpad-basic-mbedtls" || len(basic.Upgrade.Unlocks) != 1 || basic.Upgrade.Unlocks[0] != "bss_transition" {
		t.Fatalf("basic = %+v %+v", basic, basic.Upgrade)
	}
}

func TestRoamingEncryptionEligibility(t *testing.T) {
	t.Parallel()
	for enc, want := range map[string]bool{"psk": true, "psk2": true, "psk2+ccmp": true, "psk-mixed+tkip+ccmp": true, "sae": true, "sae-mixed": true,
		"wpa2": false, "wpa3": false, "wpa2+ccmp": false, "owe": false, "none": false, "": false} {
		if ok, _ := roamingEncryptionOK(enc); ok != want {
			t.Errorf("%q = %v, want %v", enc, ok, want)
		}
	}
	if _, psk := roamingEncryptionOK("sae"); psk {
		t.Error("sae must not count as psk")
	}
}

func TestMobilityDomainChoice(t *testing.T) {
	t.Parallel()
	// OpenWrt: echo "$ssid" | md5sum | head -c 4. The newline is part of the hash input,
	// and md5("test\n") = d8e8fca2dc0f896fd7cb4cb0031ba249.
	if got := defaultMobilityDomain("test"); got != "d8e8" {
		t.Fatalf("default for test = %s", got)
	}
	if got := chooseMobilityDomain("Home", []string{"ABCD", "abcd"}); got != "abcd" {
		t.Errorf("shared explicit domain = %s", got)
	}
	if got := chooseMobilityDomain("Home", []string{"abcd", ""}); got != defaultMobilityDomain("Home") {
		t.Errorf("partly unset = %s", got)
	}
	if got := chooseMobilityDomain("Home", []string{"abcd", "1234"}); got != defaultMobilityDomain("Home") {
		t.Errorf("differing = %s", got)
	}
	if got := chooseMobilityDomain("Home", []string{"zzzz", "zzzz"}); got != defaultMobilityDomain("Home") {
		t.Errorf("invalid shared = %s", got)
	}
}

func liveAP(id, name, enc string, pkgs []string, extra map[string]string) roamingLive {
	cfg := roamingCfg("Home", enc, "SUPERSECRETPASS", "5g", extra)
	return roamingLive{ID: id, Name: name, Cfg: cfg, Pkg: classifyHostapd(pkgs)}
}

func findChange(e roamingEntry, section, option string) *roamingOptionChange {
	for _, s := range e.Sections {
		if s.Section != section {
			continue
		}
		for i := range s.Changes {
			if s.Changes[i].Option == option {
				return &s.Changes[i]
			}
		}
	}
	return nil
}

func TestBuildRoamingPlanDiffsBackupsAndSkips(t *testing.T) {
	t.Parallel()
	full := liveAP("a", "ap-full", "psk2", []string{"wpad-mbedtls"}, map[string]string{"ieee80211r": "0", "ieee80211k": "1", "mobility_domain": "ABCD"})
	basic := liveAP("b", "ap-basic", "psk2+ccmp", []string{"wpad-basic-mbedtls"}, map[string]string{"mobility_domain": "abcd"})
	mini := liveAP("c", "ap-mini", "psk2", []string{"wpad-mini"}, nil)
	unknown := liveAP("d", "ap-unknown", "psk2", nil, nil)
	pkgErr := roamingLive{ID: "h", Name: "ap-pkg-err", Cfg: roamingCfg("Home", "psk2", "SUPERSECRETPASS", "5g", nil), Pkg: wifiPackageInfo{Variant: variantUnknown}, PkgReadErr: "The Wi-Fi package could not be read from this access point, so fast-roaming support cannot be confirmed."}
	eap := liveAP("e", "ap-eap", "wpa2", []string{"wpad-mbedtls"}, nil)
	off := liveAP("f", "ap-off", "psk2", []string{"wpad-mbedtls"}, map[string]string{"disabled": "1"})
	broken := roamingLive{ID: "g", Name: "ap-down", ReadErr: "It could not be read."}
	plan := buildRoamingPlan("Home", []roamingLive{broken, off, eap, unknown, mini, basic, pkgErr, full})

	if plan.MobilityDomain != "abcd" {
		t.Fatalf("domain = %s; the two eligible access points share abcd", plan.MobilityDomain)
	}
	by := map[string]roamingEntry{}
	for _, e := range plan.Entries {
		by[e.DeviceName] = e
	}
	f := by["ap-full"]
	if f.Status != entryReady {
		t.Fatalf("full = %+v", f)
	}
	// value -> value, absent -> present, already-correct options left alone.
	if c := findChange(f, "main", "ieee80211r"); c == nil || *c.Before != "0" || *c.After != "1" {
		t.Errorf("ieee80211r change = %+v", c)
	}
	if c := findChange(f, "main", "bss_transition"); c == nil || c.Before != nil || *c.After != "1" {
		t.Errorf("bss_transition change = %+v", c)
	}
	if c := findChange(f, "main", "ft_psk_generate_local"); c == nil || c.Before != nil || *c.After != "1" {
		t.Errorf("ft_psk_generate_local = %+v", c)
	}
	if findChange(f, "main", "ieee80211k") != nil || findChange(f, "main", "mobility_domain") != nil {
		t.Error("already-correct options must not be rewritten (domain compares case-insensitively)")
	}
	b := by["ap-basic"]
	if b.Status != entryReady || findChange(b, "main", "bss_transition") != nil || b.PackageUpgrade == nil || b.PackageUpgrade.To != "wpad-mbedtls" || len(b.Warnings) == 0 {
		t.Errorf("basic = %+v", b)
	}
	if !strings.Contains(strings.Join(b.Warnings, " "), "wpad-mbedtls") {
		t.Errorf("basic warning does not name the suggested package: %v", b.Warnings)
	}
	for name, want := range map[string]string{"ap-mini": "minimal", "ap-unknown": "No Wi-Fi package", "ap-pkg-err": "could not be read", "ap-eap": "security mode", "ap-off": "turned off", "ap-down": "could not be read"} {
		e := by[name]
		if name == "ap-down" {
			if e.Status != entryUnreadable {
				t.Errorf("ap-down = %s, want unreadable", e.Status)
			}
			continue
		}
		if e.Status != entrySkipped || !strings.Contains(e.Reason, want) {
			t.Errorf("%s = %s %q, want skipped containing %q", name, e.Status, e.Reason, want)
		}
	}
	if by["ap-mini"].PackageUpgrade == nil || by["ap-mini"].Package != "wpad-mini" {
		t.Errorf("mini upgrade info = %+v", by["ap-mini"])
	}
	if !strings.Contains(strings.Join(plan.Warnings, " "), "IoT") {
		t.Error("missing IoT warning")
	}
}

func TestBuildRoamingPlanSAEAndUnchanged(t *testing.T) {
	t.Parallel()
	sae := liveAP("a", "ap-sae", "sae-mixed", []string{"wpad-openssl"}, nil)
	plan := buildRoamingPlan("Home", []roamingLive{sae})
	if findChange(plan.Entries[0], "main", "ft_psk_generate_local") != nil {
		t.Error("ft_psk_generate_local must be set for PSK networks only")
	}
	if !hasWarning(plan.Warnings, iotWarning) {
		t.Error("a plan that enables 802.11r must warn about older devices")
	}
	domain := defaultMobilityDomain("Home")
	done := liveAP("a", "ap", "psk2", []string{"wpad-mbedtls"}, map[string]string{"ieee80211r": "true", "mobility_domain": domain, "ft_over_ds": "0",
		"ft_psk_generate_local": "1", "ieee80211k": "1", "bss_transition": "1"})
	plan = buildRoamingPlan("Home", []roamingLive{done})
	if plan.Entries[0].Status != entryUnchanged || len(plan.Entries[0].Sections) != 0 {
		t.Fatalf("already configured = %+v", plan.Entries[0])
	}
	if hasWarning(plan.Warnings, iotWarning) {
		t.Error("a plan with nothing to change must not warn about 802.11r")
	}
}

func hasWarning(warnings []string, want string) bool {
	for _, w := range warnings {
		if w == want {
			return true
		}
	}
	return false
}

func TestPlanRoamingUndoRestoresValuesAndDeletesAbsentOptions(t *testing.T) {
	t.Parallel()
	full := liveAP("a", "ap-full", "psk2", []string{"wpad-mbedtls"}, map[string]string{"ieee80211r": "0", "ft_over_ds": "1"})
	plan := buildRoamingPlan("Home", []roamingLive{full})
	applied := plan.Entries[0]
	// Simulate the applied state of the live config.
	after := uciConfig{}
	for k, v := range full.Cfg {
		after[k] = v
	}
	for _, s := range applied.Sections {
		for _, c := range s.Changes {
			after["wireless."+s.Section+"."+c.Option] = *c.After
		}
	}
	sections, warns := planRoamingUndo(applied, after)
	if len(warns) != 0 {
		t.Fatalf("warnings = %v", warns)
	}
	got := map[string]roamingOptionChange{}
	for _, s := range sections {
		for _, c := range s.Changes {
			got[c.Option] = c
		}
	}
	if c := got["ieee80211r"]; c.After == nil || *c.After != "0" {
		t.Errorf("ieee80211r undo = %+v", c)
	}
	if c := got["ft_over_ds"]; c.After == nil || *c.After != "1" {
		t.Errorf("ft_over_ds undo = %+v", c)
	}
	for _, opt := range []string{"mobility_domain", "ieee80211k", "bss_transition", "ft_psk_generate_local"} {
		if c, ok := got[opt]; !ok || c.After != nil {
			t.Errorf("%s must be deleted (it was absent): %+v", opt, c)
		}
	}
	inputs := roamingInputs(sections)
	removes := 0
	for _, in := range inputs {
		if in.Remove {
			removes++
			if in.Value != "" {
				t.Errorf("remove with value: %+v", in)
			}
		}
	}
	if removes != 4 {
		t.Errorf("removals = %d", removes)
	}
	req := configBatchRequest{BaseVersions: map[string]string{"wireless": "v"}, Changes: inputs, AcknowledgeDisruption: true}
	if _, msg := validateConfigBatchLimits(req, roamingBatchMaxItems, roamingBatchMaxGroups); msg != "" {
		t.Errorf("undo batch rejected: %s", msg)
	}

	// A value someone changed afterwards is flagged but still restored; an option already
	// at its original value is left alone.
	after["wireless.main.ieee80211r"] = "1"
	after["wireless.main.ft_over_ds"] = "1"
	after["wireless.main.mobility_domain"] = "ffff"
	sections, warns = planRoamingUndo(applied, after)
	if len(warns) != 2 || !strings.Contains(strings.Join(warns, " "), "mobility_domain") {
		t.Errorf("warnings = %v", warns)
	}
	for _, s := range sections {
		for _, c := range s.Changes {
			if c.Option == "ft_over_ds" {
				t.Error("an option already at its original value must be left alone")
			}
		}
	}
}

func TestRunRoamingEntriesStopsAtFirstFailure(t *testing.T) {
	t.Parallel()
	mk := func() []roamingEntry {
		var out []roamingEntry
		for i, n := range []string{"a", "b", "c"} {
			out = append(out, roamingEntry{DeviceName: n, DeviceID: n, ChangeID: int64(i + 1), Status: entryReady})
		}
		return append(out, roamingEntry{DeviceName: "skip", Status: entrySkipped})
	}
	run := func(outcomes map[string]string) ([]roamingEntry, string, []string) {
		entries := mk()
		var order []string
		persisted := 0
		status, _ := runRoamingEntries(context.Background(), entries, func(_ context.Context, e roamingEntry) (string, string) {
			order = append(order, e.DeviceName)
			if o, ok := outcomes[e.DeviceName]; ok {
				return o, "detail"
			}
			return "applied", "ok"
		}, func([]roamingEntry) { persisted++ })
		if persisted == 0 {
			t.Error("progress was not persisted")
		}
		return entries, status, order
	}
	_, status, order := run(nil)
	if status != "applied" || strings.Join(order, "") != "abc" {
		t.Fatalf("all ok: %s %v", status, order)
	}
	entries, status, order := run(map[string]string{"b": "rolled_back"})
	if status != "partial" || strings.Join(order, "") != "ab" || entries[0].Status != entryApplied || entries[1].Status != entryRolledBack || entries[2].Status != entryNotAttempted || entries[3].Status != entrySkipped {
		t.Fatalf("rolled back: %s %v %+v", status, order, entries)
	}
	_, status, order = run(map[string]string{"a": "failed"})
	if status != "failed" || strings.Join(order, "") != "a" {
		t.Fatalf("first fails: %s %v", status, order)
	}
}

func TestBatchRemovalPlumbing(t *testing.T) {
	t.Parallel()
	for _, opt := range []string{"ieee80211r", "mobility_domain", "ft_over_ds", "ft_psk_generate_local", "ieee80211k", "bss_transition", "reassociation_deadline"} {
		f, ok := wirelessField("main", opt)
		if !ok || !batchEditableField(f) || !f.Removable || f.Risk != riskDisruptive || f.SectionType != "wifi-iface" {
			t.Errorf("%s: ok=%v editable=%v %+v", opt, ok, batchEditableField(f), f)
		}
	}
	md, _ := wirelessField("main", "mobility_domain")
	for v, ok := range map[string]bool{"abcd": true, "ABCD": true, "abc": false, "abcde": false, "zzzz": false, "": false} {
		if (md.Validate(v) == "") != ok {
			t.Errorf("mobility_domain %q", v)
		}
	}
	rd, _ := wirelessField("main", "reassociation_deadline")
	if rd.Validate("999") == "" || rd.Validate("1000") != "" || rd.Validate("65535") != "" || rd.Validate("65536") == "" {
		t.Error("reassociation_deadline range")
	}
	// A passphrase option is still locked even though a roaming flag contains "psk".
	if f, _ := wirelessField("main", "ft_psk_generate_local"); !batchEditableField(f) {
		t.Error("ft_psk_generate_local is a flag, not a secret")
	}
	req := func(in configBatchInput) string {
		_, msg := validateConfigBatch(configBatchRequest{BaseVersions: map[string]string{"wireless": "v"}, Changes: []configBatchInput{in}, AcknowledgeDisruption: true})
		return msg
	}
	if req(configBatchInput{Setting: "wireless.main.ieee80211r", Remove: true}) != "" {
		t.Error("removing a roaming option should validate")
	}
	if req(configBatchInput{Setting: "wireless.main.ieee80211r", Remove: true, Value: "1"}) == "" {
		t.Error("remove with a value must be rejected")
	}
	if req(configBatchInput{Setting: "wireless.main.ssid", Remove: true}) == "" {
		t.Error("ssid must not be removable")
	}
	cfg := uciConfig{"wireless.main": "wifi-iface", "wireless.main.mode": "ap", "wireless.main.ieee80211r": "1"}
	items, status, _ := buildConfigBatchItems(cfg, []configBatchInput{{Setting: "wireless.main.ieee80211r", Remove: true}})
	if status != 0 || len(items) != 1 || !items[0].Remove || items[0].OldValue != "1" {
		t.Fatalf("items = %+v %d", items, status)
	}
	if _, status, _ := buildConfigBatchItems(cfg, []configBatchInput{{Setting: "wireless.main.ieee80211k", Remove: true}}); status != http.StatusConflict {
		t.Errorf("removing an absent option: %d", status)
	}
	fields := []settingField{}
	for _, it := range items {
		f, _ := settingsField(it.Setting)
		fields = append(fields, f)
	}
	if groups := batchSetGroups(fields, items); len(groups) != 0 {
		t.Errorf("a removal must not be staged as a set: %+v", groups)
	}
	rem := batchRemovals(fields, items)
	if len(rem) != 1 || rem[0] != (batchUCIRemoval{Config: "wireless", Section: "main", Option: "ieee80211r"}) {
		t.Errorf("removals = %+v", rem)
	}
}

func TestRoamingProfileEndpointsRequireAdmin(t *testing.T) {
	t.Parallel()
	a := &app{}
	cases := map[string]http.HandlerFunc{
		"preview": a.previewRoamingProfile, "apply": a.applyRoamingProfile, "undo": a.undoRoamingProfile, "runs": a.listRoamingRuns,
	}
	for name, h := range cases {
		for _, role := range []string{"operator", "readonly"} {
			req := userRequest(http.MethodPost, "/x", `{"ssid":"Home","acknowledge_reconnect":true}`, role)
			req.SetPathValue("run", "1")
			rec := httptest.NewRecorder()
			h(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s as %s: %d", name, role, rec.Code)
			}
		}
	}
}

func TestApplyAndUndoNeedTheReconnectTickbox(t *testing.T) {
	t.Parallel()
	a := &app{}
	for name, h := range map[string]http.HandlerFunc{"apply": a.applyRoamingProfile, "undo": a.undoRoamingProfile} {
		req := userRequest(http.MethodPost, "/x", `{"acknowledge_reconnect":false}`, "admin")
		req.SetPathValue("run", "1")
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s without the tickbox: %d", name, rec.Code)
		}
	}
}

func TestAnnotateRoamingRuns(t *testing.T) {
	t.Parallel()
	applied := []roamingEntry{{Status: entryApplied}}
	one := int64(1)
	runs := []roamingRun{ // newest first
		{ID: 4, Kind: "apply", SSID: "Home", Status: "applied", Entries: applied},
		{ID: 3, Kind: "undo", SSID: "Home", Status: "applied", SourceRunID: &one, Entries: applied},
		{ID: 2, Kind: "apply", SSID: "Other", Status: "partial", Entries: applied},
		{ID: 1, Kind: "apply", SSID: "Home", Status: "applied", Entries: applied},
	}
	annotateRoamingRuns(runs)
	if !runs[0].CanUndo || runs[0].Undone {
		t.Errorf("newest apply: %+v", runs[0])
	}
	if !runs[2].CanUndo {
		t.Errorf("other network is independent: %+v", runs[2])
	}
	if runs[3].CanUndo || !runs[3].Undone {
		t.Errorf("already undone: %+v", runs[3])
	}
	// An older, still-active run is blocked by a newer active run for the same network.
	runs = []roamingRun{
		{ID: 6, Kind: "apply", SSID: "Home", Status: "applied", Entries: applied},
		{ID: 5, Kind: "apply", SSID: "Home", Status: "applied", Entries: applied},
	}
	annotateRoamingRuns(runs)
	if !runs[0].CanUndo || runs[1].CanUndo || runs[1].UndoBlocked == "" {
		t.Errorf("older run must wait for the newer: %+v", runs)
	}
}

func TestRunRoamingEntriesContextExpiryEndsPartial(t *testing.T) {
	t.Parallel()
	mk := func() []roamingEntry {
		return []roamingEntry{{DeviceName: "a", Status: entryReady}, {DeviceName: "b", Status: entryReady}}
	}
	// Expires after the first access point.
	ctx, cancel := context.WithCancel(context.Background())
	entries := mk()
	status, detail := runRoamingEntries(ctx, entries, func(context.Context, roamingEntry) (string, string) {
		cancel()
		return "applied", "ok"
	}, func([]roamingEntry) {})
	if status != "partial" || entries[1].Status != entryNotAttempted || !strings.Contains(detail, "time limit") {
		t.Fatalf("expiry after one: %s %q %+v", status, detail, entries)
	}
	// Already expired before the first.
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	entries = mk()
	status, _ = runRoamingEntries(ctx, entries, func(context.Context, roamingEntry) (string, string) { return "applied", "" }, func([]roamingEntry) {})
	if status != "failed" || entries[0].Status != entryNotAttempted {
		t.Fatalf("expiry before any: %s %+v", status, entries)
	}
}
