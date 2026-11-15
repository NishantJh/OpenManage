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
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Pillar 11 S2a (docs/guided-care.md): a server-side Wi-Fi optimize preview. The preview
// records what "Make my Wi-Fi better" would change, so apply can later run in the background
// without the browser. This file never changes a device: roaming items come from the existing
// roaming preview planner, radio items from the advisor's radio plan.
//
// Network targets: the same ones the roaming preview uses (verified SSH reads), plus stored
// snapshots and hourly signal summaries. Apply is S2b.

const (
	optimizePreviewTTL     = 10 * time.Minute
	optimizePrepareTimeout = 9 * time.Minute
	optimizeRunListLimit   = 20
	optimizePreviewLockKey = 0x4f4d4f5054 // "OMOPT"
)

var errOptimizePreviewBusy = errors.New("another Wi-Fi preview is being prepared")

type optimizeItemView struct {
	ID         int64              `json:"id"`
	Kind       string             `json:"kind"`
	Title      string             `json:"title"`
	Notice     string             `json:"notice"`
	DeviceName string             `json:"device_name"`
	SSID       string             `json:"ssid,omitempty"`
	Changes    []advisorRadioItem `json:"changes"`
	Risk       string             `json:"risk"`
	Selected   bool               `json:"selected"`
	Status     string             `json:"status"`
	Detail     string             `json:"detail,omitempty"`
}

type optimizeRunView struct {
	ID        int64              `json:"id"`
	Status    string             `json:"status"`
	Detail    string             `json:"detail,omitempty"`
	ExpiresAt time.Time          `json:"expires_at"`
	StartedAt *time.Time         `json:"started_at,omitempty"`
	Items     []optimizeItemView `json:"items"`
	Skipped   []advisorRadioSkip `json:"skipped"`
	Notes     []string           `json:"notes"`
}

type optimizePlannedItem struct {
	Kind         string
	DeviceID     string
	SSID         string
	RoamingRunID *int64
	Changes      []advisorRadioItem
	Notice       string
}

const optimizeRunColumns = `id, status, expires_at, detail, skipped, notes, started_at`

// optimizeNotice uses the S8d wording: say what people will feel, not what changes.
func optimizeNotice(names []string) string {
	names = dedupeStrings(optimizeNonEmpty(names))
	switch len(names) {
	case 0:
		return "Phones and laptops drop Wi-Fi for about 20 seconds, then reconnect."
	case 1:
		return "Phones and laptops on " + names[0] + " drop Wi-Fi for about 20 seconds, then reconnect."
	}
	where := optimizeJoinNames(names)
	if len(names) > 3 {
		where = strings.Join(names[:3], ", ") + " and " + strconv.Itoa(len(names)-3) + " more"
	}
	return "Phones and laptops on " + where + " drop Wi-Fi for about 20 seconds each, then reconnect."
}

func optimizeNonEmpty(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func optimizeJoinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	default:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
}

