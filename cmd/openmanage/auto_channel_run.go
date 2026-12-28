package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
	"github.com/jackc/pgx/v5"
)

const (
	acInterval       = time.Hour
	acCycleTimeout   = 25 * time.Minute
	acReadTimeout    = 100 * time.Second
	acReadWorkers    = 3
	acHistoryLimit   = 30
	acBatchMaxItems  = 4
	acBatchMaxGroups = 4
	// Manual check and revert may scan or apply on several access points, so they outlast
	// apiRequestTimeout (see handleLong); the write deadline is extended to match.
	acRequestTimeout = 4 * time.Minute
)

type acSettingsRow struct {
	Enabled        bool       `json:"enabled"`
	AllowDFS       bool       `json:"allow_dfs"`
	QuietEnabled   bool       `json:"quiet_enabled"`
	QuietStart     string     `json:"quiet_start"`
	QuietEnd       string     `json:"quiet_end"`
	WindowEnabled  bool       `json:"window_enabled"`
	WindowStart    string     `json:"window_start"`
	WindowEnd      string     `json:"window_end"`
	WindowTZ       string     `json:"window_tz"`
	AcknowledgedBy *string    `json:"acknowledged_by,omitempty"`
	AcknowledgedAt *time.Time `json:"acknowledged_at,omitempty"`
	LastRunAt      *time.Time `json:"last_run_at,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

const acSettingsColumns = `enabled, allow_dfs, quiet_enabled, quiet_start, quiet_end, window_enabled, window_start, window_end, window_tz, acknowledged_by::text, acknowledged_at, last_run_at, updated_at`

func scanACSettings(row pgx.Row, s *acSettingsRow) error {
	return row.Scan(&s.Enabled, &s.AllowDFS, &s.QuietEnabled, &s.QuietStart, &s.QuietEnd, &s.WindowEnabled, &s.WindowStart, &s.WindowEnd, &s.WindowTZ, &s.AcknowledgedBy, &s.AcknowledgedAt, &s.LastRunAt, &s.UpdatedAt)
}

type acRadioView struct {
	DeviceID   string  `json:"device_id"`
	DeviceName string  `json:"device_name"`
	Radio      string  `json:"radio"`
	Band       string  `json:"band"`
	Channel    int     `json:"channel"`
	Action     string  `json:"action"`
	Target     int     `json:"target,omitempty"`
	CostNow    float64 `json:"cost_now"`
	CostBest   float64 `json:"cost_best"`
	Reason     string  `json:"reason"`
	Clients    int     `json:"clients"`
	DFSRegion  string  `json:"dfs_region,omitempty"`
	Country    string  `json:"country,omitempty"`
	DFSNote    string  `json:"dfs_note,omitempty"`
}

type acReport struct {
	Radios  []acRadioView `json:"radios"`
	Applied int           `json:"applied"`
	Note    string        `json:"note,omitempty"`
}

// acPreflight explains why a cycle must not touch devices right now ("" means go).
func acPreflight(s acSettingsRow, now time.Time, ignoreQuiet bool) string {
	switch {
	case !s.Enabled:
		return "Auto channel is off."
	case s.AcknowledgedBy == nil || s.AcknowledgedAt == nil:
		return "Auto channel has not been acknowledged."
	case !ignoreQuiet && s.QuietEnabled && autochannel.InQuietHours(now.In(acLocation(s.WindowTZ)), s.QuietStart, s.QuietEnd):
		return "Quiet hours: no scans or channel changes now."
	}
	return ""
}

// acLocation is the zone the quiet and change windows are read in. An empty or unknown zone
// falls back to the server zone.
func acLocation(tz string) *time.Location {
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.Local
}

// acScanLimit is the most devices a radio may have and still be scanned. A scan leaves the
// channel for a moment: a manual check and an automatic cycle inside the change window (any
// time when the window is off) scan radios in light use; outside it the cycle only watches.
func acScanLimit(s acSettingsRow, now time.Time, dry bool) int {
	if dry || acInWindow(s, now) {
		return autochannel.ScanMaxClients
	}
	return 0
}

// acInWindow reports whether the app may act (active scans on radios with devices, channel
// changes) now. A senior admin changes channels in a low-traffic window and only observes at
// other times. With the window off, any time is fine.
func acInWindow(s acSettingsRow, now time.Time) bool {
	if !s.WindowEnabled {
		return true
	}
	return autochannel.InQuietHours(now.In(acLocation(s.WindowTZ)), s.WindowStart, s.WindowEnd)
}

// acValidate checks a settings update. Turning the feature on needs the drop warning ticked.
func acValidate(in acSettingsInput, was bool) string {
	if _, ok := autochannel.ParseClock(in.QuietStart); !ok {
		return "quiet hours start must be HH:MM"
	}
	if _, ok := autochannel.ParseClock(in.QuietEnd); !ok {
		return "quiet hours end must be HH:MM"
	}
	if _, ok := autochannel.ParseClock(in.WindowStart); !ok {
		return "change window start must be HH:MM"
	}
	if _, ok := autochannel.ParseClock(in.WindowEnd); !ok {
		return "change window end must be HH:MM"
	}
	if in.WindowTZ != "" && !validNightZone(in.WindowTZ) {
		return "time zone is not known"
	}
	if in.Enabled && !was && !in.AcknowledgedDrop {
		return "tick that devices will briefly disconnect on each channel change before turning auto channel on"
	}
	return ""
}

type acSettingsInput struct {
	Enabled          bool   `json:"enabled"`
	AllowDFS         bool   `json:"allow_dfs"`
	QuietEnabled     bool   `json:"quiet_enabled"`
	QuietStart       string `json:"quiet_start"`
	QuietEnd         string `json:"quiet_end"`
	WindowEnabled    bool   `json:"window_enabled"`
	WindowStart      string `json:"window_start"`
	WindowEnd        string `json:"window_end"`
	WindowTZ         string `json:"window_tz"`
	AcknowledgedDrop bool   `json:"acknowledged_drop"`
}

func (a *app) loadACSettings(ctx context.Context) (acSettingsRow, error) {
	var s acSettingsRow
	err := scanACSettings(a.db.QueryRow(ctx, `SELECT `+acSettingsColumns+` FROM wifi_auto_channel_settings WHERE id=TRUE`), &s)
	return s, err
}

func (a *app) acHistory(ctx context.Context) (map[string]autochannel.History, error) {
	rows, err := a.db.Query(ctx, `SELECT device_id::text, radio, pending_target, pending_count, last_changed_at, last_failed_at FROM wifi_channel_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]autochannel.History{}
	for rows.Next() {
		var id, radio string
		var h autochannel.History
		var changed, failed *time.Time
		if err := rows.Scan(&id, &radio, &h.PendingTarget, &h.PendingCount, &changed, &failed); err != nil {
			return nil, err
		}
		if changed != nil {
			h.LastChange = *changed
		}
		if failed != nil {
			h.LastFailure = *failed
		}
		out[id+"/"+radio] = h
	}
	return out, rows.Err()
}

