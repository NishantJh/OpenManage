package main

import (
	"crypto/md5" // #nosec G501 -- non-security: derives the default mobility-domain id
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

// The Wi-Fi roaming profile (plan.md Section 12, phase R1) turns on the standard roaming
// helpers for one SSID on every access point that carries it: fast transition (802.11r),
// neighbour reports (802.11k) and, where the installed hostapd supports it, BSS transition
// (802.11v). This file is the pure planning half: which access points qualify, which options
// change, what the backup holds and how an undo is built. docs/roaming-profile.md has the
// sources. Nothing here reads a passphrase: only the typed roaming options, the SSID, the
// encryption mode and the radio band are looked at.

type hostapdVariant string

const (
	variantFull    hostapdVariant = "full"    // 802.11r, k and v
	variantBasic   hostapdVariant = "basic"   // 802.11r and k; no WNM, so no 802.11v
	variantMini    hostapdVariant = "mini"    // none of them
	variantUnknown hostapdVariant = "unknown" // not installed, not inventoried, or unrecognised
)

// roamingPackageUpgrade says which better package would unlock more options. Installing it
// is not part of this phase (it is a separate, staged package swap).
type roamingPackageUpgrade struct {
	From    string   `json:"from"`
	To      string   `json:"to"`
	Unlocks []string `json:"unlocks"`
}

type wifiPackageInfo struct {
	Variant hostapdVariant         `json:"variant"`
	Package string                 `json:"package"` // exact installed package name(s), comma separated
	Upgrade *roamingPackageUpgrade `json:"package_upgrade,omitempty"`
}

var tlsLibraries = []string{"openssl", "wolfssl", "mbedtls"}

// classifyHostapd inspects installed package names. OpenWrt builds hostapd as -mini (no fast
// roaming), -basic (CONFIG_IEEE80211R but not WNM) and the full -openssl/-wolfssl/-mbedtls
// variants (both). wpad-mesh-* are full builds plus mesh.
func classifyHostapd(names []string) wifiPackageInfo {
	var found []string
	for _, n := range names {
		switch {
		case n == "hostapd-common" || n == "hostapd-utils":
		case n == "wpad" || n == "hostapd" || strings.HasPrefix(n, "wpad-") || strings.HasPrefix(n, "hostapd-"):
			found = append(found, n)
		}
	}
	sort.Strings(found)
	if len(found) == 0 {
		return wifiPackageInfo{Variant: variantUnknown}
	}
	info := wifiPackageInfo{Package: strings.Join(found, ", ")}
	variants := map[hostapdVariant]bool{}
	for _, n := range found {
		variants[variantOfPackage(n)] = true
	}
	if len(variants) != 1 {
		info.Variant = variantUnknown
		return info
	}
	info.Variant = variantOfPackage(found[0])
	if len(found) == 1 {
		info.Upgrade = suggestUpgrade(found[0], info.Variant)
	}
	return info
}

func variantOfPackage(name string) hostapdVariant {
	switch {
	case strings.Contains(name, "-mini"):
		return variantMini
	case strings.Contains(name, "-basic"):
		return variantBasic
	}
	for _, lib := range tlsLibraries {
		if strings.HasSuffix(name, "-"+lib) {
			return variantFull
		}
	}
	return variantUnknown
}

// suggestUpgrade names the full package with the same TLS library (wpad-basic-mbedtls ->
// wpad-mbedtls). A mini build has no library in its name, so mbedtls, the 24.10 default,
// is suggested.
func suggestUpgrade(name string, v hostapdVariant) *roamingPackageUpgrade {
	family := "wpad"
	if strings.HasPrefix(name, "hostapd") {
		family = "hostapd"
	}
	switch v {
	case variantBasic:
		for _, lib := range tlsLibraries {
			if name == family+"-basic-"+lib {
				return &roamingPackageUpgrade{From: name, To: family + "-" + lib, Unlocks: []string{"bss_transition"}}
			}
		}
	case variantMini:
		return &roamingPackageUpgrade{From: name, To: family + "-mbedtls", Unlocks: []string{"ieee80211r", "ieee80211k", "bss_transition"}}
	}
	return nil
}

type roamingSpace struct {
	FlashFreeKB  int64 `json:"flash_free_kb"`
	FlashTotalKB int64 `json:"flash_total_kb"`
	// TmpFreeKB is the available RAM, which backs /tmp. It is an approximation.
	TmpFreeKB int64 `json:"tmp_free_kb"`
}

// roamingLive is one access point as read for a preview: its live configuration plus the package
// list and free space read from the same device over the same verified SSH session.
type roamingLive struct {
	ID          string
	Name        string
	Cfg         uciConfig
	Pkg         wifiPackageInfo
	PkgReadErr  string
	InventoryAt *time.Time
	Space       *roamingSpace
	ReadErr     string
	// NrsyncdInstalled is true when nrsyncd is running on this device.
	NrsyncdInstalled bool
}

type roamingOptionChange struct {
	Option string  `json:"option"`
	Before *string `json:"before"` // nil: the option was absent
	After  *string `json:"after"`  // nil: the option is deleted (undo of a previously absent option)
}

type roamingSectionPlan struct {
	Section string                `json:"section"`
	Band    string                `json:"band,omitempty"`
	Changes []roamingOptionChange `json:"changes"`
}

const (
	entryReady        = "ready"
	entrySkipped      = "skipped"
	entryUnchanged    = "unchanged"
	entryApplied      = "applied"
	entryFailed       = "failed"
	entryRolledBack   = "rolled_back"
	entryNotAttempted = "not_attempted"
	// entryUnreadable means the live configuration could not be read, so it is unknown whether
	// the access point carries the network. Apply is blocked until a new preview reads it.
	entryUnreadable = "unreadable"
)

type roamingEntry struct {
	DeviceID       string                 `json:"device_id"`
	DeviceName     string                 `json:"device_name"`
	Status         string                 `json:"status"`
	Reason         string                 `json:"reason,omitempty"`
	Detail         string                 `json:"detail,omitempty"`
	ChangeID       int64                  `json:"change_id,omitempty"`
	Variant        hostapdVariant         `json:"variant"`
	Package        string                 `json:"package,omitempty"`
	PackageUpgrade *roamingPackageUpgrade `json:"package_upgrade,omitempty"`
	InventoryAt    *time.Time             `json:"inventory_at,omitempty"`
	Space          *roamingSpace          `json:"space,omitempty"`
	Sections       []roamingSectionPlan   `json:"sections"`
	// Items is used by the shared settings fleet runs (plan.md Section 14); roaming leaves it empty.
	Items    []sharedItem `json:"items,omitempty"`
	Warnings []string     `json:"warnings,omitempty"`
}

const roamingMaxSections = 8

// roamingEncryptionOK accepts personal-security modes only: PSK and SAE, with optional
// +cipher suffixes. Enterprise (EAP) fast roaming needs key holders and is not offered.
func roamingEncryptionOK(enc string) (ok bool, psk bool) {
	base := strings.SplitN(enc, "+", 2)[0]
	switch base {
	case "psk", "psk2", "psk-mixed":
		return true, true
	case "sae", "sae-mixed":
		return true, false
	}
	return false, false
}

// defaultMobilityDomain is what OpenWrt's hostapd.sh derives when the option is unset:
// the first four hex characters of md5 of `echo "$ssid"`, which includes the newline.
func defaultMobilityDomain(ssid string) string {
	// nosemgrep
	sum := md5.Sum([]byte(ssid + "\n")) // #nosec G401 -- non-security id, matches the LuCI shell derivation
	return hex.EncodeToString(sum[:])[:4]
}

// chooseMobilityDomain keeps one explicit domain every section already shares, else uses the
// OpenWrt default so access points that relied on it do not change.
func chooseMobilityDomain(ssid string, existing []string) string {
	if len(existing) > 0 {
		first := strings.ToLower(existing[0])
		same := mobilityDomainPattern.MatchString(first)
		for _, e := range existing {
			if strings.ToLower(e) != first {
				same = false
			}
		}
		if same {
			return first
		}
	}
	return defaultMobilityDomain(ssid)
}

type apSection struct {
	Name, Band, Encryption string
	Disabled               bool
}

// apSectionsFor lists the access-point wifi-iface sections that offer ssid.
func apSectionsFor(cfg uciConfig, ssid string) []apSection {
	var out []apSection
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
			continue
		}
		if mode := cfg[path+".mode"]; mode != "" && mode != "ap" {
			continue
		}
		if cfg[path+".ssid"] != ssid {
			continue
		}
		out = append(out, apSection{
			Name: parts[1], Band: radioBand(cfg, "wireless."+cfg[path+".device"]),
			Encryption: cfg[path+".encryption"], Disabled: cfg[path+".disabled"] == "1",
		})
	}
	sort.Slice(out, func(i, j int) bool { return naturalLess(out[i].Name, out[j].Name) })
	return out
}

