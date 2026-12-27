package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Shared guest network (E5, docs/guest-wi-fi.md design notes, decided 2026-11-17). A guest
// SSID on the home network: no VLAN, no zone, no new subnet, with Wi-Fi client isolation on.
// Guests share the home network, and the page says so plainly. The SSID's UCI network is lan,
// so it is labelled guest by a user fact (kind guest_network, key "<device id>|<section>");
// the QR, the temporary pass keys and later bot commands read that label.
//
// Section 3 workflow per device: baseline snapshot, live re-check, staged `uci add` of one
// wifi-iface per radio, apply with the 60 second rollback, fresh-session read-back, confirm,
// follow-up snapshot, audit, undo by deleting the sections. Devices apply one at a time,
// access points before the router, and the first failure stops the run. The passphrase is
// sealed in shared_wifi_secrets under guest-network:<run id>; it never reaches a run row,
// the audit log or a change record.

const (
	guestNetworkFact         = "guest_network"
	guestSectionPrefix       = "om_guest_"
	guestNetworkSecretPrefix = "guest-network:"
	guestSSIDMaxBytes        = 32
	guestPassMin             = 8
	guestPassMax             = 63
	guestNetworkApplyTimeout = 8 * time.Minute
)

func guestSectionName(radio string) string { return guestSectionPrefix + radio }

func guestNetworkFactKey(deviceID, section string) string { return deviceID + "|" + section }

func guestNetworkSecretKey(runID int64) string {
	return guestNetworkSecretPrefix + strconv.FormatInt(runID, 10)
}

func guestNetworkAAD(profileKey string) string { return "openmanage:guest-network:" + profileKey }

// guestNetworkSecret reads the sealed passphrase of a run.
func (a *app) guestNetworkSecret(ctx context.Context, runID int64) (string, error) {
	key, err := encryptionKey()
	if err != nil {
		return "", err
	}
	profileKey := guestNetworkSecretKey(runID)
	var sealed []byte
	if err := a.db.QueryRow(ctx, `SELECT ciphertext FROM shared_wifi_secrets WHERE profile_key=$1`, profileKey).Scan(&sealed); err != nil {
		return "", errors.New("the guest passphrase could not be read")
	}
	pass, err := openSecret(key, sealed, guestNetworkAAD(profileKey))
	if err != nil {
		return "", errors.New("the guest passphrase could not be read")
	}
	return string(pass), nil
}

type guestRadioPlan struct {
	Band    string `json:"band"` // 2g, 5g, 6g
	Radio   string `json:"radio"`
	Section string `json:"section"`
}

type guestDevicePlan struct {
	DeviceID   string           `json:"device_id"`
	DeviceName string           `json:"device_name"`
	Role       string           `json:"role"`
	Status     string           `json:"status"` // ready, skipped, applied, failed
	Reason     string           `json:"reason,omitempty"`
	Detail     string           `json:"detail,omitempty"`
	Radios     []guestRadioPlan `json:"radios"`
	// OffAir names the bands where a live guest network was not broadcasting at the last read.
	OffAir []string `json:"off_air,omitempty"`
}