// readACDevices reads the live configuration and scan of every enrolled device. Access points
// come first and the main router (which may also carry Wi-Fi) last, so a router change only
// happens after the access points have been handled, and the cycle stops at the first failure.
func (a *app) readACDevices(ctx context.Context, halt func() bool, maxActive int) ([]acDevice, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name FROM devices d JOIN device_credentials dc ON dc.device_id=d.id ORDER BY (d.role='router'), d.name, d.id`)
	if err != nil {
		return nil, err
	}
	var devs []acDevice
	for rows.Next() {
		var d acDevice
		if err := rows.Scan(&d.ID, &d.Name); err != nil {
			rows.Close()
			return nil, err
		}
		devs = append(devs, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sem := make(chan struct{}, acReadWorkers)
	var wg sync.WaitGroup
	for i := range devs {
		wg.Add(1)
		go func(d *acDevice) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				d.Err = "time limit reached"
				return
			}
			a.readACDevice(ctx, d, halt, maxActive)
		}(&devs[i])
	}
	wg.Wait()
	return devs, nil
}

// maxActive is the most devices a radio may have for an active off-channel scan; a busier radio
// is only read passively (survey counters, no off-channel scan, no lag for its users).
func (a *app) readACDevice(parent context.Context, d *acDevice, halt func() bool, maxActive int) {
	ctx, cancel := context.WithTimeout(parent, acReadTimeout)
	defer cancel()
	target, err := a.loadDeviceTarget(ctx, d.ID)
	if err != nil {
		d.Err = "could not load credentials"
		return
	}
	session, err := openDeviceSession(ctx, target, acReadTimeout)
	if err != nil {
		d.Err = "could not connect over SSH"
		return
	}
	defer session.Close()
	cfg, text, err := exportDeviceConfigText(session)
	if err != nil {
		d.Err = "configuration could not be read"
		return
	}
	a.ingestLiveExport(ctx, ingestSourceRefresh, d.ID, "", false, text)
	d.Cfg = cfg
	if !acHasWifi(cfg) {
		return // no Wi-Fi radios (a router without Wi-Fi, say): nothing to scan, nothing to report
	}
	res := session.run(acInfoOperation)
	if res.Status != "ok" {
		d.Err = "radio list failed"
		return
	}
	d.Scan = parseACScan(res.Output)
	// Scan only radios that are eligible and not busy; everything else is left alone.
	for _, r := range buildACRadios([]acDevice{*d}) {
		if !r.NeedsScan {
			continue
		}
		ifs := d.Scan.RadioIfaces[r.Radio]
		if len(ifs) == 0 {
			continue
		}
		op, ok := acReadOperation(ifs[0], r.Clients, maxActive)
		if !ok || ctx.Err() != nil {
			continue
		}
		if halt != nil && halt() {
			break // switched off or quiet hours began: no further scans
		}
		sr := session.run(op)
		if sr.Status != "ok" {
			if r.Clients <= maxActive { // a scan that did not finish is a failed scan, with a reason
				d.Scan.ScanFailed[ifs[0]] = true
			}
			continue
		}
		part := parseACScan(sr.Output)
		for k, v := range part.Survey {
			d.Scan.Survey[k] = v
		}
		for k, v := range part.Scan {
			d.Scan.Scan[k] = v
		}
		for k := range part.ScanFailed {
			d.Scan.ScanFailed[k] = true
		}
		for k, v := range part.ScanError {
			d.Scan.ScanError[k] = v
		}
	}
	a.ingestChannelScan(ctx, ingestSourcePoll, d.ID, d.Scan)
	// Radar events (R12): the same read already holds the DFS state iw reported. Fail closed and
	// quiet: a device without logread, or a log with no radar lines, stores nothing, no error.
	dfs := map[int]string{}
	for _, states := range d.Scan.dfsState {
		for ch, state := range states {
			dfs[ch] = state
		}
	}
	if res := session.run(radarLogOperation); res.Status == "ok" {
		a.ingestRadar(ctx, ingestSourcePoll, d.ID, res.Output, dfs)
	}
}

// runAutoChannelCycle reads, plans and (unless dry) applies one round. userID is the
// administrator who acknowledged the feature; their id is used for audit and the batch engine.
func (a *app) runAutoChannelCycle(ctx context.Context, set acSettingsRow, userID string, dry bool) (acReport, error) {
	var rep acReport
	var halted atomic.Bool
	halt := func() bool {
		if halted.Load() {
			return true
		}
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		cur, err := a.loadACSettings(cctx)
		if err != nil || acPreflight(cur, time.Now(), false) != "" || a.optimizeChangeRunning(cctx) {
			halted.Store(true)
		}
		return halted.Load()
	}
	maxActive := acScanLimit(set, time.Now(), dry)
	devs, err := a.readACDevices(ctx, halt, maxActive)
	if err != nil {
		return rep, errors.New("could not list devices")
	}
	hist, err := a.acHistory(ctx)
	if err != nil {
		return rep, errors.New("could not read channel history")
	}
	now := time.Now()
	radios := buildACRadios(devs)
	applyRadarRepeat(radios, a.loadACRadar(ctx), now)
	decisions := autochannel.Plan(radios, hist, now, autochannel.Settings{AllowDFS: set.AllowDFS})
	for _, d := range decisions {
		rep.Radios = append(rep.Radios, acRadioView{DeviceID: d.Radio.DeviceID, DeviceName: d.Radio.DeviceName, Radio: d.Radio.Radio,
			Band: d.Radio.Band, Channel: d.Radio.Channel, Action: d.Action, Target: d.Target, CostNow: d.CostNow, CostBest: d.CostBest,
			Reason: d.Reason, Clients: d.Radio.Clients, DFSRegion: d.Radio.DFSRegion, Country: d.Radio.Country, DFSNote: d.Radio.DFSNote})
	}
	for _, d := range devs {
		if d.Err != "" {
			rep.Note += d.Name + ": " + d.Err + ". "
		}
	}
	if halted.Load() {
		rep.Note += "Auto channel was turned off or quiet hours began during the scan; scanning stopped. "
	}
	if dry {
		// A dry run changes no channel and no streak, but the radar region it just read is a
		// plain fact about the device: store it so the Channels card is not left on an old one.
		a.saveACRegions(ctx, decisions)
		return rep, nil
	}
	a.saveACState(ctx, decisions)
	cfgs := map[string]uciConfig{}
	for _, d := range devs {
		cfgs[d.ID] = d.Cfg
	}
	byDev := map[string][]autochannel.Decision{}
	var order []string
	for _, d := range decisions {
		if d.Action == "change" {
			if _, ok := byDev[d.Radio.DeviceID]; !ok {
				order = append(order, d.Radio.DeviceID)
			}
			byDev[d.Radio.DeviceID] = append(byDev[d.Radio.DeviceID], d)
		}
	}
	for _, id := range order {
		if ctx.Err() != nil {
			break
		}
		// Scanning can take minutes: honour a switch-off or quiet hours that began meanwhile.
		now, err := a.loadACSettings(ctx)
		if err != nil || acPreflight(now, time.Now(), false) != "" || a.optimizeChangeRunning(ctx) {
			rep.Note += "Auto channel was turned off or paused during the check; no further changes were made. "
			break
		}
		ds, held := a.revalidateACDecisions(ctx, id, byDev[id], now.AllowDFS, acInWindow(now, time.Now()))
		if held != "" {
			rep.Note += held + " "
		}
		if len(ds) == 0 {
			continue
		}
		ok := a.applyACDevice(ctx, userID, id, cfgs[id], ds)
		if ok {
			rep.Applied += len(ds)
		} else {
			rep.Note += "Stopped after a change did not finish; remaining access points were left alone. "
			break
		}
	}
	return rep, nil
}

// saveACRegions stores only the radar region and country read this cycle, for radios that
// already have a state row. A failed read ("unknown" or empty) never replaces a good value.
func (a *app) saveACRegions(ctx context.Context, decisions []autochannel.Decision) {
	for _, d := range decisions {
		r := d.Radio
		if r.DFSRegion == "" || r.DFSRegion == "unknown" {
			continue
		}
		_, _ = a.db.Exec(ctx, `UPDATE wifi_channel_state SET dfs_region=$3, country=$4 WHERE device_id=$1 AND radio=$2`,
			r.DeviceID, r.Radio, r.DFSRegion, r.Country)
	}
}

func (a *app) saveACState(ctx context.Context, decisions []autochannel.Decision) {
	live := []string{}
	for _, d := range decisions {
		r := d.Radio
		if r.Skip != "" {
			// A skipped radio breaks the run of consecutive eligible checks.
			_, _ = a.db.Exec(ctx, `UPDATE wifi_channel_state SET pending_target=0, pending_count=0, last_action='skip', last_reason=$3,
				dfs_region=$4, country=$5, checked_at=NOW()
				WHERE device_id=$1 AND radio=$2`, r.DeviceID, r.Radio, truncate(r.Skip, 390), r.DFSRegion, r.Country)
			continue
		}
		live = append(live, r.Key())
		reason := d.Reason
		if len(reason) > 390 {
			reason = reason[:390]
		}
		_, err := a.db.Exec(ctx, `INSERT INTO wifi_channel_state (device_id,radio,band,channel,pending_target,pending_count,last_action,last_reason,cost_now,cost_best,dfs_region,country,checked_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,NOW())
			ON CONFLICT (device_id,radio) DO UPDATE SET band=$3,channel=$4,pending_target=$5,pending_count=$6,last_action=$7,last_reason=$8,cost_now=$9,cost_best=$10,dfs_region=$11,country=$12,checked_at=NOW()`,
			r.DeviceID, r.Radio, r.Band, r.Channel, d.Pending, d.PendingN, d.Action, reason, d.CostNow, d.CostBest, r.DFSRegion, r.Country)
		if err != nil {
			log.Printf("auto channel: could not save radio state")
		}
	}
	// Radios that were not seen at all this cycle (device unreachable) also lose their streak.
	_, _ = a.db.Exec(ctx, `UPDATE wifi_channel_state SET pending_target=0, pending_count=0
		WHERE (device_id::text || '/' || radio) <> ALL($1::text[])`, live)
}

// revalidateACDecisions runs just before an access point is written, because a cycle can take
// minutes: it re-applies the DFS permission as it is now and re-counts connected devices, so
// a client that joined since the scan is not disconnected by a non-urgent move. Anything it
// cannot confirm is held back until the next check.
func (a *app) revalidateACDecisions(ctx context.Context, deviceID string, ds []autochannel.Decision, allowDFS, inWindow bool) ([]autochannel.Decision, string) {
	var keep []autochannel.Decision
	for _, d := range ds {
		if _, ok := autochannel.Usable(d.Radio, d.Target, autochannel.Settings{AllowDFS: allowDFS}); ok {
			keep = append(keep, d)
		}
	}
	if len(keep) == 0 {
		return nil, d0name(ds) + ": DFS is no longer allowed; change skipped."
	}
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	target, err := a.loadDeviceTarget(cctx, deviceID)
	if err != nil {
		return nil, d0name(ds) + ": could not re-check connected devices; change skipped."
	}
	session, err := openDeviceSession(cctx, target, 30*time.Second)
	if err != nil {
		return nil, d0name(ds) + ": could not re-check connected devices; change skipped."
	}
	defer session.Close()
	res := session.run(acInfoOperation)
	if res.Status != "ok" {
		return nil, d0name(ds) + ": could not re-check connected devices; change skipped."
	}
	fresh := parseACScan(res.Output)
	var out []autochannel.Decision
	for _, d := range keep {
		if len(fresh.RadioIfaces[d.Radio.Radio]) == 0 {
			continue // cannot tell which interfaces belong to the radio: hold the change back
		}
		clients := 0
		for _, in := range fresh.RadioIfaces[d.Radio.Radio] {
			if i := fresh.Ifaces[in]; i != nil {
				if i.Clients < 0 {
					clients++ // unknown counts as "someone may be connected"
				} else {
					clients += i.Clients
				}
			}
		}
		if clients > 0 && (d.CostNow < autochannel.UrgentCost || !inWindow) {
			continue // devices connected: only a very congested radio, and only in the change window
		}
		out = append(out, d)
	}
	return out, ""
}

func d0name(ds []autochannel.Decision) string {
	if len(ds) == 0 {
		return "An access point"
	}
	return ds[0].Radio.DeviceName
}

// applyACDevice writes the channel of every chosen radio of one access point as one
// ordinary settings batch (rollback-confirm, read-back, audit), and records the outcome.
func (a *app) applyACDevice(ctx context.Context, userID, deviceID string, cfg uciConfig, ds []autochannel.Decision) bool {
	key, err := encryptionKey()
	if err != nil || cfg == nil {
		return false
	}
	inputs := make([]configBatchInput, 0, len(ds))
	for _, d := range ds {
		inputs = append(inputs, configBatchInput{Setting: "wireless." + d.Radio.Radio + ".channel", Value: strconv.Itoa(d.Target)})
	}
	status, detail := a.applyChannelInputs(ctx, userID, deviceID, cfg, key, inputs)
	for i, d := range ds {
		from := strconv.Itoa(d.Radio.Channel)
		if d.Radio.CurrentWasAuto {
			from = "auto"
		}
		a.recordACChange(deviceID, d.Radio.Radio, d.Radio.Band, from, inputs[i].Value, d.CostNow, d.CostBest, d.Reason, status, detail, "auto", userID)
		a.markACResult(deviceID, d.Radio.Radio, status == "applied", d.Target)
	}
	return status == "applied"
}

// applyChannelInputs previews and applies one batch and returns its final status.
func (a *app) applyChannelInputs(ctx context.Context, userID, deviceID string, cfg uciConfig, key []byte, inputs []configBatchInput) (string, string) {
	versions := settingsVersionMap(cfg, key)
	req := configBatchRequest{BaseVersions: versions, Changes: inputs, AcknowledgeDisruption: true}
	if _, msg := validateConfigBatchLimits(req, acBatchMaxItems, acBatchMaxGroups); msg != "" {
		return "failed", msg
	}
	items, st, msg := buildConfigBatchItems(cfg, inputs)
	if st != 0 {
		return "failed", msg
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "failed", "could not record the change"
	}
	defer tx.Rollback(ctx)
	rec, err := insertConfigBatchPreview(ctx, tx, userID, deviceID, items, versions, true)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return "failed", "could not record the change"
	}
	batch, st, msg := a.executeConfigChangeBatch(ctx, deviceID, rec.ID, userID)
	if st != 0 {
		return "failed", msg
	}
	return batch.Status, batch.Detail
}

func (a *app) recordACChange(deviceID, radio, band, from, to string, before, after float64, reason, status, detail, kind, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if len(detail) > 1000 {
		detail = detail[:1000]
	}
	if len(reason) > 390 {
		reason = reason[:390]
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO wifi_channel_changes (device_id,radio,band,from_channel,to_channel,cost_before,cost_after,reason,status,detail,kind)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, deviceID, radio, band, from, to, before, after, reason, status, detail, kind).Scan(&id)
	if err == nil {
		err = insertAuditEvent(ctx, tx, userID, "wifi.auto_channel."+kind, "device", deviceID,
			map[string]any{"change_id": id, "radio": radio, "from": from, "to": to, "status": status})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		log.Printf("auto channel: could not record a change")
	}
}

func (a *app) markACResult(deviceID, radio string, ok bool, channel int) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if ok {
		_, _ = a.db.Exec(ctx, `UPDATE wifi_channel_state SET channel=$3, last_action='changed', last_reason=$4, cost_now=cost_best,
			last_changed_at=NOW(), pending_target=0, pending_count=0, checked_at=NOW() WHERE device_id=$1 AND radio=$2`,
			deviceID, radio, channel, "Changed to channel "+strconv.Itoa(channel)+".")
		return
	}
	_, _ = a.db.Exec(ctx, `UPDATE wifi_channel_state SET last_action='failed', last_reason='The last change did not finish; the radio was left as it was.',
		last_failed_at=NOW(), pending_target=0, pending_count=0, checked_at=NOW() WHERE device_id=$1 AND radio=$2`, deviceID, radio)
}

var acRunning atomic.Bool

// maybeRunAutoChannel is called from the monitoring loop. It claims the hourly slot in the
// database (so a second instance or a restart cannot double-run) and runs the cycle in the
// background.
func (a *app) maybeRunAutoChannel(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	set, err := a.loadACSettings(cctx)
	if err != nil || acPreflight(set, time.Now(), false) != "" {
		return
	}
	if a.optimizeChangeRunning(cctx) {
		return
	}
	if !acRunning.CompareAndSwap(false, true) {
		return
	}
	tag, err := a.db.Exec(cctx, `UPDATE wifi_auto_channel_settings SET last_run_at=NOW()
		WHERE id=TRUE AND enabled AND (last_run_at IS NULL OR last_run_at <= NOW() - ($1 * INTERVAL '1 second'))`, int(acInterval.Seconds())-30)
	if err != nil || tag.RowsAffected() == 0 {
		acRunning.Store(false)
		return
	}
	go func() {
		defer acRunning.Store(false)
		rctx, rcancel := context.WithTimeout(context.Background(), acCycleTimeout)
		defer rcancel()
		if _, err := a.runAutoChannelCycle(rctx, set, *set.AcknowledgedBy, false); err != nil {
			log.Printf("auto channel cycle failed: %v", err)
		}
	}()
}

// --- HTTP ---

type acChangeRow struct {
	ID         int64      `json:"id"`
	DeviceID   string     `json:"device_id"`
	DeviceName string     `json:"device_name"`
	Radio      string     `json:"radio"`
	Band       string     `json:"band"`
	From       string     `json:"from"`
	To         string     `json:"to"`
	Reason     string     `json:"reason"`
	Status     string     `json:"status"`
	Detail     string     `json:"detail,omitempty"`
	Kind       string     `json:"kind"`
	RevertedAt *time.Time `json:"reverted_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (a *app) autoChannelStatus(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "auto_channel_status") {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	set, err := a.loadACSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load auto channel settings")
		return
	}
	radios := []map[string]any{}
	rows, err := a.db.Query(ctx, `SELECT s.device_id::text, d.name, s.radio, s.band, COALESCE(s.channel,0), s.last_action, s.last_reason,
		COALESCE(s.cost_now,0), COALESCE(s.cost_best,0), s.checked_at, s.last_changed_at, s.dfs_region, s.country FROM wifi_channel_state s JOIN devices d ON d.id=s.device_id
		ORDER BY d.name, s.radio`)
	if err == nil {
		for rows.Next() {
			var id, name, radio, band, action, reason, region, country string
			var ch int
			var now, best float64
			var checked time.Time
			var changed *time.Time
			if rows.Scan(&id, &name, &radio, &band, &ch, &action, &reason, &now, &best, &checked, &changed, &region, &country) == nil {
				note := ""
				if dfsUnlocked {
					note = dfsRegionNote(acRegDomain{Country: country, DFS: region})
				}
				fix, issue := dfsRadioFix(country, region)
				radios = append(radios, map[string]any{"device_id": id, "device_name": name, "radio": radio, "band": band, "channel": ch,
					"action": action, "reason": reason, "cost_now": now, "cost_best": best, "checked_at": checked, "last_changed_at": changed,
					"dfs_region": region, "country": country, "dfs_note": note, "dfs_fix": fix, "dfs_issue_url": issue})
			}
		}
		if err := rows.Err(); err != nil {
			log.Printf("auto-channel radios: %v", err)
		}
		rows.Close()
	}
	changes := []acChangeRow{}
	rows, err = a.db.Query(ctx, `SELECT c.id, c.device_id::text, d.name, c.radio, c.band, c.from_channel, c.to_channel, c.reason, c.status, c.detail, c.kind, c.reverted_at, c.created_at
		FROM wifi_channel_changes c JOIN devices d ON d.id=c.device_id ORDER BY c.created_at DESC, c.id DESC LIMIT $1`, acHistoryLimit)
	if err == nil {
		for rows.Next() {
			var c acChangeRow
			if rows.Scan(&c.ID, &c.DeviceID, &c.DeviceName, &c.Radio, &c.Band, &c.From, &c.To, &c.Reason, &c.Status, &c.Detail, &c.Kind, &c.RevertedAt, &c.CreatedAt) == nil {
				changes = append(changes, c)
			}
		}
		if err := rows.Err(); err != nil {
			log.Printf("auto-channel history: %v", err)
		}
		rows.Close()
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": set, "radios": radios, "changes": changes,
		"radar": a.loadACRadar(ctx), "paused": acPreflight(set, time.Now(), false), "dfs_unlocked": dfsUnlocked})
}