type optionValue struct{ Option, Value string }

// desiredRoamingOptions is the profile for one section, in a fixed order.
func desiredRoamingOptions(psk bool, v hostapdVariant, domain string) []optionValue {
	opts := []optionValue{{"ieee80211r", "1"}, {"mobility_domain", domain}, {"ft_over_ds", "0"}}
	if psk {
		opts = append(opts, optionValue{"ft_psk_generate_local", "1"})
	}
	opts = append(opts, optionValue{"ieee80211k", "1"})
	if v == variantFull {
		opts = append(opts, optionValue{"bss_transition", "1"})
	}
	return opts
}

// roamingValueEqual compares UCI values the way hostapd reads them.
func roamingValueEqual(option, a, b string) bool {
	switch option {
	case "mobility_domain":
		return strings.EqualFold(a, b)
	case "ieee80211r", "ieee80211k", "bss_transition", "ft_over_ds", "ft_psk_generate_local":
		x, okx := uciBoolValue(a)
		y, oky := uciBoolValue(b)
		return okx && oky && x == y
	}
	return a == b
}

func strPtr(s string) *string { return &s }

const (
	iotWarning = "Some older or IoT devices fail to connect when 802.11r is on. If you have any, keep a separate non-roaming network for them."
)

// roamingPlan is the combined plan for all access points that carry one SSID.
type roamingPlan struct {
	SSID           string
	MobilityDomain string
	Entries        []roamingEntry
	Warnings       []string
}