func optimizeBandLabel(band string) string {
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

// optimizeRoamingOptionLabel names the only roaming options the plan may carry. Anything else
// is ignored, so a future value-bearing option can never be copied into a stored view.
func optimizeRoamingOptionLabel(option string) (string, bool) {
	switch option {
	case "ieee80211r":
		return "Fast roaming (802.11r)", true
	case "ieee80211k":
		return "Neighbour reports (802.11k)", true
	case "bss_transition":
		return "Network steering (802.11v)", true
	case "mobility_domain":
		return "Mobility domain", true
	case "ft_over_ds":
		return "Fast roaming over DS", true
	case "ft_psk_generate_local":
		return "Local fast-roaming keys", true
	case "reassociation_deadline":
		return "Reassociation deadline", true
	}
	return "", false
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// optimizeRoamingChanges flattens the per-AP roaming plan into display changes. The access
// point and band stay in the label so the list says which radio restarts.
func optimizeRoamingChanges(entries []roamingEntry) (changes []advisorRadioItem, names []string) {
	for _, e := range entries {
		if e.Status != entryReady {
			continue
		}
		var entryChanges []advisorRadioItem
		for _, section := range e.Sections {
			band := optimizeBandLabel(section.Band)
			for _, change := range section.Changes {
				label, ok := optimizeRoamingOptionLabel(change.Option)
				if !ok {
					continue
				}
				full := e.DeviceName + " · "
				if band != "" {
					full += band + " · "
				}
				entryChanges = append(entryChanges, advisorRadioItem{
					Setting:  change.Option,
					Label:    full + label,
					OldValue: derefString(change.Before),
					NewValue: derefString(change.After),
				})
			}
		}
		if len(entryChanges) == 0 {
			continue
		}
		names = append(names, e.DeviceName)
		changes = append(changes, entryChanges...)
	}
	return changes, names
}

// optimizeRoamingOutcome turns one prepared roaming run into an optimize item, or explains why
// there is none. A run with an unreadable access point is not offered: the existing apply path
// refuses such a run, so an applyable item must not include it.
func optimizeRoamingOutcome(prepared roamingRun) (*optimizePlannedItem, []advisorRadioSkip, string) {
	skipped := []advisorRadioSkip{}
	blocked := false
	for _, e := range prepared.Entries {
		switch e.Status {
		case entryUnreadable:
			blocked = true
			skipped = append(skipped, advisorRadioSkip{DeviceName: e.DeviceName, Item: "Fast roaming for " + prepared.SSID,
				Reason: "It could not be read; preview again after it is reachable."})
		case entrySkipped:
			reason := strings.TrimSpace(e.Reason)
			if reason == "" {
				reason = strings.TrimSpace(e.Detail)
			}
			if reason == "" {
				reason = "The access point was skipped."
			}
			skipped = append(skipped, advisorRadioSkip{DeviceName: e.DeviceName, Item: "Fast roaming for " + prepared.SSID, Reason: reason})
		}
	}
	if blocked {
		return nil, skipped, "Fast roaming for " + prepared.SSID + " was skipped because an access point could not be read."
	}
	changes, names := optimizeRoamingChanges(prepared.Entries)
	if prepared.Status == "nothing_to_do" || len(changes) == 0 {
		return nil, skipped, ""
	}
	runID := prepared.ID
	return &optimizePlannedItem{Kind: "roaming", SSID: prepared.SSID, RoamingRunID: &runID,
		Changes: changes, Notice: optimizeNotice(names)}, skipped, ""
}

// planOptimizeItems orders what to change: roaming first (per SSID, alphabetical), then
// channels and power per access point, access points before the router, channel before power.
// Every item disconnects and starts unselected: the administrator ticks each one.
func planOptimizeItems(roaming []optimizePlannedItem, radio advisorRadioPlan) []optimizePlannedItem {
	items := append([]optimizePlannedItem(nil), roaming...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].SSID < items[j].SSID })

	batches := append([]advisorRadioBatch(nil), radio.Batches...)
	sort.SliceStable(batches, func(i, j int) bool {
		ri, rj := roleOrder(batches[i].Role), roleOrder(batches[j].Role)
		if ri != rj {
			return ri < rj
		}
		if batches[i].DeviceName != batches[j].DeviceName {
			return batches[i].DeviceName < batches[j].DeviceName
		}
		return batches[i].DeviceID < batches[j].DeviceID
	})
	for _, b := range batches {
		var channels, powers []advisorRadioItem
		for _, change := range b.Items {
			switch {
			case strings.HasSuffix(change.Setting, ".channel"):
				channels = append(channels, change)
			case strings.HasSuffix(change.Setting, ".txpower"):
				powers = append(powers, change)
			}
		}
		notice := optimizeNotice([]string{b.DeviceName})
		if len(channels) > 0 {
			items = append(items, optimizePlannedItem{Kind: "channel", DeviceID: b.DeviceID, Changes: channels, Notice: notice})
		}
		if len(powers) > 0 {
			items = append(items, optimizePlannedItem{Kind: "power", DeviceID: b.DeviceID, Changes: powers, Notice: notice})
		}
	}
	return items
}

func optimizeItemTitle(kind, deviceName, ssid string) string {
	if deviceName == "" {
		deviceName = "an access point"
	}
	switch kind {
	case "roaming":
		return "Improve roaming for " + ssid
	case "channel":
		return "Change the channel on " + deviceName
	case "power":
		return "Lower the transmit power on " + deviceName
	}
	return "Change " + deviceName
}

