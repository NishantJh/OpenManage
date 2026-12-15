package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/regdb"
	"github.com/NishantJh/OpenManage/cmd/openmanage/regnotes"
)

// Radar rules for a country the device's regulatory database does not cover (dfs-global
// Layer 4, slice G4-lite). The kernel prints `DFS-UNSET` for such a country and refuses every
// DFS channel. When a reviewed, cited note in regnotes says which radar region the country
// follows, the admin may let OpenManage set that one byte in the device's own regulatory.db.
// OpenManage never picks a country, adds a band or raises power: the file is the device's own,
// re-parsed and compared rule by rule (regdb.Verify) before it is written. The original is kept
// and a device-side timer puts it back unless the server confirms after the health read.

const (
	regdbFile        = "/lib/firmware/regulatory.db"
	regdbOrigFile    = regdbFile + ".om-orig"
	regdbNewFile     = "/lib/firmware/.regulatory.db.om-new"
	regdbPendingFile = "/etc/om-regdb-pending"
	regdbRevertInit  = "/etc/init.d/om-regdb-revert"
	regdbRevertLink  = "/etc/rc.d/S14om-regdb-revert"
	regdbRevertAfter = 240 // seconds before the device puts the original back by itself
	regdbSizeCap     = 262144
	dfsIssueRepo     = "https://github.com/NishantJh/OpenManage"
)

var dfsRulesReadOperation = operation{
	Name: "dfs_rules_read", Label: "Radar rules read", Class: operationRead, Roles: rolesAdmin,
	Timeout: 30 * time.Second, OutputLimit: 32 * 1024, Audit: auditBestEffort,
	command: `echo "@@sha"; sha256sum ` + regdbFile + ` 2>/dev/null | cut -d' ' -f1; ` +
		`echo "@@orig"; [ -f ` + regdbOrigFile + ` ] && echo yes; ` +
		`echo "@@p7s"; [ -e ` + regdbFile + `.p7s ] && echo yes; ` +
		`echo "@@signed"; zcat /proc/config.gz 2>/dev/null | grep -c '^CONFIG_CFG80211_REQUIRE_SIGNED_REGDB=y'; ` +
		`echo "@@pending"; [ -e ` + regdbPendingFile + ` ] && echo yes; ` +
		`echo "@@ifaces"; iw dev 2>/dev/null | grep -c '^[[:space:]]*Interface '; ` +
		`echo "@@reg"; iw reg get 2>/dev/null | head -c 16384; true`,
}

var dfsRulesFetchOperation = operation{
	Name: "dfs_rules_fetch", Label: "Regulatory database copy", Class: operationRead, Roles: rolesAdmin,
	Timeout: 30 * time.Second, OutputLimit: regdbSizeCap, Audit: auditBestEffort,
	command: `cat ` + regdbFile,
}

