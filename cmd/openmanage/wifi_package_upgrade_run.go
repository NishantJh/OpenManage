package main

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// wifiSwapPoll is how often the detached swap's status file is read. A variable so
// tests can run quickly.
var wifiSwapPoll = 3 * time.Second

// wifiSwapStartGrace is how long a missing status file is tolerated after the script
// was started.
var wifiSwapStartGrace = 45 * time.Second

type wifiOpener func(ctx context.Context) (*deviceSession, error)

// wifiUpgradeHooks lets the caller record progress and gate the point of no return.
type wifiUpgradeHooks struct {
	Step func(string)
	// BeginSwap records that the swap is about to start and returns false if the job
	// was cancelled first. After it returns true the job can no longer be cancelled.
	BeginSwap func() (context.Context, bool)
	// Inventory receives every package inventory the job read from the device (before the swap,
	// and after it with own set), so the store keeps it (docs/device-data.md S4).
	Inventory func(m firmwareManifest, own bool)
	// AcknowledgedExtra is the request's acknowledge_extra_packages. The job enforces it
	// against its own fresh preflight, so the page's tick is not the only gate.
	AcknowledgedExtra bool
	// Want is empty for the R1b upgrade or a wpad-mesh-* build for the PS1 mesh swap.
	Want string
}

// wifiExtraAckProblem refuses a start when the dependency set also changes other
// packages and the caller did not acknowledge that.
func wifiExtraAckProblem(alsoUpgraded []wifiPackageChange, acknowledged bool) string {
	if len(alsoUpgraded) > 0 && !acknowledged {
		return "Not changed: other packages would be upgraded too and that was not acknowledged"
	}
	return ""
}

type wifiUpgradeResult struct {
	Status        string // done, failed, rolled_back, cancelled
	Detail        string
	Checks        []upgradeCheck
	OldPackage    string
	OldVersion    string
	NewPackage    string
	OverlayFreeKB int64
	TmpFreeKB     int64
	StagedNewKB   int64
	StagedOldKB   int64
}

// wifiPackagePreview is what the UI shows before the administrator confirms.
type wifiPackagePreview struct {
	Manager        string `json:"package_manager"`
	Release        string `json:"release"`
	CurrentPackage string `json:"current_package"`
	CurrentVersion string `json:"current_version"`
	TargetPackage  string `json:"target_package"`
	Full           bool   `json:"full"`
	Eligible       bool   `json:"eligible"`
	OverlayFreeKB  int64  `json:"overlay_free_kb"`
	OverlayTotalKB int64  `json:"overlay_total_kb"`
	TmpFreeKB      int64  `json:"tmp_free_kb"`
	MinFlashKB     int64  `json:"min_flash_kb"`
	MinTmpKB       int64  `json:"min_tmp_kb"`
	WifiUp         int    `json:"wifi_up"`
	Hostapd        int    `json:"hostapd"`
	BSSTransition  int    `json:"bss_transition"`
	// AlsoUpgraded lists packages the apk dependency set changes besides the Wi-Fi package.
	AlsoUpgraded []wifiPackageChange `json:"also_upgraded"`
	Checks       []upgradeCheck      `json:"checks"`
	// NoRadios is set when the device has no Wi-Fi radio at all, so no Wi-Fi software
	// offer or warning makes sense for it.
	NoRadios bool `json:"no_radios,omitempty"`
}

type wifiPackageChange struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}

type wifiPreflight struct {
	Preview  wifiPackagePreview
	Manifest firmwareManifest
	Variant  wifiVariant
	Baseline wifiReadback
}