func buildRoamingPlan(ssid string, devices []roamingLive) roamingPlan {
	sort.Slice(devices, func(i, j int) bool { return devices[i].Name < devices[j].Name })
	plan := roamingPlan{SSID: ssid, Entries: []roamingEntry{}, Warnings: []string{}}
	type eligible struct {
		live roamingLive
		secs []apSection
	}
	var ok []eligible
	unreadable := 0
	var domains []string
	for _, d := range devices {
		e := roamingEntry{DeviceID: d.ID, DeviceName: d.Name, Variant: d.Pkg.Variant, Package: d.Pkg.Package,
			PackageUpgrade: d.Pkg.Upgrade, InventoryAt: d.InventoryAt, Space: d.Space, Sections: []roamingSectionPlan{}}
		if d.ReadErr != "" {
			e.Status, e.Reason = entryUnreadable, d.ReadErr
			plan.Entries = append(plan.Entries, e)
			unreadable++
			continue
		}
		all := apSectionsFor(d.Cfg, ssid)
		if len(all) == 0 {
			continue // the live configuration no longer offers this network here
		}
		var active []apSection
		for _, s := range all {
			if s.Disabled {
				e.Warnings = append(e.Warnings, "The network is turned off on one radio, which is left unchanged.")
				continue
			}
			active = append(active, s)
		}
		switch {
		case len(active) == 0:
			e.Status, e.Reason = entrySkipped, "The network is turned off on this access point."
		case len(active) > roamingMaxSections:
			e.Status, e.Reason = entrySkipped, "It offers this network on too many radios to change in one step."
		case !allEncryptionOK(active):
			e.Status, e.Reason = entrySkipped, "It uses a security mode the roaming profile does not support (only WPA2/WPA3 personal passphrase networks)."
		case d.Pkg.Variant == variantMini:
			e.Status, e.Reason = entrySkipped, "Its Wi-Fi package ("+d.Pkg.Package+") is the minimal build and does not support fast roaming."
		case d.Pkg.Variant == variantUnknown:
			switch {
			case d.PkgReadErr != "":
				e.Reason = d.PkgReadErr
			case d.Pkg.Package == "":
				e.Reason = "No Wi-Fi package (wpad or hostapd) was found on this access point."
			default:
				e.Reason = "The Wi-Fi package (" + d.Pkg.Package + ") is not recognised, so fast-roaming support cannot be confirmed."
			}
			e.Status = entrySkipped
		}
		if e.Status == entrySkipped {
			plan.Entries = append(plan.Entries, e)
			continue
		}
		if d.Pkg.Variant == variantBasic {
			warning := "Network steering (802.11v) needs the full Wi-Fi package, so it is not set on this access point."
			if d.Pkg.Upgrade != nil {
				warning += " Installing " + d.Pkg.Upgrade.To + " will be offered in a later update."
			}
			e.Warnings = append(e.Warnings, warning)
		}
		e.Status = entryReady
		plan.Entries = append(plan.Entries, e)
		for _, s := range active {
			domains = append(domains, d.Cfg["wireless."+s.Name+".mobility_domain"])
		}
		ok = append(ok, eligible{live: d, secs: active})
	}
	plan.MobilityDomain = chooseMobilityDomain(ssid, domains)

	// Fill in the section diffs on the matching entries.
	byID := map[string]*roamingEntry{}
	for i := range plan.Entries {
		byID[plan.Entries[i].DeviceID] = &plan.Entries[i]
	}
	encs := map[string]bool{}
	enablesR := false
	for _, el := range ok {
		e := byID[el.live.ID]
		changed := false
		for _, s := range el.secs {
			_, psk := roamingEncryptionOK(s.Encryption)
			encs[strings.SplitN(s.Encryption, "+", 2)[0]] = true
			sp := roamingSectionPlan{Section: s.Name, Band: s.Band}
			for _, want := range desiredRoamingOptions(psk, el.live.Pkg.Variant, plan.MobilityDomain) {
				path := "wireless." + s.Name + "." + want.Option
				cur, present := el.live.Cfg[path]
				if present && roamingValueEqual(want.Option, cur, want.Value) {
					continue
				}
				if want.Option == "ieee80211r" && want.Value == "1" {
					enablesR = true
				}
				ch := roamingOptionChange{Option: want.Option, After: strPtr(want.Value)}
				if present {
					ch.Before = strPtr(cur)
				}
				sp.Changes = append(sp.Changes, ch)
			}
			if len(sp.Changes) > 0 {
				changed = true
				e.Sections = append(e.Sections, sp)
			}
		}
		if !changed {
			e.Status = entryUnchanged
		}
	}
	// Only warn about 802.11r's compatibility when this plan actually turns it on.
	if enablesR {
		plan.Warnings = append([]string{iotWarning}, plan.Warnings...)
	}
	if len(encs) > 1 {
		plan.Warnings = append(plan.Warnings, "The access points use different security modes for this network. Roaming between them will not work until they match.")
	}
	if unreadable > 0 {
		plan.Warnings = append(plan.Warnings, countAPs(unreadable)+" could not be read, so it is unknown whether they carry this network. Applying is blocked until a new preview can read them.")
	}
	skipped := 0
	for _, e := range plan.Entries {
		if e.Status == entrySkipped {
			skipped++
		}
	}
	if skipped > 0 {
		plan.Warnings = append(plan.Warnings, "Skipped access points keep their current settings, so devices moving between them and the others reconnect normally instead of roaming quickly.")
	}
	return plan
}