// dfsRulesInstallOperation reads two header lines from stdin (the expected sha256 of the new
// file, then nothing else) followed by the new file's bytes. It never reads a path or a command
// from the caller. Order matters: the marker and the revert hook exist before the file is
// replaced, so a power cut at any point ends with the original back after boot or the timer.
var dfsRulesInstallOperation = operation{
	Name: "dfs_rules_install", Label: "Install radar rules", Class: operationWrite, Roles: rolesAdmin,
	Timeout: 60 * time.Second, OutputLimit: healthOutputLimit, Audit: auditBestEffort,
	command: `IFS= read -r want; cat > ` + regdbNewFile + `; ` +
		`got=$(sha256sum ` + regdbNewFile + ` | cut -d' ' -f1); ` +
		`if [ "$got" != "$want" ]; then rm -f ` + regdbNewFile + `; echo "hash mismatch"; exit 3; fi; ` +
		`if [ "$(wc -c < ` + regdbNewFile + `)" -gt ` + fmt.Sprint(regdbSizeCap) + ` ]; then rm -f ` + regdbNewFile + `; echo "too large"; exit 4; fi; ` +
		`[ -f ` + regdbFile + ` ] || { rm -f ` + regdbNewFile + `; echo "no database"; exit 5; }; ` +
		`cp ` + regdbFile + ` ` + regdbOrigFile + ` || exit 6; ` +
		`printf '%s\n' '#!/bin/sh /etc/rc.common' 'START=14' 'boot() {' ` +
		`'  [ -e ` + regdbPendingFile + ` ] || return 0' ` +
		`'  cp ` + regdbOrigFile + ` ` + regdbFile + `' ` +
		`'  rm -f ` + regdbPendingFile + ` ` + regdbRevertLink + ` ` + regdbRevertInit + `' '}' > ` + regdbRevertInit + `; ` +
		`chmod +x ` + regdbRevertInit + `; ` + regdbRevertInit + ` enable; ` +
		`echo pending > ` + regdbPendingFile + `; ` +
		`( sleep ` + fmt.Sprint(regdbRevertAfter) + `; if [ -e ` + regdbPendingFile + ` ]; then cp ` + regdbOrigFile + ` ` + regdbFile + `; iw reg reload; ` +
		`rm -f ` + regdbPendingFile + ` ` + regdbRevertLink + ` ` + regdbRevertInit + `; fi ) </dev/null >/dev/null 2>&1 & ` +
		`mv ` + regdbNewFile + ` ` + regdbFile + ` || exit 7; ` +
		`if iw reg reload >/dev/null 2>&1; then echo reloaded; else echo noreload; fi`,
}

// dfsRulesRestoreOperation puts the original file back, reloads, and removes the marker, the
// boot hook and the saved original. Used by Undo and by the server's own failed-health revert.
var dfsRulesRestoreOperation = operation{
	Name: "dfs_rules_restore", Label: "Restore regulatory database", Class: operationWrite, Roles: rolesAdmin,
	Timeout: 60 * time.Second, OutputLimit: healthOutputLimit, Audit: auditBestEffort,
	command: `[ -f ` + regdbOrigFile + ` ] || { echo "no saved original"; exit 6; }; ` +
		`cp ` + regdbOrigFile + ` ` + regdbNewFile + ` || exit 7; mv ` + regdbNewFile + ` ` + regdbFile + ` || exit 7; ` +
		`rm -f ` + regdbPendingFile + ` ` + regdbRevertLink + ` ` + regdbRevertInit + ` ` + regdbOrigFile + `; ` +
		`if iw reg reload >/dev/null 2>&1; then echo reloaded; else echo noreload; fi`,
}

// dfsRulesConfirmOperation cancels the device-side revert once the server's health read passed.
var dfsRulesConfirmOperation = operation{
	Name: "dfs_rules_confirm", Label: "Keep radar rules", Class: operationWrite, Roles: rolesAdmin,
	Timeout: 20 * time.Second, OutputLimit: healthOutputLimit, Audit: auditBestEffort,
	command: `rm -f ` + regdbPendingFile + ` ` + regdbRevertLink + ` ` + regdbRevertInit,
}

// dfsRulesView is what one device read says about its radar rules.
type dfsRulesView struct {
	Country    string
	Region     string // global block: ETSI, FCC, JP, UNSET, unknown
	PhysUnset  []string
	DBSHA      string
	HasOrig    bool
	HasP7S     bool
	SignedReq  bool
	Pending    bool
	Interfaces int
}

func sectionsOf(out string) map[string]string {
	secs := map[string]string{}
	var current string
	var b strings.Builder
	flush := func() {
		if len(current) > 0 {
			secs[current] = strings.TrimSpace(b.String())
		}
		b.Reset()
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "@@") {
			flush()
			current = strings.TrimSpace(line[2:])
			continue
		}
		b.WriteString(line + "\n")
	}
	flush()
	return secs
}