// wifiPackagePreflight reads the device (read-only) and decides whether the upgrade is
// possible. It is used by the preview endpoint and again by the job itself, so the job
// never relies on what the page showed earlier.
func wifiPackagePreflight(session *deviceSession, want string, mayRefreshLists bool) (wifiPreflight, string) {
	inv := session.run(firmwareInventoryOperation)
	manifest, err := parseFirmwareInventory(inv.Output)
	if inv.Status != "ok" || err != nil {
		return wifiPreflight{}, "could not read the device's package inventory"
	}
	pf := wifiPreflight{Manifest: manifest}
	pf.Preview = wifiPackagePreview{
		Manager: manifest.PackageManager, Release: manifest.Release,
		OverlayFreeKB: manifest.OverlayFreeKB, OverlayTotalKB: manifest.OverlayTotalKB,
		MinFlashKB: wifiPkgMinFlashKB, MinTmpKB: wifiPkgMinTmpKB, Checks: []upgradeCheck{}, AlsoUpgraded: []wifiPackageChange{},
	}
	variant, checks := wifiVariantFor(manifest, want)
	pf.Variant = variant
	pf.Preview.CurrentPackage, pf.Preview.CurrentVersion = variant.Current, variant.CurrentVersion
	pf.Preview.TargetPackage, pf.Preview.Full = variant.Target, variant.Full
	pf.Preview.Checks = append(pf.Preview.Checks, checks...)
	if checksFailed(checks) || variant.Full {
		if !variant.Full {
			if probe := session.run(wifiProbeOperation); probe.Status == "ok" {
				pf.Preview.NoRadios = wifiHasNoRadio(splitInventorySections(probe.Output)["wireless"])
			}
		}
		return pf, ""
	}
	if manifest.PackageManager == "apk" {
		op, ok := wifiApkDriftOperation(variant.Target, variant.Current)
		if !ok {
			pf.Preview.Checks = append(pf.Preview.Checks, upgradeCheck{Name: "package dependency simulation", Status: "failed",
				Detail: "the package manager could not check additional package changes; the upgrade is blocked"})
		} else {
			res := session.run(op)
			if res.Status != "ok" && mayRefreshLists {
				// A fresh device has no package lists, so apk cannot simulate anything. Refreshing
				// the lists changes no package; try once more after it. Only the started job does
				// this: the preview must stay read-only.
				if ops, ok := wifiStageOperations(manifest.PackageManager, variant.Current, variant.CurrentVersion, variant.Target); ok {
					if session.runWriteRaw(ops.Feeds, nil).Status == "ok" {
						res = session.run(op)
					}
				}
			}
			drift, check := wifiApkDriftCheck(res.Status, res.Output, manifest.Packages, variant.Target)
			if drift != nil { // never null in JSON: the page reads .length
				pf.Preview.AlsoUpgraded = drift
			}
			if res.Status != "ok" && !mayRefreshLists {
				check = upgradeCheck{Name: "package dependency simulation", Status: "warning",
					Detail: "the package lists may be missing (a fresh device); they are refreshed when the upgrade starts, which then checks again"}
			}
			pf.Preview.Checks = append(pf.Preview.Checks, check)
		}
	}

	probe := session.run(wifiProbeOperation)
	if probe.Status != "ok" {
		pf.Preview.Checks = append(pf.Preview.Checks, upgradeCheck{Name: "device probe", Status: "failed", Detail: "could not read the device's network and Wi-Fi state"})
		return pf, ""
	}
	sec := splitInventorySections(probe.Output)
	pf.Preview.NoRadios = wifiHasNoRadio(sec["wireless"])
	pf.Preview.Checks = append(pf.Preview.Checks, wifiUplinkCheck(parseWifiUplink(sec["uplink"], sec["wireless"])))

	_, pf.Preview.TmpFreeKB = parseDF(sec["tmp"])
	for _, line := range sec["wifi"] {
		if rb := parseWifiReadback(line); rb.OK {
			pf.Baseline = rb
			break
		}
	}
	pf.Preview.WifiUp, pf.Preview.Hostapd, pf.Preview.BSSTransition = pf.Baseline.Up, pf.Baseline.Hostapd, pf.Baseline.BSSTrans
	if pf.Baseline.OK && pf.Baseline.Hostapd == 0 {
		// No access point interface exists (a fresh or factory-reset device, or radios switched off),
		// whatever else the radios report, so a swap cannot cut any client off. The swap then checks the packages only; there is no Wi-Fi to read back.
		pf.Baseline.Off = true
		// Say what the live read-back shows; the config is only added when it agrees with it.
		why := "No Wi-Fi network is broadcasting on this device"
		if pf.Baseline.Up > 0 {
			why += " (" + strconv.Itoa(pf.Baseline.Up) + " radio(s) up, no access point interface)"
		} else if wifiOffByConfig(sec["wireless"]) {
			why = "Wi-Fi is switched off in the config (a fresh device)"
		}
		pf.Preview.Checks = append(pf.Preview.Checks, upgradeCheck{Name: "Wi-Fi is up", Status: "ok", Detail: why + ", so there is nothing to lose; the swap only checks the packages"})
	} else if !pf.Baseline.OK || pf.Baseline.Hostapd < 1 || pf.Baseline.Up < 1 {
		pf.Preview.Checks = append(pf.Preview.Checks, upgradeCheck{Name: "Wi-Fi is up", Status: "failed", Detail: "Wi-Fi is partly running on this device (" + wifiBaselineText(pf.Baseline) + "), so a read-back after the swap could not show it recovering"})
	} else {
		pf.Preview.Checks = append(pf.Preview.Checks, upgradeCheck{Name: "Wi-Fi is up", Status: "ok", Detail: "Wi-Fi is up with " + strconv.Itoa(pf.Baseline.Hostapd) + " access point interface(s)"})
	}
	pf.Preview.Checks = append(pf.Preview.Checks, wifiPackagePreSpace(manifest.OverlayFreeKB, pf.Preview.TmpFreeKB)...)

	if len(sec["swapstatus"]) > 0 {
		switch strings.TrimSpace(sec["swapstatus"][0]) {
		case "verifying", "swapping", "rolling-back":
			pf.Preview.Checks = append(pf.Preview.Checks, upgradeCheck{Name: "earlier swap", Status: "failed", Detail: "a swap script from an earlier attempt is still running on the device; its staged files must not be touched"})
		}
	}
	if len(sec["stage"]) > 0 && strings.TrimSpace(sec["stage"][0]) == "present" {
		pf.Preview.Checks = append(pf.Preview.Checks, upgradeCheck{Name: "earlier staging", Status: "warning", Detail: "a staging directory from an earlier attempt exists and will be removed first"})
	}
	pf.Preview.Eligible = !checksFailed(pf.Preview.Checks)
	return pf, ""
}