type guestNetworkRun struct {
	ID          int64             `json:"id"`
	Status      string            `json:"status"`
	SSID        string            `json:"ssid"`
	Entries     []guestDevicePlan `json:"entries"`
	Detail      string            `json:"detail,omitempty"`
	Summary     string            `json:"summary,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	StartedAt   *time.Time        `json:"started_at,omitempty"`
	FinishedAt  *time.Time        `json:"finished_at,omitempty"`
	Undone      bool              `json:"undone"`
	CanUndo     bool              `json:"can_undo"`
	UndoBlocked string            `json:"undo_blocked_reason,omitempty"`
	Disruptive  bool              `json:"disruptive"`
}

const guestNetworkRunColumns = `id, status, ssid, entries, detail, created_at, started_at, finished_at, undone`

func guestSummary(entries []guestDevicePlan) string {
	ready, skipped, applied := 0, 0, 0
	for _, e := range entries {
		switch e.Status {
		case "applied":
			applied++
		case "ready":
			ready++
		case "skipped":
			skipped++
		}
	}
	if len(entries) == 0 {
		return ""
	}
	if applied > 0 {
		return "On " + plural(applied, "device", "devices")
	}
	return plural(ready, "device changes", "devices change") + ", " + plural(skipped, "already matches", "already match")
}

func scanGuestNetworkRun(row pgx.Row, out *guestNetworkRun) error {
	var entries []byte
	if err := row.Scan(&out.ID, &out.Status, &out.SSID, &entries, &out.Detail, &out.CreatedAt, &out.StartedAt, &out.FinishedAt, &out.Undone); err != nil {
		return err
	}
	if err := json.Unmarshal(entries, &out.Entries); err != nil {
		return err
	}
	out.Summary = guestSummary(out.Entries)
	out.Disruptive = true // creating or removing an SSID reloads the radios on every device
	return nil
}

type guestDeviceInput struct {
	ID, Name, Role string
	Cfg            uciConfig
	HasSnapshot    bool
}

// validateGuestSSID accepts 1-32 bytes with no control characters.
func validateGuestSSID(ssid string) string {
	if ssid == "" {
		return "the network name cannot be empty"
	}
	if len(ssid) > guestSSIDMaxBytes {
		return "the network name is longer than 32 characters"
	}
	for _, r := range ssid {
		if r < 0x20 || r == 0x7f {
			return "the network name has a character that cannot be used"
		}
	}
	return ""
}

// validateGuestPassphrase accepts 8-63 printable characters.
func validateGuestPassphrase(p string) string {
	if len(p) < guestPassMin || len(p) > guestPassMax {
		return "the passphrase must be 8 to 63 characters"
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return "the passphrase has a character that cannot be used"
		}
	}
	return ""
}

// guestRadios lists the enabled radios a guest network can go on, lowest band first.
func guestRadios(cfg uciConfig) []guestRadioPlan {
	order := map[string]int{"2g": 0, "5g": 1, "6g": 2}
	type radioWithRank struct {
		plan guestRadioPlan
		rank int
	}
	var ranked []radioWithRank
	for path, typ := range cfg {
		if typ != "wifi-device" || !strings.HasPrefix(path, "wireless.") || strings.Count(path, ".") != 1 {
			continue
		}
		if cfg[path+".disabled"] == "1" {
			continue
		}
		band := radioBand(cfg, path)
		rank, ok := order[band]
		if !ok {
			continue
		}
		ranked = append(ranked, radioWithRank{
			plan: guestRadioPlan{Band: band, Radio: strings.TrimPrefix(path, "wireless."), Section: guestSectionName(strings.TrimPrefix(path, "wireless."))},
			rank: rank,
		})
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].rank < ranked[j].rank })
	out := make([]guestRadioPlan, 0, len(ranked))
	for _, r := range ranked {
		out = append(out, r.plan)
	}
	return out
}

// planGuestNetwork is the pure planner: which device gets which new sections. A device that
// cannot take the network is skipped with a reason, not failed; a run fails at apply time.
func planGuestNetwork(devices []guestDeviceInput, ssid string) []guestDevicePlan {
	out := make([]guestDevicePlan, 0, len(devices))
	for _, d := range devices {
		plan := guestDevicePlan{DeviceID: d.ID, DeviceName: d.Name, Role: d.Role, Status: "ready"}
		switch {
		case !d.HasSnapshot:
			plan.Status, plan.Reason = "skipped", "it has no stored configuration snapshot yet; read the device first"
		default:
			radios := guestRadios(d.Cfg)
			if len(radios) == 0 {
				plan.Status, plan.Reason = "skipped", "it has no Wi-Fi radios to put the guest network on"
				break
			}
			for path, typ := range d.Cfg {
				if typ != "wifi-iface" || !strings.HasPrefix(path, "wireless.") || strings.Count(path, ".") != 1 {
					continue
				}
				if d.Cfg[path+".ssid"] == ssid {
					plan.Status, plan.Reason = "skipped", "it already has a network named "+ssid
					break
				}
			}
			if plan.Status == "ready" {
				for _, r := range radios {
					if d.Cfg["wireless."+r.Section] != "" {
						plan.Status, plan.Reason = "skipped", "its configuration already has a section named "+r.Section
						break
					}
				}
			}
			if plan.Status == "ready" {
				plan.Radios = radios
			}
		}
		out = append(out, plan)
	}
	return out
}

// sortGuestDevices puts access points before the router, keeping the caller's order within
// each group, so a failure leaves the router's own radios working last.
func sortGuestDevices(entries []guestDevicePlan) {
	sort.SliceStable(entries, func(i, j int) bool {
		ri, rj := entries[i].Role == "router", entries[j].Role == "router"
		return !ri && rj
	})
}

// guestNetworkStage stages one wifi-iface per radio. The passphrase travels as a parameter
// value on stdin, never inside a command.
func guestNetworkStage(session *deviceSession, rpcID, ssid, passphrase string, radios []guestRadioPlan) string {
	for _, r := range radios {
		params := map[string]any{
			"ubus_rpc_session": rpcID,
			"config":           "wireless",
			"type":             "wifi-iface",
			"name":             r.Section,
			"values": map[string]string{
				"device":     r.Radio,
				"mode":       "ap",
				"network":    "lan",
				"ssid":       ssid,
				"encryption": "psk2",
				"key":        passphrase,
				"isolate":    "1",
				"ieee80211w": "1",
			},
		}
		if res := session.runWrite(opUCIAdd, params); res.Status != "ok" {
			return "the device refused the new " + bandLabel(r.Band) + " section; nothing was applied"
		}
	}
	return ""
}

func bandLabel(band string) string {
	switch band {
	case "2g":
		return "2.4 GHz"
	case "5g":
		return "5 GHz"
	case "6g":
		return "6 GHz"
	}
	return band
}

// guestReadBackMatches reads every new section over the fresh session and checks the SSID,
// the lan network and client isolation.
func guestReadBackMatches(verify *deviceSession, ssid string, radios []guestRadioPlan) bool {
	for _, r := range radios {
		res := verify.runWrite(opUCIGet, map[string]string{"config": "wireless", "section": r.Section})
		if res.Status != "ok" {
			return false
		}
		if !guestValuesMatch(res.Output, ssid) {
			return false
		}
	}
	return true
}

// guestValuesMatch checks one `ubus call uci get` answer. The values also carry metadata such as
// ".anonymous": false, so they decode as raw JSON and only the three string options are compared.
func guestValuesMatch(output, ssid string) bool {
	var out struct {
		Values map[string]json.RawMessage `json:"values"`
	}
	if json.Unmarshal([]byte(output), &out) != nil {
		return false
	}
	str := func(k string) string {
		var v string
		if json.Unmarshal(out.Values[k], &v) != nil {
			return ""
		}
		return v
	}
	return str("ssid") == ssid && str("network") == "lan" && str("isolate") == "1"
}

// guestNotBroadcasting returns why the new guest network is not on the air on every planned
// radio, or "". A radio still in its radar check (DFS) counts: it starts by itself.
func guestNotBroadcasting(h applyHealth, ssid string, radios []guestRadioPlan) string {
	var off []string
	for _, r := range radios {
		iface := h.SectionIface[r.Section]
		if st := h.HostapdState["hostapd."+iface]; st != "ENABLED" && !inRadarCheck(h, r.Radio) {
			off = append(off, bandLabel(r.Band))
		}
	}
	if len(off) == 0 {
		return ""
	}
	return ssid + " did not start broadcasting on " + strings.Join(off, " and ")
}

// inRadarCheck says whether any interface of the radio is in the DFS channel availability
// check. The other networks on that radio get no hostapd object until it ends.
func inRadarCheck(h applyHealth, radio string) bool {
	for _, iface := range h.RadioIfaces[radio] {
		if h.HostapdState["hostapd."+iface] == "DFS" {
			return true
		}
	}
	return false
}

// guestSectionPresent: a missing section answers `ubus call uci get` with exit 0 and no values,
// so only a non-empty values object means the section exists.
func guestSectionPresent(output string) bool {
	var out struct {
		Values map[string]json.RawMessage `json:"values"`
	}
	return json.Unmarshal([]byte(output), &out) == nil && len(out.Values) > 0
}

// guestSectionsGone is the undo read-back: every section must be missing.
func guestSectionsGone(verify *deviceSession, radios []guestRadioPlan) bool {
	for _, r := range radios {
		res := verify.runWrite(opUCIGet, map[string]string{"config": "wireless", "section": r.Section})
		if res.Status == "ok" && guestSectionPresent(res.Output) {
			return false
		}
	}
	return true
}

// guestPlanStillFresh re-checks the plan against the live configuration read at apply time:
// every radio must still exist and no section or SSID may have appeared.
func guestPlanStillFresh(cfg uciConfig, ssid string, radios []guestRadioPlan) string {
	for _, r := range radios {
		if cfg["wireless."+r.Radio] != "wifi-device" {
			return "the radio " + r.Radio + " is no longer in the device's configuration; preview again"
		}
		if cfg["wireless."+r.Section] != "" {
			return "the section " + r.Section + " already exists on the device; preview again"
		}
	}
	for path, typ := range cfg {
		if typ == "wifi-iface" && strings.HasPrefix(path, "wireless.") && strings.Count(path, ".") == 1 && cfg[path+".ssid"] == ssid {
			return "the network name " + ssid + " is already used on the device; preview again"
		}
	}
	return ""
}

type guestNetworkDeps struct {
	open     func() (*deviceSession, error)
	snapshot func(final bool) string
}

// guestNetworkDepsFor builds the device-side effects of a run. Tests replace them through
// app.guestNetworkDeps; the real ones open a verified SSH session and take snapshots.
func (a *app) guestNetworkDepsFor(ctx context.Context, deviceID, userID string) (guestNetworkDeps, string) {
	if a.guestNetworkDeps != nil {
		return a.guestNetworkDeps(ctx, deviceID), ""
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		_, msg := targetError(err)
		return guestNetworkDeps{}, msg
	}
	return guestNetworkDeps{
		open: func() (*deviceSession, error) { return openDeviceSession(ctx, target, changeStepTimeout) },
		snapshot: func(final bool) string {
			if _, fail := a.captureSnapshot(ctx, deviceID, userID, final); fail != nil {
				return fail.msg
			}
			return ""
		},
	}, ""
}

type guestNetworkRequest struct {
	SSID        string   `json:"ssid"`
	Passphrase  string   `json:"passphrase"`
	DeviceIDs   []string `json:"device_ids"`
	Acknowledge bool     `json:"acknowledge_disruption"`
}

func (a *app) previewGuestNetwork(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_guest_network") {
		return
	}
	var in guestNetworkRequest
	if err := decodeJSONBody(w, r, configBatchBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid shared guest network request")
		return
	}
	if msg := validateGuestSSID(in.SSID); msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	if msg := validateGuestPassphrase(in.Passphrase); msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	if len(in.DeviceIDs) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "pick at least one device")
		return
	}
	if len(in.DeviceIDs) > 50 {
		writeError(w, http.StatusUnprocessableEntity, "at most 50 devices at a time")
		return
	}
	seen := map[string]bool{}
	for _, id := range in.DeviceIDs {
		if !validUUID(id) {
			writeError(w, http.StatusBadRequest, "invalid device ID")
			return
		}
		if seen[id] {
			writeError(w, http.StatusBadRequest, "a device appears twice in the list")
			return
		}
		seen[id] = true
	}
	if _, msg, code := a.guestNetworkInEffect(r.Context()); code != 0 {
		writeError(w, code, msg)
		return
	}
	devices, missing := a.guestDeviceInputs(r.Context(), in.DeviceIDs)
	if missing != "" {
		writeError(w, http.StatusBadRequest, "unknown device in the list: "+missing)
		return
	}
	entries := planGuestNetwork(devices, in.SSID)
	sortGuestDevices(entries)
	ready := 0
	for _, e := range entries {
		if e.Status == "ready" {
			ready++
		}
	}
	if ready == 0 {
		writeError(w, http.StatusUnprocessableEntity, "none of the devices can take the guest network")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "shared guest networks are disabled: server encryption key is not configured")
		return
	}
	run, err := a.storeGuestNetworkPreview(r.Context(), key, user.ID, in.SSID, entries, in.Passphrase)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not store the preview")
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (a *app) storeGuestNetworkPreview(ctx context.Context, key []byte, userID, ssid string, entries []guestDevicePlan, passphrase string) (guestNetworkRun, error) {
	var run guestNetworkRun
	entriesJSON, err := json.Marshal(entries)
	if err != nil {
		return run, err
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return run, err
	}
	defer tx.Rollback(ctx)
	var storedEntries []byte
	if err = tx.QueryRow(ctx, `INSERT INTO guest_network_runs (status, ssid, entries, created_by)
		VALUES('previewed',$1,$2,NULLIF($3,'')::uuid) RETURNING `+guestNetworkRunColumns,
		ssid, entriesJSON, userID).Scan(&run.ID, &run.Status, &run.SSID, &storedEntries, &run.Detail, &run.CreatedAt, &run.StartedAt, &run.FinishedAt, &run.Undone); err != nil {
		return run, err
	}
	if err = json.Unmarshal(storedEntries, &run.Entries); err != nil {
		return run, err
	}
	profileKey := guestNetworkSecretKey(run.ID)
	sealed, serr := sealSecret(key, []byte(passphrase), guestNetworkAAD(profileKey))
	if serr == nil {
		_, serr = tx.Exec(ctx, `INSERT INTO shared_wifi_secrets (profile_key,ciphertext) VALUES($1,$2)
			ON CONFLICT (profile_key) DO UPDATE SET ciphertext=EXCLUDED.ciphertext`, profileKey, sealed)
	}
	if serr == nil {
		radios := 0
		for _, e := range run.Entries {
			radios += len(e.Radios)
		}
		serr = insertAuditEvent(ctx, tx, userID, "guest_network.preview", "guest_network", run.SSID, map[string]any{
			"run_id": run.ID, "devices": len(run.Entries), "radios": radios,
		})
	}
	if serr != nil {
		return run, serr
	}
	if serr = tx.Commit(ctx); serr != nil {
		return run, serr
	}
	run.Summary = guestSummary(run.Entries)
	run.Disruptive = true
	return run, nil
}

func (a *app) guestDeviceInputs(ctx context.Context, ids []string) ([]guestDeviceInput, string) {
	rows, err := a.db.Query(ctx, `SELECT id::text, name, role FROM devices WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, ""
	}
	defer rows.Close()
	found := map[string]guestDeviceInput{}
	for rows.Next() {
		var d guestDeviceInput
		if err := rows.Scan(&d.ID, &d.Name, &d.Role); err != nil {
			return nil, ""
		}
		found[d.ID] = d
	}
	if err := rows.Err(); err != nil {
		return nil, ""
	}
	for _, id := range ids {
		if _, ok := found[id]; !ok {
			return nil, id
		}
	}
	out := make([]guestDeviceInput, 0, len(ids))
	for _, id := range ids {
		d := found[id]
		cfg, _, has, err := a.latestSnapshotConfig(ctx, id)
		if err == nil && has {
			d.Cfg, d.HasSnapshot = cfg, true
		}
		out = append(out, d)
	}
	return out, ""
}