// parseDFSRulesView reads dfsRulesReadOperation output. Anything unreadable stays "unknown".
func parseDFSRulesView(out string) dfsRulesView {
	secs := sectionsOf(out)
	v := dfsRulesView{Region: "unknown", DBSHA: secs["sha"], HasOrig: secs["orig"] == "yes",
		HasP7S: secs["p7s"] == "yes", SignedReq: secs["signed"] != "" && secs["signed"] != "0",
		Pending: secs["pending"] == "yes"}
	fmt.Sscanf(secs["ifaces"], "%d", &v.Interfaces)
	if len(v.DBSHA) != 64 {
		v.DBSHA = ""
	}
	global := true
	phy := ""
	for _, line := range strings.Split(secs["reg"], "\n") {
		t := strings.TrimSpace(line)
		switch {
		case t == "global":
			global, phy = true, ""
		case acRegPhy.MatchString(t):
			global, phy = false, acRegPhy.FindStringSubmatch(t)[1]
		case acRegLine.MatchString(t):
			m := acRegLine.FindStringSubmatch(t)
			word := m[2]
			if word != "ETSI" && word != "FCC" && word != "JP" && word != "UNSET" {
				word = "unknown"
			}
			if global {
				v.Country, v.Region = m[1], word
			} else if m[1] == v.Country && word != "ETSI" && word != "FCC" && word != "JP" {
				v.PhysUnset = append(v.PhysUnset, "phy"+phy)
			}
		}
	}
	return v
}

// dfsRulesStatus values the UI keys on.
const (
	dfsRulesReady     = "ready"         // device already has a radar region
	dfsRulesAvailable = "fix_available" // reviewed note exists, fix can be applied
	dfsRulesApplied   = "applied"       // OpenManage's fix is in place; Undo available
	dfsRulesReset     = "reset"         // a firmware or package update replaced our file
	dfsRulesBlocked   = "blocked"       // fix exists but this device is not safe for it
	dfsRulesNoInfo    = "no_info"       // no reviewed note for this country
	dfsRulesNoCountry = "no_country"
	dfsRulesUnknown   = "unknown"
)

type dfsRulesNoteView struct {
	Rule         string `json:"rule"`
	RuleURL      string `json:"rule_url"`
	RegionSource string `json:"region_source"`
	TPC          string `json:"tpc"`
	Reviewed     string `json:"reviewed"`
}

type dfsRulesStatus struct {
	State     string            `json:"state"`
	Country   string            `json:"country"`
	Region    string            `json:"region"`
	Fix       string            `json:"fix_region,omitempty"`
	Reason    string            `json:"reason"`
	Note      *dfsRulesNoteView `json:"note,omitempty"`
	IssueURL  string            `json:"issue_url,omitempty"`
	PhysUnset []string          `json:"phys_unset,omitempty"`
}

// dfsIssueURL is a prefilled GitHub issue for a country OpenManage has no reviewed rule for.
// It carries only the country code and the radar word the device printed: nothing about the
// user, the network or the device. The reader sees and edits it on GitHub before sending.
func dfsIssueURL(country, region string) string {
	if country == "" || country == "00" {
		return ""
	}
	title := "DFS rules for " + country
	body := "Country: " + country + "\n" +
		"What the device reports (`iw reg get`): DFS-" + region + "\n\n" +
		"OpenManage cannot turn on DFS channels for this country because its regulatory database has no radar region for it.\n\n" +
		"Please fill in what you know:\n" +
		"- Which radar rules does this country follow (ETSI, FCC, JP, or other)?\n" +
		"- Link to the law or regulator page:\n" +
		"- Link to a wireless-regdb patch or discussion, if any:\n" +
		"- Anything else (TPC, power limits):\n"
	q := url.Values{}
	q.Set("title", title)
	q.Set("body", body)
	q.Set("labels", "dfs-region")
	return dfsIssueRepo + "/issues/new?" + q.Encode()
}

