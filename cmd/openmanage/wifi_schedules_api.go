package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// HTTP handlers and DB persistence for per-network Wi-Fi on-times and "Pause now" (R10).

func (a *app) loadWifiSchedulesView(ctx context.Context) ([]wifiScheduleView, error) {
	now := time.Now()
	rows, err := a.db.Query(ctx, `SELECT ssid, enabled, windows, paused_until, updated_at FROM wifi_schedules ORDER BY lower(ssid), ssid`)
	if err != nil {
		return nil, err
	}
	var out []wifiScheduleView
	bySSID := map[string]*wifiScheduleView{}
	for rows.Next() {
		var s wifiScheduleView
		var winRaw []byte
		if err := rows.Scan(&s.SSID, &s.Enabled, &winRaw, &s.PausedUntil, &s.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(winRaw, &s.Windows)
		if s.Windows == nil {
			s.Windows = []wifiScheduleWindow{}
		}
		s.Summary = summarizeWifiSchedule(s.Enabled, s.Windows, s.PausedUntil, now)
		s.Consent = wifiScheduleConsentText
		s.Devices = []wifiScheduleApplyStatus{}
		out = append(out, s)
		bySSID[s.SSID] = &out[len(out)-1]
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Load per-device apply records and stored clock/timezone checks.
	arows, err := a.db.Query(ctx, `SELECT a.ssid, a.device_id::text, d.name, a.status, a.detail, a.clock_warning, a.applied_at
		FROM wifi_schedule_applies a JOIN devices d ON d.id=a.device_id
		ORDER BY CASE WHEN d.role='router' THEN 1 ELSE 0 END, d.name`)
	if err != nil {
		return nil, err
	}
	for arows.Next() {
		var ssid string
		var st wifiScheduleApplyStatus
		if err := arows.Scan(&ssid, &st.DeviceID, &st.DeviceName, &st.Status, &st.Detail, &st.ClockWarning, &st.AppliedAt); err != nil {
			arows.Close()
			return nil, err
		}
		if v := bySSID[ssid]; v != nil {
			v.Devices = append(v.Devices, st)
			if st.ClockWarning != "" && v.ClockWarn == "" {
				v.ClockWarn = st.ClockWarning
			}
		}
	}
	if err := arows.Err(); err != nil {
		arows.Close()
		return nil, err
	}
	arows.Close()

	// Surface stored NTP/timezone warnings per SSID strictly from devices carrying that SSID,
	// including unscheduled SSIDs so pre-save clock warnings show in the UI.
	drows, err := a.db.Query(ctx, `SELECT id::text FROM devices WHERE EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=devices.id) ORDER BY CASE WHEN role='router' THEN 1 ELSE 0 END, name`)
	if err == nil {
		var devIDs []string
		for drows.Next() {
			var id string
			if drows.Scan(&id) == nil {
				devIDs = append(devIDs, id)
			}
		}
		if err := drows.Err(); err != nil {
			log.Printf("wifi schedule devices: %v", err)
		}
		drows.Close()
		warnBySSID := map[string]string{}
		for _, id := range devIDs {
			sc, ok, _ := a.stateConfigOf(ctx, id)
			if !ok {
				continue
			}
			w := scheduleClockWarningFromCfg(sc.Cfg)
			if w == "" {
				continue
			}
			for path, typ := range sc.Cfg {
				parts := strings.Split(path, ".")
				if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
					continue
				}
				if mode := sc.Cfg[path+".mode"]; mode != "" && mode != "ap" {
					continue
				}
				ssid := sc.Cfg[path+".ssid"]
				if ssid == "" {
					continue
				}
				if warnBySSID[ssid] == "" {
					warnBySSID[ssid] = w
				}
			}
		}
		for i := range out {
			if out[i].ClockWarn == "" {
				if w := warnBySSID[out[i].SSID]; w != "" {
					out[i].ClockWarn = w
				}
			}
		}
		for ssid, w := range warnBySSID {
			if bySSID[ssid] != nil || w == "" {
				continue
			}
			out = append(out, wifiScheduleView{
				SSID:      ssid,
				Windows:   []wifiScheduleWindow{},
				Summary:   "Always on (no schedule)",
				Consent:   wifiScheduleConsentText,
				ClockWarn: w,
				Devices:   []wifiScheduleApplyStatus{},
			})
		}
		sort.Slice(out, func(i, j int) bool {
			li, lj := strings.ToLower(out[i].SSID), strings.ToLower(out[j].SSID)
			if li != lj {
				return li < lj
			}
			return out[i].SSID < out[j].SSID
		})
	}
	if out == nil {
		out = []wifiScheduleView{}
	}
	return out, nil
}

func (a *app) getWifiSchedules(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_wifi_schedules") {
		return
	}
	items, err := a.loadWifiSchedulesView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load Wi-Fi schedules")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *app) putWifiSchedule(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_wifi_schedule") {
		return
	}
	ssid := r.PathValue("ssid")
	if !validSSID(ssid) {
		writeError(w, http.StatusBadRequest, "invalid SSID")
		return
	}
	var in struct {
		Enabled bool                 `json:"enabled"`
		Windows []wifiScheduleWindow `json:"windows"`
	}
	if err := decodeJSONBody(w, r, 16*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid schedule payload")
		return
	}
	windows, msg := normalizeScheduleWindows(in.Windows)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if in.Enabled && len(windows) == 0 {
		writeError(w, http.StatusBadRequest, "add at least one on-time window before enabling the schedule")
		return
	}
	winRaw, _ := json.Marshal(windows)
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save schedule")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `INSERT INTO wifi_schedules(ssid, enabled, windows, updated_by, updated_at)
		VALUES($1,$2,$3,$4,NOW())
		ON CONFLICT (ssid) DO UPDATE SET enabled=EXCLUDED.enabled, windows=EXCLUDED.windows, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
		ssid, in.Enabled, winRaw, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save schedule")
		return
	}
	if err := setUserFact(r.Context(), tx, ufWifiSchedule, ssid, user.ID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record schedule edit")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "wifi.schedule.save", "wifi_schedule", ssid, map[string]any{
		"enabled": in.Enabled, "windows": len(windows),
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not audit schedule edit")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save schedule")
		return
	}
	a.invalidateNetworkState()
	a.writeScheduleSingle(w, r, ssid)
}