// runWifiPackageUpgrade performs the whole job against one device. It changes nothing
// until every staging, verification and space check has passed.
func runWifiPackageUpgrade(ctx context.Context, open wifiOpener, h wifiUpgradeHooks) (res wifiUpgradeResult) {
	step := func(s string) {
		if h.Step != nil {
			h.Step(s)
		}
	}
	checks := []upgradeCheck{}
	res.Checks = checks
	finish := func(status, detail string) wifiUpgradeResult {
		res.Status, res.Detail, res.Checks = status, detail, checks
		return res
	}
	// cancelled or failed: a cancelled context during staging means the administrator
	// cancelled (or the server is stopping); nothing was changed either way.
	stopped := func(detail string) wifiUpgradeResult {
		if ctx.Err() != nil {
			return finish("cancelled", "stopped before the swap; nothing was changed on the device")
		}
		return finish("failed", detail)
	}

	session, err := open(ctx)
	if err != nil {
		return finish("failed", "could not open a verified SSH session to the device")
	}
	sessionOpen := true
	closeSession := func() {
		if sessionOpen {
			session.Close()
			sessionOpen = false
		}
	}
	defer closeSession()

	step("checking the device")
	pf, msg := wifiPackagePreflight(session, h.Want, true)
	if msg != "" {
		return stopped(msg)
	}
	if h.Inventory != nil {
		h.Inventory(pf.Manifest, false)
	}
	checks = append(checks, pf.Preview.Checks...)
	res.OldPackage, res.OldVersion, res.NewPackage = pf.Variant.Current, pf.Variant.CurrentVersion, pf.Variant.Target
	res.OverlayFreeKB, res.TmpFreeKB = pf.Preview.OverlayFreeKB, pf.Preview.TmpFreeKB
	if pf.Variant.Full {
		return finish("failed", "Not changed: the device already has a full Wi-Fi package")
	}
	if !pf.Preview.Eligible {
		if wifiSpaceFailed(pf.Preview.Checks) {
			return stopped(wifiNoSpaceMessage)
		}
		return stopped("Not changed: a safety check failed")
	}
	if m := wifiExtraAckProblem(pf.Preview.AlsoUpgraded, h.AcknowledgedExtra); m != "" {
		return stopped(m)
	}
	ops, ok := wifiStageOperations(pf.Manifest.PackageManager, pf.Variant.Current, pf.Variant.CurrentVersion, pf.Variant.Target)
	if !ok {
		return finish("failed", "Not changed. This device has no supported package manager (apk or opkg), so its Wi-Fi software cannot be replaced from here.")
	}
	script, ok := wifiSwapScript(wifiPkgDir, pf.Manifest.PackageManager, pf.Variant.Current, pf.Variant.Target)
	if !ok {
		return finish("failed", "Not changed: the swap script could not be built")
	}
	if pf.Baseline.Off {
		script = strings.Replace(script, "WIFI_OFF=0 #", "WIFI_OFF=1 #", 1)
	}

	// From here on there may be a staging directory to remove, unless the device is
	// left in a state that needs its staged files (a failed rollback, or an unknown one).
	staged := false
	keepStaged := false
	defer func() {
		if !staged || keepStaged {
			return
		}
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if s, err := open(cctx); err == nil {
			s.runWriteRaw(wifiCacheCleanOperation(pf.Manifest.PackageManager), nil)
			s.runWriteRaw(opWifiPkgCleanup, nil)
			s.Close()
		}
	}()

	step("preparing the staging directory")
	session.runWriteRaw(opWifiPkgCleanup, nil)
	staged = true
	if r := session.runWriteRaw(opWifiPkgMkdir, nil); r.Status != "ok" {
		return stopped("Not changed: could not create the staging directory")
	}
	step("refreshing the package lists")
	if r := session.runWriteRaw(ops.Feeds, nil); r.Status != "ok" {
		checks = append(checks, upgradeCheck{Name: "package lists", Status: "failed", Detail: "the package feeds could not be refreshed"})
		why := wifiFeedProblem(diagnoseWifiFeeds(session.run(wifiFeedDiagOperation).Output), pf.Manifest.PackageManager, pf.Manifest.Release)
		return stopped("Not changed. " + why)
	}
	step("downloading the full Wi-Fi package and its dependencies")
	if r := session.runWriteRaw(ops.StageNew, nil); r.Status != "ok" {
		checks = append(checks, upgradeCheck{Name: "full package download", Status: "failed", Detail: "the package manager could not download " + pf.Variant.Target})
		return stopped("Not changed: the full package could not be downloaded or verified")
	}
	step("downloading the installed version for rollback")
	r := session.runWriteRaw(ops.StageOld, nil)
	if r.Status != "ok" && ops.StageOldFeed.command != "" {
		r = session.runWriteRaw(ops.StageOldFeed, nil)
	}
	if r.Status != "ok" {
		checks = append(checks, upgradeCheck{Name: "old package download", Status: "failed", Detail: "the package manager could not download the installed " + pf.Variant.Current + " for rollback"})
		return stopped("Not changed: the installed version could not be downloaded, so it could not be restored if needed")
	}
	step("verifying the downloaded files")
	list := session.run(wifiStagedListOperation)
	if list.Status != "ok" {
		return stopped("Not changed: the staged files could not be listed")
	}
	listing := parseStagedListing(list.Output)
	vchecks := verifyStaged(listing, pf.Variant, pf.Manifest.Packages)
	checks = append(checks, vchecks...)
	if checksFailed(vchecks) {
		why := "the staged packages did not verify"
		for _, c := range vchecks {
			if c.Status == "failed" && c.Detail != "" {
				why += " (" + c.Detail + ")"
				break
			}
		}
		return stopped("Not changed: " + why)
	}
	if r := session.runWriteRaw(opWifiPkgHash, nil); r.Status != "ok" {
		return stopped("Not changed: the staged files could not be hashed")
	}
	res.StagedNewKB, res.StagedOldKB, res.TmpFreeKB = listing.NewKB, listing.OldKB, listing.TmpFreeKB
	schecks := wifiPackageStagedSpace(listing.NewKB, listing.OldKB, listing.NewInstKB, listing.OldInstKB, pf.Manifest.OverlayFreeKB, listing.TmpFreeKB)
	checks = append(checks, schecks...)
	if checksFailed(schecks) {
		return stopped(wifiNoSpaceMessage)
	}
	if r := session.runWriteRaw(opWifiPkgWriteScript, []byte(script)); r.Status != "ok" {
		return stopped("Not changed: the swap script could not be written")
	}
	if ctx.Err() != nil {
		return stopped("")
	}

	// Point of no return for cancellation.
	if h.BeginSwap != nil {
		swapCtx, ok := h.BeginSwap()
		if !ok {
			return finish("cancelled", "cancelled before the swap; nothing was changed on the device")
		}
		ctx = swapCtx
	}
	step("swapping the package (Wi-Fi restarts briefly)")
	if r := session.runWriteRaw(opWifiPkgStart, nil); r.Status != "ok" {
		// The script may or may not have started. Treat it as started and read its status.
		checks = append(checks, upgradeCheck{Name: "start swap", Status: "warning", Detail: "the start command did not report success; checking the device"})
	}
	closeSession()

	status := pollWifiSwap(ctx, open)
	dec := decideWifiOutcome(ctx, open, status, pf)
	if dec.manifest != nil && h.Inventory != nil {
		h.Inventory(*dec.manifest, true)
	}
	if dec.action == wifiDecisionRollback {
		step("the read-back disagreed; restoring the previous package")
		checks = append(checks, dec.checks...)
		if s, err := open(ctx); err == nil {
			s.runWriteRaw(opWifiPkgRollback, nil)
			s.Close()
		}
		status = pollWifiSwap(ctx, open)
		if status == "rolled-back" {
			dec.action = wifiDecisionRolledBack
		} else if status == "rollback-failed" {
			dec.action = wifiDecisionRollbackFailed
		} else {
			dec.action = wifiDecisionUnknown
		}
		dec.checks = nil
		dec.independent = true
	}
	checks = append(checks, dec.checks...)
	if dec.manifest != nil && pf.Manifest.OverlayFreeKB > 0 && dec.manifest.OverlayFreeKB > 0 {
		used := pf.Manifest.OverlayFreeKB - dec.manifest.OverlayFreeKB
		checks = append(checks, upgradeCheck{Name: "flash used by the swap", Status: "ok",
			Detail: strconv.FormatInt(used, 10) + " KiB of flash (" + strconv.FormatInt(dec.manifest.OverlayFreeKB, 10) + " KiB free now)"})
	}

	switch dec.action {
	case wifiDecisionAccept:
		checks = append(checks, upgradeCheck{Name: "swap", Status: "ok", Detail: pf.Variant.Current + " was replaced by " + pf.Variant.Target})
		return finish("done", "replaced "+pf.Variant.Current+" with "+pf.Variant.Target+"; Wi-Fi is up and offers BSS transition")
	case wifiDecisionRolledBack:
		checks = append(checks, upgradeCheck{Name: "rollback", Status: "warning", Detail: "the previous package was reinstalled from the staged files and Wi-Fi is up again"})
		why := "the swap failed"
		if dec.independent {
			why = "the read-back after the swap disagreed"
		}
		return finish("rolled_back", why+"; the previous "+pf.Variant.Current+" was restored automatically")
	case wifiDecisionNoChange:
		checks = append(checks, upgradeCheck{Name: "staged files", Status: "failed", Detail: "the staged files no longer matched their recorded hashes; the script stopped before changing anything"})
		return finish("failed", "Not changed: the staged files did not match their hashes")
	case wifiDecisionRollbackFailed, wifiDecisionUnknown:
		// Report the real final state, not the worst case: read the inventory once more. When the old
		// package is still installed and the new one is not, nothing is changed.
		if restored := wifiOldStillInstalled(ctx, open, pf, h.Inventory); restored {
			checks = append(checks, upgradeCheck{Name: "final state", Status: "ok", Detail: pf.Variant.Current + " is still installed and " + pf.Variant.Target + " is not"})
			return finish("rolled_back", "the swap did not complete, and the previous "+pf.Variant.Current+" is installed and the new package is not. Check that Wi-Fi works on the device")
		}
		if dec.action == wifiDecisionUnknown {
			keepStaged = true
			checks = append(checks, upgradeCheck{Name: "result", Status: "failed", Detail: "the final state of the swap could not be confirmed"})
			return finish("failed", "the outcome of the swap could not be confirmed; check the device. The staged files stay in "+wifiPkgDir+" until the device reboots.")
		}
		keepStaged = true
		checks = append(checks, upgradeCheck{Name: "rollback", Status: "failed", Detail: "the previous package could not be restored. The staged files stay in " + wifiPkgDir + " until the device reboots. Wired SSH access is not affected."})
		return finish("failed", "the swap and the automatic rollback both failed; Wi-Fi on this device may be down. Reinstall "+pf.Variant.Current+" from the staged files, or restore the device from its backup.")
	default:
		keepStaged = true
		checks = append(checks, upgradeCheck{Name: "result", Status: "failed", Detail: "the final state of the swap could not be confirmed"})
		return finish("failed", "the outcome of the swap could not be confirmed; check the device. The staged files stay in "+wifiPkgDir+" until the device reboots.")
	}
}