// dfsRulesFor judges one read without touching the device. blocked is a plain reason when the
// device must not take the fix ("" when it may).
func dfsRulesFor(v dfsRulesView, dbRegion string, blocked string) dfsRulesStatus {
	st := dfsRulesStatus{Country: v.Country, Region: v.Region, PhysUnset: v.PhysUnset}
	note, hasNote := regnotes.Verified(v.Country)
	if hasNote {
		st.Note = &dfsRulesNoteView{Rule: note.Rule, RuleURL: note.RuleURL, RegionSource: note.RegionSource, TPC: note.TPC, Reviewed: note.Reviewed}
		st.Fix = note.Region
	}
	switch {
	case v.Country == "" || v.Country == "00":
		st.State, st.Reason = dfsRulesNoCountry, "Set your country first. DFS channels need a country with radar rules."
	case v.Region == "unknown":
		st.State, st.Reason = dfsRulesUnknown, "OpenManage could not read this device's radar rules, so DFS channels cannot be used."
	case hasNote && v.HasOrig && dbRegion == note.Region && v.Region == note.Region:
		st.State, st.Reason = dfsRulesApplied, "OpenManage turned on radar rules for "+note.Name+" on this device. Undo puts the original file back."
	case hasNote && v.HasOrig && v.Region == "UNSET" && blocked == "":
		st.State, st.Reason = dfsRulesReset, "A device update replaced the radar rules. Turn them on again to use DFS channels."
	case v.Region != "UNSET":
		st.State = dfsRulesReady
	case !hasNote:
		st.State = dfsRulesNoInfo
		st.Reason = "This device's regulatory database has no radar rules for " + v.Country + ", and OpenManage has no reviewed rule for it yet. DFS channels stay off."
		st.IssueURL = dfsIssueURL(v.Country, v.Region)
	case blocked != "":
		st.State, st.Reason = dfsRulesBlocked, blocked
	default:
		st.State = dfsRulesAvailable
		st.Reason = "This device's regulatory database has no radar rules for " + note.Name + ". OpenManage can add them (" + note.Region + ") from the published rule. Country and power limits do not change."
	}
	return st
}

// dfsRulesBlockReason says why this device must not take the fix, or "". uplink is the message
// from the wireless config check ("" when every radio is a plain access point).
func dfsRulesBlockReason(v dfsRulesView, uplink string) string {
	switch {
	case v.HasP7S || v.SignedReq:
		return "This device checks a signature on its regulatory database, so OpenManage cannot change it."
	case v.Pending:
		return "A radar-rules change on this device is still waiting for confirmation."
	case uplink != "":
		return uplink
	}
	return ""
}

// dfsWifiUplinkMessage refuses a device with a Wi-Fi uplink or mesh link: a bad database could
// drop the radio that carries the device's only path before the revert timer fires.
func dfsWifiUplinkMessage(cfg uciConfig) string {
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" || cfg[path+".disabled"] == "1" {
			continue
		}
		if mode := cfg[path+".mode"]; mode != "" && mode != "ap" {
			return "This device also carries a " + mode + " Wi-Fi link (uplink or mesh). Changing radar rules there could cut it off, so OpenManage will not."
		}
	}
	return ""
}

type dfsRulesRequest struct {
	Action      string `json:"action"` // apply or undo
	ConfirmName string `json:"confirm_name"`
}

type dfsRulesResult struct {
	dfsRulesStatus
	Done    bool   `json:"done"`
	Message string `json:"message,omitempty"`
}