// guestNetworkInEffect reports the run whose guest network is live, if any. One shared guest
// network at a time: remove it before making another.
func (a *app) guestNetworkInEffect(ctx context.Context) (guestNetworkRun, string, int) {
	var run guestNetworkRun
	err := a.db.QueryRow(ctx, `SELECT `+guestNetworkRunColumns+` FROM guest_network_runs
		WHERE status IN ('applied','partial') AND NOT undone ORDER BY id DESC LIMIT 1`).
		Scan(&run.ID, &run.Status, &run.SSID, new([]byte), &run.Detail, &run.CreatedAt, &run.StartedAt, &run.FinishedAt, &run.Undone)
	if errors.Is(err, pgx.ErrNoRows) {
		return run, "", 0
	}
	if err != nil {
		return run, "could not read the shared guest network history", http.StatusInternalServerError
	}
	return run, "remove the shared guest network " + run.SSID + " first", http.StatusConflict
}

func (a *app) applyGuestNetwork(w http.ResponseWriter, r *http.Request) {
	runID, ok := pathInt64(r, "run")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid run ID")
		return
	}
	if !require(w, r, "apply_guest_network") {
		return
	}
	var in guestNetworkRequest
	if err := decodeJSONBody(w, r, changeBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid shared guest network request")
		return
	}
	if !in.Acknowledge {
		writeErrorCode(w, http.StatusConflict, "guest_disruption",
			"the Wi-Fi radios reload on every device; acknowledge it to continue")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	run, status, msg := a.claimGuestNetworkRun(ctx, runID, user.ID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	applyCtx, cancel := detachedApplyContext(ctx)
	defer cancel()
	passphrase, perr := a.guestNetworkSecret(applyCtx, run.ID)
	job := a.startGuestJob(applyCtx, "guest_apply", run.Entries, "ready")
	defer job.finish()
	for i := range run.Entries {
		if run.Entries[i].Status != "ready" {
			continue
		}
		if perr != nil {
			run.Entries[i].Status, run.Entries[i].Detail = "failed", "the guest passphrase could not be read"
			break
		}
		job.step(run.Entries[i].DeviceID, "Creating the guest network")
		outcome, detail := a.runGuestOnDevice(applyCtx, run.SSID, passphrase, &run.Entries[i], user.ID)
		run.Entries[i].Detail = detail
		if outcome == "applied" {
			run.Entries[i].Status = "applied"
			job.done(run.Entries[i].DeviceID, "ok", "")
			continue
		}
		job.done(run.Entries[i].DeviceID, "failed", detail)
		run.Entries[i].Status = "failed"
		break
	}
	run.Status, run.Detail = guestRunOutcome(run.Entries)
	if err := a.finishGuestNetworkRun(ctx, run, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "the run finished as "+run.Status+" but could not be recorded")
		return
	}
	a.invalidateNetworkState()
	writeJSON(w, http.StatusOK, run)
}