// wifiOldStillInstalled reads the device's package inventory and reports whether the previous
// Wi-Fi package is installed and the new one is not.
func wifiOldStillInstalled(ctx context.Context, open wifiOpener, pf wifiPreflight, store func(firmwareManifest, bool)) bool {
	s, err := open(ctx)
	if err != nil {
		return false
	}
	defer s.Close()
	inv := s.run(firmwareInventoryOperation)
	m, perr := parseFirmwareInventory(inv.Output)
	if inv.Status != "ok" || perr != nil {
		return false
	}
	if store != nil { // the store keeps every inventory a job reads (docs/device-data.md S4)
		store(m, true)
	}
	oldIn, newIn := false, false
	for _, p := range m.Packages {
		oldIn = oldIn || p.Name == pf.Variant.Current
		newIn = newIn || p.Name == pf.Variant.Target
	}
	return oldIn && !newIn
}

type wifiDecision struct {
	action      string
	checks      []upgradeCheck
	independent bool              // decided by OpenManage's own read-back, not by the script
	manifest    *firmwareManifest // what the read-back saw, nil when it read nothing
}

// decideWifiOutcome gathers OpenManage's own read-back after the script reports ok and
// applies wifiUpgradeDecision.
func decideWifiOutcome(ctx context.Context, open wifiOpener, status string, pf wifiPreflight) wifiDecision {
	v := wifiVerification{Baseline: pf.Baseline}
	var checks []upgradeCheck
	var manifest *firmwareManifest
	if status == "ok" {
		if s, err := open(ctx); err == nil {
			inv := s.run(firmwareInventoryOperation)
			m2, perr := parseFirmwareInventory(inv.Output)
			rb := s.run(wifiReadbackOperation)
			s.Close()
			if inv.Status == "ok" && perr == nil {
				read := m2
				manifest = &read
			}
			if inv.Status == "ok" && perr == nil && rb.Status == "ok" {
				v.Checked = true
				v.Wifi = parseWifiReadback(rb.Output)
				v.NewInstalled, v.OldRemoved = false, true
				for _, p := range m2.Packages {
					if p.Name == pf.Variant.Target {
						v.NewInstalled = true
					}
					if p.Name == pf.Variant.Current {
						v.OldRemoved = false
					}
				}
				checks = append(checks,
					checkOf("new package installed", v.NewInstalled, pf.Variant.Target+" is in the device inventory", pf.Variant.Target+" is not in the device inventory"),
					checkOf("old package removed", v.OldRemoved, pf.Variant.Current+" is gone from the device inventory", pf.Variant.Current+" is still in the device inventory"),
					checkOf("Wi-Fi read-back", wifiReadbackGood(v.Wifi, pf.Baseline, true),
						"Wi-Fi is up and every access point interface offers BSS transition", "Wi-Fi is not up as before, or an access point interface does not offer BSS transition"))
			}
		}
	}
	d := wifiDecision{action: wifiUpgradeDecision(status, v), checks: checks, manifest: manifest}
	d.independent = status == "ok" && d.action == wifiDecisionRollback
	return d
}