// readDFSRules runs the read, fetch and config checks. It returns the view, the device's
// current database bytes (nil when unreadable) and the judged status.
func (a *app) readDFSRules(ctx context.Context, deviceID string, session *deviceSession) (dfsRulesView, []byte, dfsRulesStatus) {
	res := session.run(dfsRulesReadOperation)
	if res.Status != "ok" {
		v := dfsRulesView{Region: "unknown"}
		return v, nil, dfsRulesFor(v, "", "")
	}
	v := parseDFSRulesView(res.Output)
	raw, fr := session.runBinary(dfsRulesFetchOperation)
	if fr.Status != "ok" {
		raw = nil
	}
	uplink := ""
	if cr := session.run(settingsExportOperation); cr.Status == "ok" {
		a.ingestLiveExport(ctx, ingestSourceRefresh, deviceID, "", false, cr.Output)
		if cfg, err := parseUCIExport(cr.Output); err == nil {
			uplink = dfsWifiUplinkMessage(cfg)
		}
	} else {
		uplink = "OpenManage could not read this device's Wi-Fi settings, so it will not change its radar rules."
	}
	return v, raw, dfsRulesFor(v, regdb.Region(raw, v.Country), dfsRulesBlockReason(v, uplink))
}

func (a *app) deviceDFSRulesStatus(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "read_dfs_rules") {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not read the device over SSH")
		return
	}
	defer session.Close()
	_, _, st := a.readDFSRules(ctx, deviceID, session)
	writeJSON(w, http.StatusOK, st)
}

func (a *app) deviceDFSRulesApply(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "apply_dfs_rules") {
		return
	}
	var in dfsRulesRequest
	if err := decodeJSONBody(w, r, deviceBodyLimit, &in); err != nil || (in.Action != "apply" && in.Action != "undo") {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if in.ConfirmName != target.Name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm")
		return
	}
	releaseOp, claimed := a.claimOpsOrReply(w, r, "dfs_rules", deviceID)
	if !claimed {
		return
	}
	defer releaseOp()
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not connect to the device over SSH")
		return
	}
	defer session.Close()
	v, raw, st := a.readDFSRules(ctx, deviceID, session)
	var fixed []byte
	switch in.Action {
	case "apply":
		if st.State != dfsRulesAvailable && st.State != dfsRulesReset {
			writeError(w, http.StatusConflict, "radar rules cannot be turned on here: "+st.Reason)
			return
		}
		note, _ := regnotes.Verified(v.Country)
		region, _ := regdb.RegionByte(note.Region)
		if raw == nil {
			writeError(w, http.StatusBadGateway, "could not read the device's regulatory database")
			return
		}
		fixed, err = regdb.Patch(raw, v.Country, region)
		if err != nil {
			writeError(w, http.StatusConflict, "this device's regulatory database cannot take the change: "+err.Error())
			return
		}
	case "undo":
		if !v.HasOrig {
			writeError(w, http.StatusConflict, "OpenManage has no saved original on this device")
			return
		}
	}
	if !a.recordDFSRules(ctx, user.ID, deviceID, target.Name, in.Action, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	var out dfsRulesResult
	if in.Action == "apply" {
		out = a.runDFSRulesApply(session, v, fixed)
	} else {
		out = a.runDFSRulesUndo(session, v)
	}
	outcome := "success"
	if !out.Done {
		outcome = "failed"
	}
	if !a.recordDFSRules(ctx, user.ID, deviceID, target.Name, in.Action, outcome, out.Message) {
		log.Printf("dfs rules outcome audit failed: %s", in.Action)
	}
	status := http.StatusOK
	if !out.Done {
		status = http.StatusBadGateway
	} else if out.Region != "" {
		// The Channels card reads the stored region of the last channel check. Refresh it now so
		// it does not keep saying "DFS is not available" until the next hourly check.
		a.storeDFSRegion(ctx, deviceID, out.Region)
	}
	writeJSON(w, status, out)
}