// guestRunOutcome names the run's final status from its entries.
func guestRunOutcome(entries []guestDevicePlan) (string, string) {
	applied := 0
	for _, e := range entries {
		if e.Status == "applied" {
			applied++
		}
	}
	for _, e := range entries {
		if e.Status == "failed" {
			if applied == 0 {
				return "failed", e.DeviceName + ": " + e.Detail
			}
			return "partial", e.DeviceName + ": " + e.Detail
		}
	}
	if applied == 0 {
		return "failed", "no device was ready; preview the network again"
	}
	ready := 0
	for _, e := range entries {
		if e.Status == "ready" || e.Status == "applied" {
			ready++
		}
	}
	if applied < ready {
		return "partial", "stopped before every device was done"
	}
	return "applied", ""
}

// claimGuestNetworkRun moves a preview to applying. The status transition alone keeps two
// applies from racing; the in-effect check keeps a second network from being made.
func (a *app) claimGuestNetworkRun(ctx context.Context, runID int64, userID string) (guestNetworkRun, int, string) {
	var run guestNetworkRun
	if _, msg, code := a.guestNetworkInEffect(ctx); code != 0 {
		return run, code, msg
	}
	var entries []byte
	err := a.db.QueryRow(ctx, `UPDATE guest_network_runs SET status='applying', started_at=NOW(), applied_by=NULLIF($2,'')::uuid
		WHERE id=$1 AND status='previewed' RETURNING `+guestNetworkRunColumns, runID, userID).
		Scan(&run.ID, &run.Status, &run.SSID, &entries, &run.Detail, &run.CreatedAt, &run.StartedAt, &run.FinishedAt, &run.Undone)
	if errors.Is(err, pgx.ErrNoRows) {
		return run, http.StatusConflict, "this preview was already used or has expired; preview the network again"
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return run, http.StatusConflict, "another guest network change is already running"
		}
		return run, http.StatusInternalServerError, "could not start the run"
	}
	if err := json.Unmarshal(entries, &run.Entries); err != nil {
		return run, http.StatusInternalServerError, "could not read the run"
	}
	run.Summary = guestSummary(run.Entries)
	run.Disruptive = true
	return run, 0, ""
}