// acRadarEvent is one stored radar detection as the Wi-Fi page shows it: a count per channel,
// "at least" because the device log is a ring buffer.
type acRadarEvent struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Channel    int    `json:"channel"`
	Count      int    `json:"count"`
	LastSeen   string `json:"last_seen"`
}

// loadACRadar reads the stored wifi / radar event records (docs/wifi.md R12) through the one
// record reader. Read-only; a device with nothing stored contributes nothing.
func (a *app) loadACRadar(ctx context.Context) []acRadarEvent {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name FROM devices d
		WHERE EXISTS (SELECT 1 FROM device_records r WHERE r.device_id=d.id AND r.category='wifi' AND r.entity=$1)
		ORDER BY d.name`, entityRadarEvent)
	if err != nil {
		return []acRadarEvent{}
	}
	var devices []struct{ ID, Name string }
	for rows.Next() {
		var d struct{ ID, Name string }
		if rows.Scan(&d.ID, &d.Name) == nil {
			devices = append(devices, d)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("auto-channel radar devices: %v", err)
	}
	rows.Close()
	out := []acRadarEvent{}
	for _, d := range devices {
		tx, err := a.db.Begin(ctx)
		if err != nil {
			continue
		}
		recs, lerr := loadDeviceRecords(ctx, tx, d.ID, func(c, e string) bool {
			return c == "wifi" && e == entityRadarEvent
		})
		_ = tx.Rollback(ctx)
		if lerr != nil {
			continue
		}
		for _, r := range recs {
			ch, err := strconv.Atoi(r.Key)
			if err != nil {
				continue
			}
			count, _ := strconv.Atoi(r.Fields["count"])
			out = append(out, acRadarEvent{DeviceID: d.ID, DeviceName: d.Name, Channel: ch, Count: count, LastSeen: r.Fields["last_seen"]})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DeviceName != out[j].DeviceName {
			return out[i].DeviceName < out[j].DeviceName
		}
		return out[i].Channel < out[j].Channel
	})
	return out
}

func (a *app) updateAutoChannel(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "update_auto_channel") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	var in acSettingsInput
	if err := decodeJSONBody(w, r, 4096, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.WindowStart == "" {
		in.WindowStart = "02:00" // older clients that do not send the change window
	}
	if in.WindowEnd == "" {
		in.WindowEnd = "05:00"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	cur, err := a.loadACSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load auto channel settings")
		return
	}
	if msg := acValidate(in, cur.Enabled); msg != "" {
		writeErrorCode(w, http.StatusBadRequest, "drop_warning_required", msg)
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save auto channel settings")
		return
	}
	defer tx.Rollback(ctx)
	turningOn := in.Enabled && !cur.Enabled
	var updated acSettingsRow
	err = scanACSettings(tx.QueryRow(ctx, `UPDATE wifi_auto_channel_settings SET enabled=$1, allow_dfs=$2, quiet_enabled=$3, quiet_start=$4, quiet_end=$5,
		window_enabled=$8, window_start=$9, window_end=$10, window_tz=$11,
		acknowledged_by=CASE WHEN $6 THEN $7::uuid ELSE acknowledged_by END,
		acknowledged_at=CASE WHEN $6 THEN NOW() ELSE acknowledged_at END,
		last_run_at=CASE WHEN $6 THEN NOW() ELSE last_run_at END, updated_at=NOW()
		WHERE id=TRUE RETURNING `+acSettingsColumns, in.Enabled, in.AllowDFS, in.QuietEnabled, in.QuietStart, in.QuietEnd, turningOn, user.ID,
		in.WindowEnabled, in.WindowStart, in.WindowEnd, in.WindowTZ), &updated)
	if err == nil {
		err = setUserFact(ctx, tx, ufAutoChannel, "settings", user.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "wifi.auto_channel.settings", "wifi", "auto-channel",
			map[string]any{"enabled": in.Enabled, "allow_dfs": in.AllowDFS, "quiet_enabled": in.QuietEnabled, "quiet_start": in.QuietStart,
				"quiet_end": in.QuietEnd, "window_enabled": in.WindowEnabled, "window_start": in.WindowStart,
				"window_end": in.WindowEnd, "window_tz": in.WindowTZ, "acknowledged_drop": turningOn})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save auto channel settings")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// revertAutoChannel serves POST /api/wifi/auto-channel/changes/{id}/revert.
func (a *app) revertAutoChannel(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "revert_auto_channel") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	id, ok := pathInt64(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid change id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), acRequestTimeout)
	defer cancel()
	var deviceID, radio, band, from, to, status, kind string
	var reverted *time.Time
	err := a.db.QueryRow(ctx, `SELECT device_id::text, radio, band, from_channel, to_channel, status, kind, reverted_at FROM wifi_channel_changes WHERE id=$1`, id).
		Scan(&deviceID, &radio, &band, &from, &to, &status, &kind, &reverted)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "change not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the change")
		return
	}
	if status != "applied" || kind != "auto" || reverted != nil {
		writeError(w, http.StatusConflict, "only an applied, not yet reverted automatic change can be reverted")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server encryption key is not configured")
		return
	}
	_, cfg, err := readDeviceUCIExport(ctx, a, deviceID)
	if err != nil {
		st, msg := settingsReadError(err)
		writeError(w, st, msg)
		return
	}
	if cur := cfg["wireless."+radio+".channel"]; cur != to {
		writeError(w, http.StatusConflict, fmt.Sprintf("the radio is now on channel %s, not %s; nothing was changed", cur, to))
		return
	}
	outcome, detail := a.applyChannelInputs(ctx, user.ID, deviceID, cfg, key, []configBatchInput{{Setting: "wireless." + radio + ".channel", Value: from}})
	a.recordACChange(deviceID, radio, band, to, from, 0, 0, "Reverted by an administrator.", outcome, detail, "revert", user.ID)
	if outcome != "applied" {
		writeError(w, http.StatusBadGateway, "the revert did not finish: "+detail)
		return
	}
	_, _ = a.db.Exec(ctx, `UPDATE wifi_channel_changes SET reverted_at=NOW() WHERE id=$1`, id)
	restored, convErr := strconv.Atoi(from)
	var restoredCh any = restored
	if convErr != nil {
		restoredCh = nil // put back to "auto": the real channel shows after the next check
	}
	_, _ = a.db.Exec(ctx, `UPDATE wifi_channel_state SET channel=$3, last_action='reverted', last_reason=$4, cost_now=NULL, cost_best=NULL,
		last_changed_at=NOW(), pending_target=0, pending_count=0, checked_at=NOW() WHERE device_id=$1 AND radio=$2`,
		deviceID, radio, restoredCh, "Put back to "+from+" by an administrator.")
	writeJSON(w, http.StatusOK, map[string]string{"status": "reverted"})
}

// Radar seen this many times on a channel, the last within acRadarRepeatDays, keeps a DFS channel
// out of the candidates for that device. A senior admin does not return to a channel that keeps
// triggering radar; the stored count is "at least" (ring-buffer log) so it only grows.
const (
	acRadarRepeatCount = 2
	acRadarRepeatDays  = 14
)

func applyRadarRepeat(radios []autochannel.Radio, events []acRadarEvent, now time.Time) {
	byDev := map[string]map[int]bool{}
	for _, e := range events {
		t, err := time.Parse(time.RFC3339, e.LastSeen)
		if err != nil || e.Count < acRadarRepeatCount || now.Sub(t) > acRadarRepeatDays*24*time.Hour {
			continue
		}
		if byDev[e.DeviceID] == nil {
			byDev[e.DeviceID] = map[int]bool{}
		}
		byDev[e.DeviceID][e.Channel] = true
	}
	for i := range radios {
		radios[i].RadarRepeat = byDev[radios[i].DeviceID]
	}
}