// runDFSRulesApply installs, reloads, reads back and either confirms or restores.
func (a *app) runDFSRulesApply(session *deviceSession, before dfsRulesView, fixed []byte) dfsRulesResult {
	sum := sha256Hex(fixed)
	stdin := append([]byte(sum+"\n"), fixed...)
	if res := session.runWriteRaw(dfsRulesInstallOperation, stdin); res.Status != "ok" {
		// The install script restores nothing when it fails before the swap; make sure.
		_ = session.runWriteFixed(dfsRulesRestoreOperation)
		return dfsRulesResult{Message: "the device did not take the new file; nothing was changed"}
	}
	time.Sleep(3 * time.Second) // let cfg80211 reload the database
	res := session.run(dfsRulesReadOperation)
	after := parseDFSRulesView(res.Output)
	ok := res.Status == "ok" && after.Country == before.Country && after.Region != "UNSET" && after.Region != "unknown" &&
		after.Interfaces >= before.Interfaces
	if !ok {
		restore := session.runWriteFixed(dfsRulesRestoreOperation)
		msg := "the device did not report the new radar rules after reloading, so the original file was put back"
		if restore.Status != "ok" {
			msg += " (restore reported an error; the device puts it back by itself within " + fmt.Sprint(regdbRevertAfter/60) + " minutes)"
		}
		return dfsRulesResult{Message: msg}
	}
	if c := session.runWriteFixed(dfsRulesConfirmOperation); c.Status != "ok" {
		return dfsRulesResult{Message: "the rules loaded but OpenManage could not cancel the safety timer; the original returns in about " + fmt.Sprint(regdbRevertAfter/60) + " minutes"}
	}
	st := dfsRulesFor(after, after.Region, "")
	st.State = dfsRulesApplied
	st.PhysUnset = after.PhysUnset
	msg := "Radar rules are on for " + after.Country + " (" + after.Region + ")."
	if len(after.PhysUnset) > 0 {
		msg += " " + strings.Join(after.PhysUnset, ", ") + " still reports no radar rules, so DFS may not work on that radio."
	}
	return dfsRulesResult{dfsRulesStatus: st, Done: true, Message: msg}
}

func (a *app) runDFSRulesUndo(session *deviceSession, before dfsRulesView) dfsRulesResult {
	if res := session.runWriteFixed(dfsRulesRestoreOperation); res.Status != "ok" {
		return dfsRulesResult{Message: "the original file could not be restored: " + res.Error}
	}
	time.Sleep(3 * time.Second)
	res := session.run(dfsRulesReadOperation)
	after := parseDFSRulesView(res.Output)
	msg := "The original regulatory database is back."
	if after.Region != "UNSET" {
		msg += " The device still reports " + after.Region + " until it reloads; restart Wi-Fi or reboot it if DFS channels stay on."
	}
	return dfsRulesResult{dfsRulesStatus: dfsRulesFor(after, "", ""), Done: true, Message: msg}
}

func (a *app) recordDFSRules(ctx context.Context, userID, deviceID, deviceName, action, outcome, reason string) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return false
	}
	defer tx.Rollback(ctx)
	if err = insertAuditEvent(ctx, tx, userID, "device.wifi.dfs_rules."+action, "device", deviceID,
		map[string]string{"device_name": deviceName, "outcome": outcome, "reason": reason}); err != nil {
		return false
	}
	return tx.Commit(ctx) == nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// dfsRadioFix is the stored-data view for the Channels card, with no device read: "available"
// when a reviewed note could fix a radio whose country has no radar region, "none" (with the
// prefilled issue link) when no note exists, "" when the radio needs nothing.
func dfsRadioFix(country, region string) (fix, issueURL string) {
	if region != "UNSET" || country == "" || country == "00" {
		return "", ""
	}
	if _, ok := regnotes.Verified(country); ok {
		return "available", ""
	}
	return "none", dfsIssueURL(country, region)
}

// storeDFSRegion records the radar region the device reported after a rules change, for every
// radio of that device, so the stored view matches the device without waiting for a check.
func (a *app) storeDFSRegion(ctx context.Context, deviceID, region string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if _, err := a.db.Exec(ctx, `UPDATE wifi_channel_state SET dfs_region=$2 WHERE device_id=$1`, deviceID, region); err != nil {
		log.Printf("dfs region store failed: %v", err)
	}
}