// runGuestOnDevice performs one device's part of the run: baseline snapshot, live re-check,
// staged sections, apply with rollback, fresh read-back, confirm, follow-up snapshot, then
// the guest label facts and the device audit event.
func (a *app) runGuestOnDevice(ctx context.Context, ssid, passphrase string, entry *guestDevicePlan, userID string) (string, string) {
	release, busy, err := claimDirectOp(ctx, a.db, entry.DeviceID, "guest_network")
	if err != nil {
		return "failed", "could not lock the device"
	}
	if busy != "" {
		return "failed", "the device is busy (" + busy + "); nothing was changed"
	}
	defer release()
	deps, msg := a.guestNetworkDepsFor(ctx, entry.DeviceID, userID)
	if msg != "" {
		return "failed", msg
	}
	if msg := deps.snapshot(false); msg != "" {
		return "failed", "could not take a baseline snapshot: " + msg
	}
	session, err := deps.open()
	if err != nil {
		return "failed", "could not open a verified SSH session to the device"
	}
	defer session.Close()
	live, text, err := exportDeviceConfigText(session)
	if err != nil {
		return "failed", "could not read the device's current configuration"
	}
	a.ingestLiveExport(ctx, ingestSourceRefresh, entry.DeviceID, "", false, text)
	if why := guestPlanStillFresh(live, ssid, entry.Radios); why != "" {
		return "failed", why
	}
	status, detail := runStagedApply(stagedApplySpec{
		Session:      session,
		Grants:       [][]string{{"wireless", "read"}, {"wireless", "write"}},
		Touched:      []string{"wireless"},
		GrantFailMsg: "could not grant access to the Wi-Fi settings; nothing was applied",
		Open:         deps.open,
		Stage:        func(rpcID string) string { return guestNetworkStage(session, rpcID, ssid, passphrase, entry.Radios) },
		Require:      func(after applyHealth) string { return guestNotBroadcasting(after, ssid, entry.Radios) },
		Verify: func(verify *deviceSession, _ time.Time) string {
			if !guestReadBackMatches(verify, ssid, entry.Radios) {
				return "the new guest network did not read back"
			}
			return ""
		},
	})
	if status != "applied" {
		return status, detail
	}
	if msg := deps.snapshot(true); msg != "" {
		detail += "; the follow-up snapshot failed, so the next snapshot will show this change as drift"
	}
	if err := a.setGuestLabels(ctx, entry, userID, ssid, false); err != nil {
		return "failed", detail + "; the guest label could not be stored"
	}
	return "applied", detail
}