// previewWifiOptimize serves POST /api/wifi/optimize/preview. It returns 202 with a run in the
// "previewing" state; the run becomes "previewed" (or failed) in the background.
func (a *app) previewWifiOptimize(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_wifi_optimize") {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "settings changes are disabled: server encryption key is not configured")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	view, err := a.newOptimizeRun(r.Context(), user.ID)
	if errors.Is(err, errOptimizePreviewBusy) {
		writeError(w, http.StatusConflict, "a Wi-Fi preview is already being prepared")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the optimize preview")
		return
	}
	go a.buildOptimizePreview(view.ID, key, user.ID)
	writeJSON(w, http.StatusAccepted, view)
}

// getWifiOptimize serves GET /api/wifi/optimize/{id}.
func (a *app) getWifiOptimize(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_wifi_optimize") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid optimize run")
		return
	}
	view, err := a.loadOptimizeRun(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "optimize run not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the optimize run")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// listWifiOptimize serves GET /api/wifi/optimize, newest first.
func (a *app) listWifiOptimize(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_wifi_optimize") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id FROM wifi_optimize_runs ORDER BY created_at DESC, id DESC LIMIT $1`, optimizeRunListLimit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load optimize runs")
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not load optimize runs")
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load optimize runs")
		return
	}
	out := []optimizeRunView{}
	for _, id := range ids {
		view, err := a.readOptimizeRun(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load optimize runs")
			return
		}
		out = append(out, view)
	}
	writeJSON(w, http.StatusOK, out)
}