func checkOf(name string, ok bool, good, bad string) upgradeCheck {
	if ok {
		return upgradeCheck{Name: name, Status: "ok", Detail: good}
	}
	return upgradeCheck{Name: name, Status: "failed", Detail: bad}
}

// pollWifiSwap reads the detached script's status file with a fresh connection each
// time, so a dropped connection does not matter, until it reaches a final status or
// the deadline passes. It returns "" when no final status was seen.
func pollWifiSwap(ctx context.Context, open wifiOpener) string {
	deadline := time.Now().Add(wifiPkgJobTimeout)
	started := time.Now()
	for {
		if s, err := open(ctx); err == nil {
			r := s.run(wifiStatusOperation)
			s.Close()
			if r.Status == "ok" {
				if st := strings.TrimSpace(r.Output); wifiStatusKnown(st) {
					if wifiStatusTerminal(st) {
						return st
					}
				} else if st == "" && time.Since(started) > wifiSwapStartGrace {
					return ""
				}
			}
		}
		if time.Now().After(deadline) {
			return ""
		}
		select {
		case <-time.After(wifiSwapPoll):
		case <-ctx.Done():
			return ""
		}
	}
}

// wifiNoSpaceMessage is the plain text shown when free space is too low (PS3). Nothing was
// changed, and Simple mode never asks anything about it.
const wifiNoSpaceMessage = "Not enough free space on this device to update its Wi-Fi software, so it is not changed. Nothing was touched."

// wifiSpaceFailed reports whether a failed check is about free flash or temporary space.
func wifiSpaceFailed(checks []upgradeCheck) bool {
	for _, c := range checks {
		if c.Status == "failed" && strings.Contains(c.Name, "space") {
			return true
		}
	}
	return false
}

// wifiBaselineText says what the read-back found, so a refusal can be explained and checked.
func wifiBaselineText(b wifiReadback) string {
	if !b.OK {
		return "the Wi-Fi state could not be read"
	}
	return strconv.Itoa(b.Up) + " radio(s) up, " + strconv.Itoa(b.Hostapd) + " access point interface(s)"
}