func allEncryptionOK(secs []apSection) bool {
	for _, s := range secs {
		if ok, _ := roamingEncryptionOK(s.Encryption); !ok {
			return false
		}
	}
	return true
}

// roamingInputs turns a section plan into batch changes. A nil After deletes the option.
func roamingInputs(sections []roamingSectionPlan) []configBatchInput {
	var out []configBatchInput
	for _, s := range sections {
		for _, c := range s.Changes {
			in := configBatchInput{Setting: "wireless." + s.Section + "." + c.Option}
			if c.After == nil {
				in.Remove = true
			} else {
				in.Value = *c.After
			}
			out = append(out, in)
		}
	}
	return out
}

// planRoamingUndo restores the backed-up values of one applied entry against the live
// configuration: a value goes back to its old value, an option that was absent is deleted.
// Options already at their backed-up value are left alone. The warnings name options that
// someone changed after the profile was applied; they are restored anyway.
func planRoamingUndo(applied roamingEntry, cfg uciConfig) ([]roamingSectionPlan, []string) {
	var out []roamingSectionPlan
	var warnings []string
	for _, s := range applied.Sections {
		path := "wireless." + s.Section
		if cfg[path] != "wifi-iface" {
			warnings = append(warnings, "Section "+s.Section+" no longer exists on "+applied.DeviceName+"; it was skipped.")
			continue
		}
		sp := roamingSectionPlan{Section: s.Section, Band: s.Band}
		for _, c := range s.Changes {
			cur, present := cfg[path+"."+c.Option]
			if c.After != nil && (!present || !roamingValueEqual(c.Option, cur, *c.After)) {
				warnings = append(warnings, applied.DeviceName+" "+s.Section+": "+c.Option+" was changed after the profile was applied; it is restored to the original anyway.")
			}
			ch := roamingOptionChange{Option: c.Option}
			if present {
				ch.Before = strPtr(cur)
			}
			switch {
			case c.Before == nil && !present:
				continue
			case c.Before == nil:
				ch.After = nil
			case present && cur == *c.Before:
				continue
			default:
				ch.After = strPtr(*c.Before)
			}
			sp.Changes = append(sp.Changes, ch)
		}
		if len(sp.Changes) > 0 {
			out = append(out, sp)
		}
	}
	return out, warnings
}