// newOptimizeRun refuses a second preview while one is still being prepared. The advisory lock
// serialises the check with the insert, so a double click cannot start two device-wide reads.
func (a *app) newOptimizeRun(ctx context.Context, userID string) (optimizeRunView, error) {
	view := optimizeRunView{Items: []optimizeItemView{}, Skipped: []advisorRadioSkip{}, Notes: []string{}}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return view, err
	}
	defer tx.Rollback(ctx)
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, optimizePreviewLockKey).Scan(&locked); err != nil {
		return view, err
	}
	if !locked {
		return view, errOptimizePreviewBusy
	}
	var active bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wifi_optimize_runs
		WHERE status='previewing' AND created_at > NOW() - ($1 * INTERVAL '1 second'))`,
		int((optimizePrepareTimeout + time.Minute).Seconds())).Scan(&active); err != nil {
		return view, err
	}
	if active {
		return view, errOptimizePreviewBusy
	}
	if err := tx.QueryRow(ctx, `INSERT INTO wifi_optimize_runs (user_id,status,expires_at)
		VALUES($1,'previewing',NOW() + ($2 * INTERVAL '1 second'))
		RETURNING id, status, expires_at`, userID, int(optimizePreviewTTL.Seconds())).Scan(
		&view.ID, &view.Status, &view.ExpiresAt); err != nil {
		return view, err
	}
	return view, tx.Commit(ctx)
}

// buildOptimizePreview reads the fleet once, prepares every roaming network from that same live
// snapshot, then adds the advisor's radio plan, and stores the ordered items in one transaction.
// Nothing is written to a device.
func (a *app) buildOptimizePreview(runID int64, key []byte, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), optimizePrepareTimeout)
	defer cancel()

	devices, status, msg := a.loadRoamingDevices(ctx, key)
	if status != 0 {
		a.failOptimizeRun(runID, msg)
		return
	}
	// Fast-roaming support depends on the installed Wi-Fi package. Read it live from the same
	// inventory the roaming profile and advisor use (#521); a stored snapshot can be older than
	// a package swap, and never reading it makes every AP look like it has no wpad/hostapd.
	live := a.readRoamingLiveAll(ctx, devices, true)
	if ctx.Err() != nil {
		a.failOptimizeRun(runID, "the preview ran out of time; preview again")
		return
	}
	liveDevices := make([]roamingDevice, len(live))
	for i, l := range live {
		liveDevices[i] = roamingDevice{ID: l.ID, Name: l.Name, Cfg: l.Cfg, Live: true}
	}
	notes := []string{}
	for _, l := range live {
		if l.ReadErr != "" {
			notes = append(notes, l.Name+": "+l.ReadErr+" Radio and roaming changes were not planned for it.")
		}
	}
	report := analyzeRoaming(liveDevices, key)
	excluded, err := a.loadRoamingExcluded(ctx)
	if err != nil {
		a.failOptimizeRun(runID, "could not read the excluded networks")
		return
	}
	seen := map[string]bool{}
	ssids := []string{}
	for _, network := range report.Networks {
		if excluded[network.SSID] {
			notes = append(notes, "Roaming is skipped for "+network.SSID+" because you chose never to add roaming to it.")
			continue
		}
		if network.SSID != "" && !seen[network.SSID] {
			seen[network.SSID] = true
			ssids = append(ssids, network.SSID)
		}
	}
	sort.Strings(ssids)

	roamingItems := []optimizePlannedItem{}
	roamingSkipped := []advisorRadioSkip{}
	for _, ssid := range ssids {
		run, err := a.newRoamingRun(ctx, "apply", ssid, "previewing", userID, nil)
		if err != nil {
			if ctx.Err() != nil {
				a.failOptimizeRun(runID, "the preview ran out of time; preview again")
				return
			}
			a.failOptimizeRun(runID, "could not prepare the roaming settings")
			return
		}
		prepared, status, msg := a.completeRoamingPreview(ctx, key, userID, run.ID, ssid, live)
		if status != 0 {
			a.failRoamingRun(run.ID, msg)
			if status == http.StatusBadRequest && strings.Contains(msg, "no access point offers") {
				notes = append(notes, "Fast roaming for "+ssid+": "+msg)
				continue
			}
			a.failOptimizeRun(runID, msg)
			return
		}
		switch prepared.Status {
		case "previewed", "nothing_to_do":
		default:
			a.failOptimizeRun(runID, "the roaming preview did not finish")
			return
		}
		item, skipped, note := optimizeRoamingOutcome(prepared)
		roamingSkipped = append(roamingSkipped, skipped...)
		if note != "" {
			notes = append(notes, note)
		}
		notes = append(notes, prepared.Warnings...)
		if item != nil {
			roamingItems = append(roamingItems, *item)
		}
	}

	now := time.Now()
	in, err := a.loadAdvisorInput(ctx, now)
	if err != nil {
		if ctx.Err() != nil {
			a.failOptimizeRun(runID, "the preview ran out of time; preview again")
			return
		}
		a.failOptimizeRun(runID, "could not build the radio plan")
		return
	}
	// Plan the radio changes from the same live configuration the roaming items used: last
	// stored snapshots can be stale, and an unreachable AP must not get an applyable item.
	in.Devices = liveDevices
	in.Radios = advisorRadios(liveDevices, key)
	roles, err := a.loadDeviceRoles(ctx)
	if err != nil {
		a.failOptimizeRun(runID, "could not read device roles")
		return
	}
	radio := buildAdvisorRadioPlan(analyzeAdvisor(in, now), in.Devices, roles, now)
	items := planOptimizeItems(roamingItems, radio)
	skipped := append(roamingSkipped, radio.Skipped...)
	notes = append(notes, radio.Notes...)
	if ctx.Err() != nil {
		a.failOptimizeRun(runID, "the preview ran out of time; preview again")
		return
	}
	if err := a.finishOptimizePreview(ctx, runID, items, skipped, notes); err != nil {
		a.failOptimizeRun(runID, "could not record the optimize preview")
	}
}

func (a *app) loadDeviceRoles(ctx context.Context) (map[string]string, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text, role FROM devices`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := map[string]string{}
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		roles[id] = role
	}
	return roles, rows.Err()
}