// setGuestLabels writes (or removes) the guest user facts and the device audit event in one
// transaction. The facts make the QR, the pass keys and later bot commands treat the SSID as
// a guest network even though its UCI network is lan.
func (a *app) setGuestLabels(ctx context.Context, entry *guestDevicePlan, userID, ssid string, removed bool) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, r := range entry.Radios {
		if err := setUserFact(ctx, tx, guestNetworkFact, guestNetworkFactKey(entry.DeviceID, r.Section), userID, removed); err != nil {
			return err
		}
	}
	bands := make([]string, 0, len(entry.Radios))
	for _, r := range entry.Radios {
		bands = append(bands, bandLabel(r.Band))
	}
	action := "device.guest_network.applied"
	if removed {
		action = "device.guest_network.removed"
	}
	if err := insertAuditEvent(ctx, tx, userID, action, "device", entry.DeviceID, map[string]any{
		"ssid": ssid, "bands": bands,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (a *app) finishGuestNetworkRun(ctx context.Context, run guestNetworkRun, userID string) error {
	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entries, err := json.Marshal(run.Entries)
	if err != nil {
		return err
	}
	tx, err := a.db.Begin(saveCtx)
	if err == nil {
		defer tx.Rollback(saveCtx)
		applied, failed := 0, 0
		for _, e := range run.Entries {
			switch e.Status {
			case "applied":
				applied++
			case "failed":
				failed++
			}
		}
		_, err = tx.Exec(saveCtx, `UPDATE guest_network_runs SET status=$2, detail=$3, entries=$4, finished_at=NOW()
			WHERE id=$1`, run.ID, run.Status, run.Detail, entries)
		if err == nil {
			err = insertAuditEvent(saveCtx, tx, userID, "guest_network."+run.Status, "guest_network", run.SSID, map[string]any{
				"run_id": run.ID, "applied": applied, "failed": failed,
			})
		}
		if err == nil {
			err = tx.Commit(saveCtx)
		}
	}
	return err
}

func (a *app) undoGuestNetwork(w http.ResponseWriter, r *http.Request) {
	runID, ok := pathInt64(r, "run")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid run ID")
		return
	}
	if !require(w, r, "apply_guest_network") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	run, status, msg := a.claimGuestNetworkUndo(ctx, runID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	undoCtx, cancel := detachedApplyContext(ctx)
	defer cancel()
	job := a.startGuestJob(undoCtx, "guest_undo", run.Entries, "applied")
	defer job.finish()
	failed := a.runGuestNetworkRemoval(withJobStep(undoCtx, job), &run, user.ID)
	if failed == "" {
		run.Status = "undone"
		run.Detail = ""
		run.Undone = true
		run.CanUndo = false
	} else {
		run.Status = "partial"
		run.Detail = failed
	}
	if err := a.finishGuestNetworkUndo(ctx, run, user.ID, failed == ""); err != nil {
		writeError(w, http.StatusInternalServerError, "the removal finished but could not be recorded")
		return
	}
	a.invalidateNetworkState()
	writeJSON(w, http.StatusOK, run)
}

// claimGuestNetworkUndo takes the newest run still in effect and refuses anything else.
func (a *app) claimGuestNetworkUndo(ctx context.Context, runID int64) (guestNetworkRun, int, string) {
	var run guestNetworkRun
	err := a.db.QueryRow(ctx, `SELECT `+guestNetworkRunColumns+` FROM guest_network_runs
		WHERE id=$1 AND status IN ('applied','partial') AND NOT undone`, runID).
		Scan(&run.ID, &run.Status, &run.SSID, new([]byte), &run.Detail, &run.CreatedAt, &run.StartedAt, &run.FinishedAt, &run.Undone)
	if errors.Is(err, pgx.ErrNoRows) {
		return run, http.StatusConflict, "this network is not live; nothing to remove"
	}
	if err != nil {
		return run, http.StatusInternalServerError, "could not read the shared guest network history"
	}
	var newer int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM guest_network_runs
		WHERE id > $1 AND status IN ('applied','partial') AND NOT undone`, runID).Scan(&newer); err == nil && newer > 0 {
		return run, http.StatusConflict, "a newer shared guest network is still in effect; remove that one first"
	}
	var entries []byte
	if err := a.db.QueryRow(ctx, `SELECT entries FROM guest_network_runs WHERE id=$1`, runID).Scan(&entries); err != nil {
		return run, http.StatusInternalServerError, "could not read the run"
	}
	if err := json.Unmarshal(entries, &run.Entries); err != nil {
		return run, http.StatusInternalServerError, "could not read the run"
	}
	run.Summary = guestSummary(run.Entries)
	run.Disruptive = true
	return run, 0, ""
}

// guestRemovalMu serializes guest network removals (see runGuestNetworkRemoval).
var guestRemovalMu sync.Mutex

// runGuestNetworkRemoval deletes the sections the run created, one device at a time, and
// clears the guest labels. It returns the first failure's detail, or "" when all are gone.
func (a *app) runGuestNetworkRemoval(ctx context.Context, run *guestNetworkRun, userID string) string {
	// One removal at a time. The kill switch request and the per-minute expiry loop can both
	// remove the same network; a second run would stage its delete while the first one's is
	// still pending in the device's delta file, get "Not found", and its revert would discard
	// the first run's staged delete.
	guestRemovalMu.Lock()
	defer guestRemovalMu.Unlock()
	sortGuestDevices(run.Entries)
	for i := range run.Entries {
		entry := &run.Entries[i]
		if entry.Status != "applied" {
			continue
		}
		jobStep(ctx, entry.DeviceID, "Removing the guest network")
		release, busy, lerr := claimDirectOp(ctx, a.db, entry.DeviceID, "guest_network")
		if lerr != nil {
			return entry.DeviceName + ": could not lock the device"
		}
		if busy != "" {
			return entry.DeviceName + ": the device is busy (" + busy + "); try again when that finishes"
		}
		defer release()
		deps, msg := a.guestNetworkDepsFor(ctx, entry.DeviceID, userID)
		if msg != "" {
			return entry.DeviceName + ": " + msg
		}
		if msg := deps.snapshot(false); msg != "" {
			return entry.DeviceName + ": could not take a baseline snapshot"
		}
		session, err := deps.open()
		if err != nil {
			return entry.DeviceName + ": could not open a verified SSH session to the device"
		}
		if guestSectionsGone(session, entry.Radios) {
			// Already removed (an earlier run finished first): nothing to stage, only the labels.
			session.Close()
			if err := a.setGuestLabels(ctx, entry, userID, run.SSID, true); err != nil {
				return entry.DeviceName + ": the guest label could not be cleared"
			}
			continue
		}
		status, detail := runStagedApply(stagedApplySpec{
			Session:      session,
			Grants:       [][]string{{"wireless", "read"}, {"wireless", "write"}},
			Touched:      []string{"wireless"},
			GrantFailMsg: "could not grant access to the Wi-Fi settings; nothing was removed",
			// The guest interfaces vanish on purpose; without this the health check sees the
			// hostapd objects gone and rolls the removal back.
			RemovesWifi: true,
			Open:        deps.open,
			Stage: func(rpcID string) string {
				for _, rad := range entry.Radios {
					if guestSectionsGone(session, []guestRadioPlan{rad}) {
						continue // already removed; deleting it again would answer "Not found"
					}
					if res := session.runWrite(opUCIDelete, map[string]string{"ubus_rpc_session": rpcID, "config": "wireless", "section": rad.Section}); res.Status != "ok" {
						// Say why (the device's own words for a section name, no secret) so a lab
						// run can tell a permission error from a missing section.
						why := deviceReason(res)
						log.Printf("guest network removal: device %s: delete of %s failed: %s", entry.DeviceID, rad.Section, why)
						return "the device refused to remove the section " + rad.Section + " (" + why + "); nothing was removed"
					}
				}
				return ""
			},
			Verify: func(verify *deviceSession, _ time.Time) string {
				if !guestSectionsGone(verify, entry.Radios) {
					return "the guest network is still on the device"
				}
				return ""
			},
		})
		session.Close()
		if status != "applied" {
			return entry.DeviceName + ": " + detail
		}
		if msg := deps.snapshot(true); msg != "" {
			return entry.DeviceName + ": the follow-up snapshot failed"
		}
		if err := a.setGuestLabels(ctx, entry, userID, run.SSID, true); err != nil {
			return entry.DeviceName + ": the guest label could not be cleared"
		}
		entry.Status = "ready"
		jobDone(ctx, entry.DeviceID, "ok", "")
	}
	return ""
}

func (a *app) finishGuestNetworkUndo(ctx context.Context, run guestNetworkRun, userID string, complete bool) error {
	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entries, err := json.Marshal(run.Entries)
	if err != nil {
		return err
	}
	tx, err := a.db.Begin(saveCtx)
	if err == nil {
		defer tx.Rollback(saveCtx)
		_, err = tx.Exec(saveCtx, `UPDATE guest_network_runs SET status=$2, detail=$3, entries=$4, undone=$5, finished_at=NOW()
			WHERE id=$1`, run.ID, run.Status, run.Detail, entries, complete)
		if err == nil && complete {
			_, err = tx.Exec(saveCtx, `DELETE FROM shared_wifi_secrets WHERE profile_key=$1`, guestNetworkSecretKey(run.ID))
		}
		if err == nil {
			err = insertAuditEvent(saveCtx, tx, userID, "guest_network.undo", "guest_network", run.SSID, map[string]any{
				"run_id": run.ID, "complete": complete,
			})
		}
		if err == nil {
			err = tx.Commit(saveCtx)
		}
	}
	return err
}

func (a *app) listGuestNetworkRuns(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_guest_network_runs") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+guestNetworkRunColumns+` FROM guest_network_runs
		ORDER BY id DESC LIMIT 20`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the shared guest network history")
		return
	}
	defer rows.Close()
	runs := []guestNetworkRun{}
	for rows.Next() {
		var run guestNetworkRun
		if err := scanGuestNetworkRun(rows, &run); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the shared guest network history")
			return
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the shared guest network history")
		return
	}
	// Only the newest run still in effect can be removed.
	for i := range runs {
		run := &runs[i]
		switch {
		case run.Undone:
			run.UndoBlocked = "This network was already removed."
		case run.Status != "applied" && run.Status != "partial":
			// previews, failures and runs in flight are not removable
		default:
			run.CanUndo = true
			for j := 0; j < i; j++ {
				if runs[j].Status == "applied" || runs[j].Status == "partial" {
					if !runs[j].Undone {
						run.CanUndo = false
						run.UndoBlocked = "A newer shared guest network is still in effect; remove that one first."
					}
					break
				}
			}
		}
	}
	off, err := a.networksOffAir(r.Context(), time.Now())
	if err != nil {
		log.Printf("guest network: could not read what is broadcasting")
	}
	markOffAir(runs, off)
	writeJSON(w, http.StatusOK, runs)
}

// markOffAir adds the bands that are not broadcasting to the live run's devices.
func markOffAir(runs []guestNetworkRun, off []offAir) {
	for i := range runs {
		if !runs[i].CanUndo {
			continue
		}
		for j := range runs[i].Entries {
			e := &runs[i].Entries[j]
			for _, o := range off {
				for _, rad := range e.Radios {
					if o.DeviceID == e.DeviceID && o.Section == rad.Section {
						e.OffAir = append(e.OffAir, bandLabel(rad.Band))
					}
				}
			}
		}
	}
}

// deviceReason is a short, single-line reason for a failed device command: the device's
// stderr (or output) when it gave one, else the app's own error text. Control characters are
// dropped and the text is capped, so it is safe to log and to show in a run's detail.
func deviceReason(res operationResult) string {
	text := res.Stderr
	if text == "" {
		text = res.Output
	}
	if text == "" {
		text = res.Error
	}
	text = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 160 {
		text = text[:160]
	}
	return text
}

// startGuestJob records progress for the devices in one state. The run's own claim already
// keeps two applies apart, so a running job never blocks here.
func (a *app) startGuestJob(ctx context.Context, kind string, entries []guestDevicePlan, status string) *longJob {
	var devices []jobDevice
	for _, e := range entries {
		if e.Status == status {
			devices = append(devices, jobDevice{ID: e.DeviceID, Name: e.DeviceName})
		}
	}
	job, _ := a.startLongJob(ctx, kind, "", devices)
	return job
}