func (a *app) writeScheduleSingle(w http.ResponseWriter, r *http.Request, ssid string, warnings ...string) {
	items, err := a.loadWifiSchedulesView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load Wi-Fi schedules")
		return
	}
	for _, it := range items {
		if it.SSID == ssid {
			if len(warnings) > 0 {
				it.Warnings = warnings
			}
			writeJSON(w, http.StatusOK, it)
			return
		}
	}
	writeJSON(w, http.StatusOK, wifiScheduleView{
		SSID:     ssid,
		Windows:  []wifiScheduleWindow{},
		Summary:  "Always on (no schedule)",
		Consent:  wifiScheduleConsentText,
		Warnings: warnings,
		Devices:  []wifiScheduleApplyStatus{},
	})
}

func (a *app) pushWifiScheduleToSSIDDevices(ctx context.Context, ssid, userID string, enabled bool, windows []wifiScheduleWindow, pausedUntil *time.Time, disableNow *bool) (int, int, []string) {
	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices WHERE EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=devices.id) ORDER BY CASE WHEN role='router' THEN 1 ELSE 0 END, name`)
	if err != nil {
		return 0, 1, []string{"could not load enrolled devices"}
	}
	type devRow struct {
		ID, Name string
	}
	var targets []devRow
	for rows.Next() {
		var d devRow
		if rows.Scan(&d.ID, &d.Name) == nil {
			targets = append(targets, d)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("wifi schedule apply devices: %v", err)
	}
	rows.Close()

	slug := wifiScheduleSlug(ssid)
	now := time.Now()
	var warnings []string
	attempted, succeeded := 0, 0

	for _, d := range targets {
		sc, ok, _ := a.stateConfigOf(ctx, d.ID)
		if !ok {
			continue
		}
		secs := ssidWirelessSections(sc.Cfg, ssid)
		if len(secs) == 0 {
			continue
		}
		attempted++
		clkWarn := scheduleClockWarningFromCfg(sc.Cfg)
		status, detail := "failed", ""
		if busy := a.checkUsteerDeviceIdle(ctx, d.ID); busy != "" {
			detail = "Skipped: " + busy + "."
			warnings = append(warnings, d.Name+": "+detail)
		} else {
			dctx, cancel := context.WithTimeout(ctx, 45*time.Second)
			target, terr := a.loadDeviceTarget(dctx, d.ID)
			if terr != nil {
				_, detail = targetError(terr)
			} else if sess, serr := openDeviceSession(dctx, target, 45*time.Second); serr != nil {
				detail = "Could not open a verified SSH session to the device."
			} else {
				block := renderWifiScheduleCrontabBlock(slug, secs, enabled, windows, pausedUntil, scheduleDeviceLocation(sc.Cfg), now)
				op := wifiScheduleApplyOperation(slug, secs, disableNow)
				res := sess.runWriteRaw(op, []byte(block))
				if res.Status != "ok" {
					detail = res.Error
					if detail == "" {
						detail = "Schedule apply failed on device."
					}
				} else {
					status = "ok"
					succeeded++
					if strings.Contains(res.Output, "CLOCK_WARN=1") && clkWarn == "" {
						clkWarn = "Device system clock year looks unsynced; verify NTP and timezone."
					}
					if block == "" && disableNow == nil {
						status = "removed"
						detail = "Schedule crontab block removed."
					} else {
						detail = summarizeWifiSchedule(enabled, windows, pausedUntil, now)
					}
					if disableNow != nil {
						exp := sess.run(withTimeout(10*time.Second, settingsExportOperation))
						if exp.Status == "ok" {
							a.ingestLiveExport(ctx, ingestSourceApply, d.ID, userID, true, exp.Output)
						}
					}
				}
				sess.Close()
			}
			cancel()
			if status == "failed" {
				warnings = append(warnings, d.Name+": "+detail)
			}
		}
		_, _ = a.db.Exec(ctx, `INSERT INTO wifi_schedule_applies(ssid, device_id, status, detail, clock_warning, applied_at)
			VALUES($1,$2,$3,$4,$5,NOW())
			ON CONFLICT (ssid, device_id) DO UPDATE SET
				status=EXCLUDED.status, detail=EXCLUDED.detail, clock_warning=EXCLUDED.clock_warning, applied_at=NOW()`,
			ssid, d.ID, status, clip(detail, 300), clip(clkWarn, 300))
	}
	sort.Strings(warnings)
	return succeeded, attempted, warnings
}

func (a *app) loadStoredScheduleRow(ctx context.Context, ssid string) (bool, []wifiScheduleWindow, *time.Time, error) {
	var enabled bool
	var winRaw []byte
	var pausedUntil *time.Time
	err := a.db.QueryRow(ctx, `SELECT enabled, windows, paused_until FROM wifi_schedules WHERE ssid=$1`, ssid).
		Scan(&enabled, &winRaw, &pausedUntil)
	if err != nil {
		return false, nil, nil, err
	}
	var windows []wifiScheduleWindow
	_ = json.Unmarshal(winRaw, &windows)
	return enabled, windows, pausedUntil, nil
}

func (a *app) applyWifiSchedule(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_wifi_schedule") {
		return
	}
	ssid := r.PathValue("ssid")
	if !validSSID(ssid) {
		writeError(w, http.StatusBadRequest, "invalid SSID")
		return
	}
	enabled, windows, pausedUntil, err := a.loadStoredScheduleRow(r.Context(), ssid)
	if err != nil {
		if err == pgx.ErrNoRows {
			writeError(w, http.StatusNotFound, "save the schedule before applying it")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not read schedule")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	okCount, attempted, warns := a.pushWifiScheduleToSSIDDevices(r.Context(), ssid, user.ID, enabled, windows, pausedUntil, nil)
	if tx, err := a.db.Begin(r.Context()); err == nil {
		_ = insertAuditEvent(r.Context(), tx, user.ID, "wifi.schedule.apply", "wifi_schedule", ssid, map[string]any{"warnings": len(warns), "succeeded": okCount, "attempted": attempted})
		_ = tx.Commit(r.Context())
	}
	if attempted > 0 && okCount == 0 {
		writeError(w, http.StatusBadGateway, "could not apply schedule on any carrying access point")
		return
	}
	if len(warns) > 0 {
		log.Printf("wifi schedule apply warnings for ssid: %d", len(warns))
	}
	a.writeScheduleSingle(w, r, ssid, warns...)
}

func (a *app) deleteWifiSchedule(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "delete_wifi_schedule") {
		return
	}
	ssid := r.PathValue("ssid")
	if !validSSID(ssid) {
		writeError(w, http.StatusBadRequest, "invalid SSID")
		return
	}
	_, _, _, rowErr := a.loadStoredScheduleRow(r.Context(), ssid)
	if rowErr == pgx.ErrNoRows {
		a.writeScheduleSingle(w, r, ssid)
		return
	}
	if rowErr != nil {
		writeError(w, http.StatusInternalServerError, "could not read schedule")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	disable := false
	okCount, attempted, warns := a.pushWifiScheduleToSSIDDevices(r.Context(), ssid, user.ID, false, nil, nil, &disable)
	if attempted > 0 && okCount == 0 {
		writeError(w, http.StatusBadGateway, "could not remove schedule from any carrying access point")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove schedule")
		return
	}
	defer tx.Rollback(r.Context())
	_, _ = tx.Exec(r.Context(), `DELETE FROM wifi_schedules WHERE ssid=$1`, ssid)
	if err := setUserFact(r.Context(), tx, ufWifiSchedule, ssid, user.ID, true); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record schedule removal")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "wifi.schedule.delete", "wifi_schedule", ssid, map[string]any{"warnings": len(warns)}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not audit schedule removal")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove schedule")
		return
	}
	a.invalidateNetworkState()
	a.writeScheduleSingle(w, r, ssid, warns...)
}

func (a *app) pauseWifiSchedule(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "pause_wifi_schedule") {
		return
	}
	ssid := r.PathValue("ssid")
	if !validSSID(ssid) {
		writeError(w, http.StatusBadRequest, "invalid SSID")
		return
	}
	var in struct {
		DurationMinutes int    `json:"duration_minutes"`
		Until           string `json:"until"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid pause request")
		return
	}
	now := time.Now()
	var until time.Time
	switch {
	case in.Until != "":
		t, err := time.Parse(time.RFC3339, in.Until)
		if err != nil || !t.After(now.Add(5*time.Minute)) || t.After(now.Add(7*24*time.Hour)) {
			writeError(w, http.StatusBadRequest, "pause end time must be between 5 minutes and 7 days from now")
			return
		}
		until = t
	case in.DurationMinutes != 0:
		if in.DurationMinutes < 15 || in.DurationMinutes > 24*60 {
			writeError(w, http.StatusBadRequest, "pause duration must be between 15 minutes and 24 hours")
			return
		}
		until = now.Add(time.Duration(in.DurationMinutes) * time.Minute)
	default:
		until = now.Add(60 * time.Minute)
	}

	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not pause network")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `INSERT INTO wifi_schedules(ssid, enabled, windows, paused_until, updated_by, updated_at)
		VALUES($1, FALSE, '[]'::jsonb, $2, $3, NOW())
		ON CONFLICT (ssid) DO UPDATE SET paused_until=EXCLUDED.paused_until, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
		ssid, until, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save pause window")
		return
	}
	if err := setUserFact(r.Context(), tx, ufWifiSchedule, ssid, user.ID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record pause")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "wifi.schedule.pause", "wifi_schedule", ssid, map[string]any{"paused_until": until.UTC().Format(time.RFC3339)}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not audit pause")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not pause network")
		return
	}
	a.invalidateNetworkState()

	enabled, windows, pausedUntil, err := a.loadStoredScheduleRow(r.Context(), ssid)
	var warns []string
	if err == nil {
		disable := true
		okCount, attempted, wlist := a.pushWifiScheduleToSSIDDevices(r.Context(), ssid, user.ID, enabled, windows, pausedUntil, &disable)
		warns = wlist
		if attempted > 0 && okCount == 0 {
			_, _ = a.db.Exec(r.Context(), `UPDATE wifi_schedules SET paused_until=NULL WHERE ssid=$1`, ssid)
			writeError(w, http.StatusBadGateway, "could not pause network on any carrying access point")
			return
		}
	}
	a.writeScheduleSingle(w, r, ssid, warns...)
}