func (a *app) finishOptimizePreview(ctx context.Context, runID int64, items []optimizePlannedItem, skipped []advisorRadioSkip, notes []string) error {
	// Notes are shown once; several networks can repeat the same warning.
	notes = dedupeStrings(optimizeNonEmpty(notes))
	skippedJSON, err := json.Marshal(skipped)
	if err != nil {
		return err
	}
	notesJSON, err := json.Marshal(notes)
	if err != nil {
		return err
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	roamingIDs := []int64{}
	for i, item := range items {
		changes, err := json.Marshal(item.Changes)
		if err != nil {
			return err
		}
		var deviceID any
		if item.DeviceID != "" {
			deviceID = item.DeviceID
		}
		var ssid any
		if item.SSID != "" {
			ssid = item.SSID
		}
		var roamingRun any
		if item.RoamingRunID != nil {
			roamingRun = *item.RoamingRunID
			roamingIDs = append(roamingIDs, *item.RoamingRunID)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO wifi_optimize_items
			(run_id,position,kind,device_id,ssid,roaming_run_id,changes,notice,status)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,'planned')`,
			runID, i+1, item.Kind, deviceID, ssid, roamingRun, changes, item.Notice); err != nil {
			return err
		}
	}
	// The child roaming previews share this run's usable window; otherwise their own TTL can
	// expire while the admin is still reviewing the optimize preview.
	if len(roamingIDs) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE roaming_profile_runs SET created_at=NOW() WHERE id=ANY($1)`, roamingIDs); err != nil {
			return err
		}
	}
	// The preview is usable for a full TTL from the moment it is ready, not from the moment the
	// device reads started.
	tag, err := tx.Exec(ctx, `UPDATE wifi_optimize_runs
		SET status='previewed',expires_at=NOW() + ($4 * INTERVAL '1 second'),skipped=$2,notes=$3
		WHERE id=$1 AND status='previewing'`, runID, skippedJSON, notesJSON, int(optimizePreviewTTL.Seconds()))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("optimize run is no longer previewing")
	}
	return tx.Commit(ctx)
}

// reapWifiOptimizeRuns expires stale previews and fails runs interrupted by a restart, like
// reapRoamingRuns does for roaming previews. Applying/undoing staleness belongs to S2b.
func reapWifiOptimizeRuns(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}) error {
	if _, err := q.Exec(ctx, `UPDATE wifi_optimize_runs SET status='expired',finished_at=NOW()
		WHERE status='previewed' AND expires_at < NOW()`); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE wifi_optimize_runs SET status='failed',finished_at=NOW(),
		detail='interrupted while preparing; preview again'
		WHERE status='previewing' AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int((3 * optimizePreviewTTL).Seconds()))
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `UPDATE wifi_optimize_runs SET status='failed',finished_at=NOW(),
		detail='interrupted while applying; check each access point'
		WHERE status IN ('applying','undoing') AND started_at < NOW() - ($1 * INTERVAL '1 second')`, int(optimizeApplyStale.Seconds()))
	return err
}

func (a *app) failOptimizeRun(runID int64, detail string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := a.db.Exec(ctx, `UPDATE wifi_optimize_runs SET status='failed',detail=$2,finished_at=NOW()
		WHERE id=$1 AND status='previewing'`, runID, detail); err != nil {
		log.Printf("wifi optimize run %d: could not record the failure", runID)
	}
}

func (a *app) loadOptimizeRun(ctx context.Context, id int64) (optimizeRunView, error) {
	return a.readOptimizeRun(ctx, id)
}

func (a *app) readOptimizeRun(ctx context.Context, id int64) (optimizeRunView, error) {
	var view optimizeRunView
	var skipped, notes []byte
	err := a.db.QueryRow(ctx, `SELECT `+optimizeRunColumns+` FROM wifi_optimize_runs WHERE id=$1`, id).Scan(
		&view.ID, &view.Status, &view.ExpiresAt, &view.Detail, &skipped, &notes, &view.StartedAt)
	if err != nil {
		return view, err
	}
	if err := json.Unmarshal(skipped, &view.Skipped); err != nil {
		return view, err
	}
	if err := json.Unmarshal(notes, &view.Notes); err != nil {
		return view, err
	}
	view.Items = []optimizeItemView{}
	rows, err := a.db.Query(ctx, `SELECT i.id,i.kind,COALESCE(i.ssid,''),COALESCE(d.name,''),i.changes,i.notice,i.status,i.detail
		FROM wifi_optimize_items i LEFT JOIN devices d ON d.id=i.device_id
		WHERE i.run_id=$1 ORDER BY i.position`, id)
	if err != nil {
		return view, err
	}
	defer rows.Close()
	for rows.Next() {
		var item optimizeItemView
		var changes []byte
		if err := rows.Scan(&item.ID, &item.Kind, &item.SSID, &item.DeviceName, &changes, &item.Notice, &item.Status, &item.Detail); err != nil {
			return view, err
		}
		if err := json.Unmarshal(changes, &item.Changes); err != nil {
			return view, err
		}
		item.Title = optimizeItemTitle(item.Kind, item.DeviceName, item.SSID)
		item.Risk = "disconnect"
		item.Selected = false
		view.Items = append(view.Items, item)
	}
	return view, rows.Err()
}