func (a *app) resumeWifiSchedule(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "resume_wifi_schedule") {
		return
	}
	ssid := r.PathValue("ssid")
	if !validSSID(ssid) {
		writeError(w, http.StatusBadRequest, "invalid SSID")
		return
	}
	_, _, pausedUntil, rowErr := a.loadStoredScheduleRow(r.Context(), ssid)
	if rowErr == pgx.ErrNoRows || (rowErr == nil && pausedUntil == nil) {
		a.writeScheduleSingle(w, r, ssid)
		return
	}
	if rowErr != nil {
		writeError(w, http.StatusInternalServerError, "could not read schedule")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not resume network")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `UPDATE wifi_schedules SET paused_until=NULL, updated_by=$2, updated_at=NOW() WHERE ssid=$1`, ssid, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not resume network")
		return
	}
	if err := setUserFact(r.Context(), tx, ufWifiSchedule, ssid, user.ID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record resume")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "wifi.schedule.resume", "wifi_schedule", ssid, map[string]any{}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not audit resume")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not resume network")
		return
	}
	a.invalidateNetworkState()

	enabled, windows, pausedUntil, err := a.loadStoredScheduleRow(r.Context(), ssid)
	enable := false
	var okCount, attempted int
	var warns []string
	if err == nil {
		okCount, attempted, warns = a.pushWifiScheduleToSSIDDevices(r.Context(), ssid, user.ID, enabled, windows, pausedUntil, &enable)
	} else {
		okCount, attempted, warns = a.pushWifiScheduleToSSIDDevices(r.Context(), ssid, user.ID, false, nil, nil, &enable)
	}
	if attempted > 0 && okCount == 0 {
		writeError(w, http.StatusBadGateway, "could not resume network on any carrying access point")
		return
	}
	a.writeScheduleSingle(w, r, ssid, warns...)
}
