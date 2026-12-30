package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

// usteer + 802.11k neighbour sharing HTTP handlers, store persistence, and daily auto-tune scheduler.

// usteerDeviceTimeout is each access point's own limit. It stays under the 5 minute route limit,
// and access points run side by side, so a hung one cannot use up another's time.
const usteerDeviceTimeout = 270 * time.Second

func (a *app) loadUsteerSettings(ctx context.Context) (usteerSettings, error) {
	s := defaultUsteerSettings()
	var updatedAt time.Time
	err := a.db.QueryRow(ctx, `SELECT enabled, band_steering, ask_to_move, hard_kick, hard_kick_acknowledged_at,
		auto_tune, roam_scan_snr, roam_trigger_snr, min_snr, band_steering_min_snr, updated_at, last_auto_tune_at
		FROM wifi_usteer_settings WHERE id=TRUE`).
		Scan(&s.Enabled, &s.BandSteering, &s.AskToMove, &s.HardKick, &s.HardKickAcknowledgedAt,
			&s.AutoTune, &s.RoamScanSNR, &s.RoamTriggerSNR, &s.MinSNR, &s.BandSteeringMinSNR, &updatedAt, &s.LastAutoTuneAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return s, nil
		}
		return s, err
	}
	s.UpdatedAt = &updatedAt
	return s, nil
}

func (a *app) deviceHasWifiRadios(ctx context.Context, deviceID string) bool {
	sc, ok, _ := a.stateConfigOf(ctx, deviceID)
	if ok {
		return len(wirelessRadios(sc.Cfg)) > 0
	}
	if a.db != nil {
		var noRadios bool
		err := a.db.QueryRow(ctx, `SELECT COALESCE(fields->>'no_wifi_radios', '') = 'true'
			FROM device_state WHERE device_id=$1 AND category='services' AND entity=$2 AND key='usteer'`,
			deviceID, entityUsteerSetup).Scan(&noRadios)
		if err == nil && noRadios {
			return false
		}
	}
	return true
}

func (a *app) loadUsteerDeviceSetups(ctx context.Context) ([]usteerDeviceSetup, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, COALESCE(s.status, 'pending'),
		COALESCE(s.usteer_installed, FALSE), COALESCE(s.usteer_running, FALSE),
		COALESCE(s.nrsyncd_installed, FALSE), COALESCE(s.nrsyncd_running, FALSE),
		COALESCE(s.config_applied, FALSE), COALESCE(s.detail, ''), s.checked_at, s.probed_at IS NOT NULL
		FROM devices d
		LEFT JOIN wifi_usteer_setup s ON s.device_id=d.id
		WHERE EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=d.id)
		  AND NOT d.wifi_absent
		ORDER BY CASE WHEN d.role='router' THEN 1 ELSE 0 END, d.name`)
	if err != nil {
		return nil, err
	}
	all := []usteerDeviceSetup{}
	for rows.Next() {
		var r usteerDeviceSetup
		if err := rows.Scan(&r.DeviceID, &r.DeviceName, &r.Status,
			&r.UsteerInstalled, &r.UsteerRunning, &r.NrsyncdInstalled, &r.NrsyncdRunning,
			&r.ConfigApplied, &r.Detail, &r.CheckedAt, &r.Known); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	out := make([]usteerDeviceSetup, 0, len(all))
	for _, r := range all {
		if !a.deviceHasWifiRadios(ctx, r.DeviceID) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (a *app) loadUsteerTuningHistory(ctx context.Context) ([]usteerTuningStep, error) {
	rows, err := a.db.Query(ctx, `SELECT id, source, setting, old_value, new_value, reason, trouble_before, status, undone_by_id, created_at
		FROM wifi_usteer_tuning_history ORDER BY created_at DESC, id DESC LIMIT 30`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []usteerTuningStep{}
	for rows.Next() {
		var s usteerTuningStep
		if err := rows.Scan(&s.ID, &s.Source, &s.Setting, &s.OldValue, &s.NewValue, &s.Reason, &s.TroubleBefore, &s.Status, &s.UndoneByID, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (a *app) loadLastUsteerPause(ctx context.Context) (*time.Time, string) {
	var at time.Time
	var raw []byte
	err := a.db.QueryRow(ctx, `SELECT created_at, details FROM audit_events
		WHERE action='wifi.usteer.auto_tune_paused' AND resource_type='wifi_usteer'
		ORDER BY created_at DESC LIMIT 1`).Scan(&at, &raw)
	if err != nil {
		return nil, ""
	}
	var det struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(raw, &det)
	return &at, det.Reason
}

func (a *app) buildUsteerState(ctx context.Context) (usteerStateResponse, error) {
	set, err := a.loadUsteerSettings(ctx)
	if err != nil {
		return usteerStateResponse{}, err
	}
	devices, err := a.loadUsteerDeviceSetups(ctx)
	if err != nil {
		return usteerStateResponse{}, err
	}
	history, err := a.loadUsteerTuningHistory(ctx)
	if err != nil {
		return usteerStateResponse{}, err
	}
	a.markUsteerWork(ctx, set, devices)
	resp := usteerStateResponse{Settings: set, Devices: devices, History: history}
	if set.Enabled {
		now := time.Now()
		pausedAt, pausedReason := a.loadLastUsteerPause(ctx)
		if !set.AutoTune && pausedAt != nil && (set.UpdatedAt == nil || pausedAt.Add(2*time.Second).After(*set.UpdatedAt)) {
			resp.AutoTunePaused = pausedReason
		}
		if in, err := a.loadLearnedInput(ctx, now); err == nil {
			resp.Suggestion = suggestUsteerTuning(in, set, latestAppliedTuneAt(history), now)
			if set.AutoTune {
				if paused, reason := shouldStopAutoTune(history, pausedAt, in, now); paused {
					resp.AutoTunePaused = reason
				}
			}
		}
	}
	return resp, nil
}

// markUsteerWork sets NeedsSetup and Needs11k from stored facts only. Anything unknown (offline
// device, no stored configuration, a read error) counts as work to do.
func (a *app) markUsteerWork(ctx context.Context, set usteerSettings, devices []usteerDeviceSetup) {
	ids := make([]string, len(devices))
	for i := range devices {
		devices[i].NeedsSetup, devices[i].Needs11k = true, true
		ids[i] = devices[i].DeviceID
	}
	configs, status, _ := a.loadStateConfigs(ctx, ids)
	if status != 0 {
		return
	}
	excluded, err := a.loadRoamingExcluded(ctx)
	if err != nil {
		return
	}
	steerOnly, err := a.usteerSteerOnly(ctx)
	if err != nil {
		return
	}
	vals := usteerConfigValues(set)
	for i := range devices {
		d := &devices[i]
		sc, ok := configs[d.DeviceID]
		if !ok {
			continue
		}
		var reachable bool
		if err := a.db.QueryRow(ctx, `SELECT status='online' FROM devices WHERE id=$1`, d.DeviceID).Scan(&reachable); err != nil || !reachable {
			continue
		}
		items, _ := build11kWirelessItems(sc.Cfg, a.deviceWifiPackageInfo(ctx, d.DeviceID).Variant, excluded)
		d.Needs11k = len(items) > 0
		d.NeedsSetup = !d.Known || d.Status != "ok" || !d.UsteerRunning || !d.NrsyncdRunning ||
			!usteerConfigMatches(sc.Cfg, vals, steerOnly)
	}
}

func (a *app) getWifiUsteer(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_wifi_usteer") {
		return
	}
	resp, err := a.buildUsteerState(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load usteer steering settings")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

type usteerSettingsPutRequest struct {
	Enabled            bool `json:"enabled"`
	BandSteering       bool `json:"band_steering"`
	AskToMove          bool `json:"ask_to_move"`
	HardKick           bool `json:"hard_kick"`
	AcknowledgeKick    bool `json:"acknowledge_hard_kick"`
	AutoTune           bool `json:"auto_tune"`
	RoamScanSNR        int  `json:"roam_scan_snr"`
	RoamTriggerSNR     int  `json:"roam_trigger_snr"`
	MinSNR             int  `json:"min_snr"`
	BandSteeringMinSNR int  `json:"band_steering_min_snr"`
}

func (a *app) putWifiUsteer(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_wifi_usteer") {
		return
	}
	var in usteerSettingsPutRequest
	if err := decodeJSONBody(w, r, 16*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid usteer settings")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save usteer settings")
		return
	}
	defer tx.Rollback(r.Context())

	var curHardKick bool
	var curAckAt *time.Time
	if err := tx.QueryRow(r.Context(), `SELECT hard_kick, hard_kick_acknowledged_at FROM wifi_usteer_settings WHERE id=TRUE FOR UPDATE`).
		Scan(&curHardKick, &curAckAt); err != nil && err != pgx.ErrNoRows {
		writeError(w, http.StatusInternalServerError, "could not read usteer settings")
		return
	}
	ack := in.AcknowledgeKick || (curHardKick && curAckAt != nil)
	next := usteerSettings{
		Enabled:            in.Enabled,
		BandSteering:       in.BandSteering,
		AskToMove:          in.AskToMove,
		HardKick:           in.HardKick,
		AutoTune:           in.AutoTune,
		RoamScanSNR:        in.RoamScanSNR,
		RoamTriggerSNR:     in.RoamTriggerSNR,
		MinSNR:             in.MinSNR,
		BandSteeringMinSNR: in.BandSteeringMinSNR,
	}
	if msg := validateUsteerSettings(next, ack); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	switch {
	case !in.HardKick:
		_, err = tx.Exec(r.Context(), `UPDATE wifi_usteer_settings SET
			enabled=$1, band_steering=$2, ask_to_move=$3, hard_kick=FALSE,
			hard_kick_acknowledged_by=NULL, hard_kick_acknowledged_at=NULL,
			auto_tune=$4, roam_scan_snr=$5, roam_trigger_snr=$6, min_snr=$7, band_steering_min_snr=$8,
			updated_by=$9, updated_at=NOW() WHERE id=TRUE`,
			in.Enabled, in.BandSteering, in.AskToMove,
			in.AutoTune, in.RoamScanSNR, in.RoamTriggerSNR, in.MinSNR, in.BandSteeringMinSNR, user.ID)
	case in.AcknowledgeKick && (curAckAt == nil || !curHardKick):
		_, err = tx.Exec(r.Context(), `UPDATE wifi_usteer_settings SET
			enabled=$1, band_steering=$2, ask_to_move=$3, hard_kick=TRUE,
			hard_kick_acknowledged_by=$4, hard_kick_acknowledged_at=NOW(),
			auto_tune=$5, roam_scan_snr=$6, roam_trigger_snr=$7, min_snr=$8, band_steering_min_snr=$9,
			updated_by=$4, updated_at=NOW() WHERE id=TRUE`,
			in.Enabled, in.BandSteering, in.AskToMove, user.ID,
			in.AutoTune, in.RoamScanSNR, in.RoamTriggerSNR, in.MinSNR, in.BandSteeringMinSNR)
	default:
		_, err = tx.Exec(r.Context(), `UPDATE wifi_usteer_settings SET
			enabled=$1, band_steering=$2, ask_to_move=$3, hard_kick=TRUE,
			auto_tune=$4, roam_scan_snr=$5, roam_trigger_snr=$6, min_snr=$7, band_steering_min_snr=$8,
			updated_by=$9, updated_at=NOW() WHERE id=TRUE`,
			in.Enabled, in.BandSteering, in.AskToMove,
			in.AutoTune, in.RoamScanSNR, in.RoamTriggerSNR, in.MinSNR, in.BandSteeringMinSNR, user.ID)
	}
	if err == nil {
		err = setUserFact(r.Context(), tx, ufWifiUsteer, "settings", user.ID, false)
	}
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "wifi.usteer.settings", "wifi_usteer", "global", map[string]any{
			"enabled": in.Enabled, "band_steering": in.BandSteering, "ask_to_move": in.AskToMove,
			"hard_kick": in.HardKick, "auto_tune": in.AutoTune,
			"roam_scan_snr": in.RoamScanSNR, "roam_trigger_snr": in.RoamTriggerSNR,
			"min_snr": in.MinSNR, "band_steering_min_snr": in.BandSteeringMinSNR,
		})
	}
	if err != nil || tx.Commit(r.Context()) != nil {
		writeError(w, http.StatusInternalServerError, "could not save usteer settings")
		return
	}
	a.invalidateNetworkState()
	resp, err := a.buildUsteerState(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "saved settings, could not reload state")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *app) saveUsteerDeviceSetup(ctx context.Context, setup usteerDeviceSetup) {
	_, _ = a.db.Exec(ctx, `INSERT INTO wifi_usteer_setup(device_id, status, usteer_installed, usteer_running, nrsyncd_installed, nrsyncd_running, config_applied, detail, checked_at, probed_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,NOW(),NOW())
		ON CONFLICT (device_id) DO UPDATE SET
			status=EXCLUDED.status, usteer_installed=EXCLUDED.usteer_installed, usteer_running=EXCLUDED.usteer_running,
			nrsyncd_installed=EXCLUDED.nrsyncd_installed, nrsyncd_running=EXCLUDED.nrsyncd_running,
			config_applied=EXCLUDED.config_applied, detail=EXCLUDED.detail, checked_at=NOW(), probed_at=NOW()`,
		setup.DeviceID, setup.Status, setup.UsteerInstalled, setup.UsteerRunning,
		setup.NrsyncdInstalled, setup.NrsyncdRunning, setup.ConfigApplied, setup.Detail)
}

// saveUsteerFailure records a run that got no answer from the device. It keeps the last read
// installed and running flags: a timeout does not mean the packages are gone.
func (a *app) saveUsteerFailure(ctx context.Context, deviceID, detail string) {
	_, _ = a.db.Exec(ctx, `INSERT INTO wifi_usteer_setup(device_id, status, detail, checked_at)
		VALUES($1,'failed',$2,NOW())
		ON CONFLICT (device_id) DO UPDATE SET status='failed', detail=EXCLUDED.detail, checked_at=NOW()`,
		deviceID, detail)
}

// noteUsteerUnread stops a device that could not be read from still showing "Ready". The next
// good read brings "Ready" back (ingestUsteerState).
func (a *app) noteUsteerUnread(ctx context.Context, deviceID string) {
	if a.db == nil {
		return
	}
	_, _ = a.db.Exec(ctx, `UPDATE wifi_usteer_setup SET status='failed',
		detail='Could not read this device on the last check.', checked_at=NOW()
		WHERE device_id=$1 AND status='ok'`, deviceID)
}

// ingestUsteerState stores what a read-only probe found. A set-up device that stopped running
// becomes partial; one that runs with its config applied clears an earlier failure.
func (a *app) ingestUsteerState(ctx context.Context, source, deviceID string, got usteerDeviceSetup) {
	_, err := a.db.Exec(ctx, `INSERT INTO wifi_usteer_setup AS s(device_id, status, usteer_installed, usteer_running, nrsyncd_installed, nrsyncd_running, checked_at, probed_at)
		VALUES($1,'pending',$2,$3,$4,$5,NOW(),NOW())
		ON CONFLICT (device_id) DO UPDATE SET
			usteer_installed=EXCLUDED.usteer_installed, usteer_running=EXCLUDED.usteer_running,
			nrsyncd_installed=EXCLUDED.nrsyncd_installed, nrsyncd_running=EXCLUDED.nrsyncd_running,
			status=CASE WHEN s.config_applied AND EXCLUDED.usteer_running AND EXCLUDED.nrsyncd_running THEN 'ok'
				WHEN s.status='ok' THEN 'partial' ELSE s.status END,
			detail=CASE WHEN s.config_applied AND EXCLUDED.usteer_running AND EXCLUDED.nrsyncd_running
					THEN 'usteer and 802.11k neighbour sync (nrsyncd) are installed and running.'
				WHEN s.status='ok' THEN 'usteer or 802.11k neighbour sync is no longer running.' ELSE s.detail END,
			checked_at=NOW(), probed_at=NOW()`,
		deviceID, got.UsteerInstalled, got.UsteerRunning, got.NrsyncdInstalled, got.NrsyncdRunning)
	if err != nil {
		log.Printf("usteer state not stored for device %s: %v", deviceID, err)
		return
	}
	a.ingestNeighSync(ctx, source, deviceID, got.NrsyncdRunning, nil)
}

// probeUsteerState reads the state on a fresh session, after a setup run that gave no answer.
func (a *app) probeUsteerState(ctx context.Context, source, deviceID string, target deviceTarget) {
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*healthCheckTimeout)
	defer cancel()
	session, err := openDeviceSession(pctx, target, healthCheckTimeout)
	if err != nil {
		return
	}
	defer session.Close()
	if res := session.run(usteerStateOperation); res.Status == "ok" {
		if got, ok := parseUsteerState(res.Output); ok {
			a.ingestUsteerState(pctx, source, deviceID, got)
		}
	}
}

func (a *app) checkUsteerDeviceIdle(ctx context.Context, deviceID string) string {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "could not check device state"
	}
	defer tx.Rollback(ctx)
	msg, err := claimDevice(ctx, tx, deviceID, nil)
	if errors.Is(err, pgx.ErrNoRows) {
		return "device not found"
	}
	if err != nil {
		return "could not check device state"
	}
	return msg
}

var nrsyncdFetchClient = &http.Client{
	Timeout: 45 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects fetching nrsyncd")
		}
		if !nrsyncdRedirectAllowed(req.URL) {
			return errors.New("refused redirect away from GitHub while fetching nrsyncd")
		}
		return nil
	},
}

func nrsyncdRedirectAllowed(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && (u.Host == "github.com" || u.Host == "codeload.github.com" || strings.HasSuffix(u.Host, ".githubusercontent.com"))
}

func fetchPinnedNrsyncdTarball(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	if client == nil {
		client = nrsyncdFetchClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errors.New("invalid nrsyncd download URL")
	}
	req.Header.Set("User-Agent", "OpenManage")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("could not download pinned nrsyncd v" + nrsyncdVersion + " from GitHub")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned HTTP %d for pinned nrsyncd v%s", resp.StatusCode, nrsyncdVersion)
	}
	if resp.ContentLength > nrsyncdMaxTarBytes {
		return nil, errors.New("downloaded nrsyncd archive exceeds 2 MiB limit")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, nrsyncdMaxTarBytes+1))
	if err != nil {
		return nil, errors.New("interrupted while downloading pinned nrsyncd archive")
	}
	if err := verifyPinnedNrsyncdTarball(data); err != nil {
		return nil, err
	}
	return data, nil
}

func (a *app) installConfirmedNrsyncdSource(ctx context.Context, session *deviceSession, _ string) (bool, string) {
	if a.db == nil {
		return false, ""
	}
	envRes := session.run(usteerPkgEnvOperation)
	if envRes.Status != "ok" {
		return false, ""
	}
	pm, arch := parseUsteerPkgEnv(envRes.Output)
	wantFmt := usteerPkgFormatForPM(pm)
	if wantFmt == "" {
		return false, ""
	}

	rows, err := a.db.Query(ctx, `SELECT id, name, version, arch, format, sha256, status, confirmed_at
		FROM package_sources
		WHERE name = 'nrsyncd' AND status = 'confirmed' AND format = $1
		ORDER BY confirmed_at DESC NULLS LAST, id DESC`, wantFmt)
	if err != nil {
		return false, ""
	}
	var candidates []packageSource
	for rows.Next() {
		var s packageSource
		if err := rows.Scan(&s.ID, &s.Name, &s.Version, &s.Arch, &s.Format, &s.SHA256, &s.Status, &s.ConfirmedAt); err != nil {
			rows.Close()
			return false, ""
		}
		candidates = append(candidates, s)
	}
	if rows.Err() != nil {
		rows.Close()
		return false, ""
	}
	rows.Close()

	src, ok := selectConfirmedNrsyncdSource(candidates, pm, arch)
	if !ok {
		return false, ""
	}
	format, ok := installFormats[src.Format]
	if !ok {
		return false, ""
	}

	var file []byte
	if err := a.db.QueryRow(ctx, `SELECT file FROM package_sources WHERE id = $1 AND status = 'confirmed' AND sha256 = $2`, src.ID, src.SHA256).Scan(&file); err != nil {
		return false, "could not load confirmed nrsyncd package source"
	}

	session.runWriteRaw(opPackageCleanup, nil)
	defer session.runWriteRaw(opPackageCleanup, nil)

	if res := session.runWriteRaw(format.stage, file); res.Status != "ok" {
		return false, "could not stage confirmed nrsyncd package: " + res.Error
	}
	hashRes := session.runWriteRaw(format.hash, nil)
	if hashRes.Status != "ok" || !strings.HasPrefix(strings.TrimSpace(hashRes.Output), src.SHA256) {
		return false, "staged nrsyncd package hash mismatch"
	}
	if instRes := session.runWriteRaw(format.install, nil); instRes.Status != "ok" {
		return false, "confirmed nrsyncd package install failed: " + instRes.Error
	}
	return true, ""
}

func installPinnedNrsyncd(ctx context.Context, session *deviceSession) (bool, string) {
	data, err := fetchPinnedNrsyncdTarball(ctx, nrsyncdFetchClient, nrsyncdPinnedURL)
	if err != nil {
		return false, err.Error()
	}
	defer session.runWriteRaw(opNrsyncdCleanup, nil)

	if res := session.runWriteRaw(opNrsyncdStage, data); res.Status != "ok" {
		return false, "could not stage pinned nrsyncd archive: " + res.Error
	}
	if res := session.runWriteRaw(opNrsyncdInstall, nil); res.Status != "ok" {
		return false, "pinned nrsyncd install failed: " + res.Error
	}
	return true, ""
}

// usteerNoNetwork is a name no network has: with every network marked, an empty list would
// mean "steer all".
const usteerNoNetwork = "openmanage-no-steering"

// usteerSteerOnly is the networks usteer may steer, or nil when none is marked.
func (a *app) usteerSteerOnly(ctx context.Context) ([]string, error) {
	excluded, err := a.loadRoamingExcluded(ctx)
	if err != nil || len(excluded) == 0 {
		return nil, err
	}
	key, err := encryptionKey()
	if err != nil {
		return nil, err
	}
	devices, status, msg := a.loadRoamingDevices(ctx, key)
	if status != 0 {
		return nil, errors.New(msg)
	}
	return steerableSSIDs(devices, excluded), nil
}

func steerableSSIDs(devices []roamingDevice, excluded map[string]bool) []string {
	seen := map[string]bool{}
	for _, d := range devices {
		for _, sec := range apNetworks(d.Cfg) {
			if ssid := d.Cfg["wireless."+sec+".ssid"]; ssid != "" && !excluded[ssid] {
				seen[ssid] = true
			}
		}
	}
	if len(seen) == 0 {
		return []string{usteerNoNetwork}
	}
	return advisorKeys(seen)
}

func (a *app) setupOneUsteerDevice(ctx context.Context, deviceID, name, source, userID string, set usteerSettings) (usteerDeviceSetup, error) {
	now := time.Now().UTC()
	setup := usteerDeviceSetup{DeviceID: deviceID, DeviceName: name, Status: "failed", CheckedAt: &now}
	if busyMsg := a.checkUsteerDeviceIdle(ctx, deviceID); busyMsg != "" {
		setup.Detail = "Skipped: " + busyMsg + "."
		a.saveUsteerFailure(ctx, deviceID, setup.Detail)
		return setup, errors.New(setup.Detail)
	}
	dctx, cancel := context.WithTimeout(ctx, usteerDeviceTimeout)
	defer cancel()
	jobStep(ctx, deviceID, "Connecting")

	target, err := a.loadDeviceTarget(dctx, deviceID)
	if err != nil {
		_, setup.Detail = targetError(err)
		a.saveUsteerFailure(ctx, deviceID, setup.Detail)
		return setup, errors.New(setup.Detail)
	}
	session, err := openDeviceSession(dctx, target, 45*time.Second)
	if err != nil {
		setup.Detail = "Could not open a verified SSH session to the device."
		a.saveUsteerFailure(ctx, deviceID, setup.Detail)
		return setup, errors.New(setup.Detail)
	}
	defer session.Close()

	steerOnly, err := a.usteerSteerOnly(dctx)
	if err != nil {
		setup.Detail = "Could not read the networks marked \"Never add roaming\"."
		a.saveUsteerDeviceSetup(ctx, setup)
		return setup, errors.New(setup.Detail)
	}
	jobStep(ctx, deviceID, "Installing and setting up usteer and nrsyncd")
	op := usteerSetupOperation(usteerConfigValues(set), steerOnly...)
	res := session.runWriteFixed(op)
	if res.Status != "ok" {
		setup.Detail = res.Error
		if setup.Detail == "" {
			setup.Detail = "usteer setup command failed."
		}
		if step := usteerStepWords(res.Output); step != "" {
			setup.Detail += " while " + step
		}
		a.saveUsteerFailure(context.WithoutCancel(ctx), deviceID, setup.Detail)
		a.probeUsteerState(ctx, source, deviceID, target)
		return setup, errors.New(setup.Detail)
	}

	parsed := parseUsteerSetupOutput(res.Output)
	// nrsyncd comes from the server, so it installs without the feed when its
	// dependencies are already on the device.
	if !parsed.NoWifiRadios && !parsed.NrsyncdInstalled {
		jobStep(ctx, deviceID, "Installing nrsyncd")
		installed, reason := a.installConfirmedNrsyncdSource(dctx, session, deviceID)
		if !installed && reason == "" {
			installed, reason = installPinnedNrsyncd(dctx, session)
		}
		if installed {
			if reRes := session.runWriteFixed(op); reRes.Status == "ok" {
				parsed = parseUsteerSetupOutput(reRes.Output)
			} else if reRes.Error != "" {
				parsed.Detail = reRes.Error
			}
		} else if reason != "" {
			parsed.Detail = strings.TrimSuffix(parsed.Detail, ".") + " (" + reason + ")."
		}
	}
	parsed.DeviceID = deviceID
	parsed.DeviceName = name
	checkedAt := time.Now().UTC()
	parsed.CheckedAt = &checkedAt
	setup = parsed
	if setup.NoWifiRadios {
		_, _ = a.db.Exec(ctx, `DELETE FROM wifi_usteer_setup WHERE device_id=$1`, deviceID)
		a.ingestRecords(ctx, source, deviceID, recordWrite{
			Records: []deviceRecord{{
				Category: "services",
				Entity:   entityUsteerSetup,
				Key:      "usteer",
				Fields:   map[string]string{"no_wifi_radios": "true"},
			}},
			Replace:   func(c, e string) bool { return c == "services" && e == entityUsteerSetup },
			OwnChange: true,
		})
		return setup, nil
	}
	jobStep(ctx, deviceID, "Checking the result")
	if setup.ConfigApplied {
		// Read back the live export as OpenManage's own change so the outside-change check
		// never flags /etc/config/usteer drift on the next status poll.
		exp := session.run(withTimeout(10*time.Second, settingsExportOperation))
		if exp.Status == "ok" {
			a.ingestLiveExport(ctx, ingestSourceApply, deviceID, userID, true, exp.Output)
		}
	}

	// Record both services/usteer setup and wifi/neighbour sync in the device-data store.
	a.ingestNeighSync(ctx, source, deviceID, setup.NrsyncdRunning, nil)
	a.ingestRecords(ctx, source, deviceID, recordWrite{
		Records: []deviceRecord{{
			Category: "services",
			Entity:   entityUsteerSetup,
			Key:      "usteer",
			Fields: map[string]string{
				"status":            setup.Status,
				"usteer_installed":  strconv.FormatBool(setup.UsteerInstalled),
				"usteer_running":    strconv.FormatBool(setup.UsteerRunning),
				"nrsyncd_installed": strconv.FormatBool(setup.NrsyncdInstalled),
				"nrsyncd_running":   strconv.FormatBool(setup.NrsyncdRunning),
				"umdns_running":     strconv.FormatBool(setup.UmdnsRunning),
				"config_applied":    strconv.FormatBool(setup.ConfigApplied),
			},
		}},
		Replace:   func(c, e string) bool { return c == "services" && e == entityUsteerSetup },
		OwnChange: true,
	})
	a.saveUsteerDeviceSetup(ctx, setup)
	if setup.Status != "ok" {
		return setup, errors.New(setup.Detail)
	}
	return setup, nil
}

// eachInParallel runs fn(0..n-1) side by side and waits for all of them.
func eachInParallel(n int, fn func(int)) {
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { fn(i) })
	}
	wg.Wait()
}

func (a *app) pushUsteerConfigToDevices(ctx context.Context, source, userID string, set usteerSettings) string {
	setups, err := a.loadUsteerDeviceSetups(ctx)
	if err != nil {
		return "Saved in OpenManage, but could not load access points to update."
	}
	var failed []string
	setups = slices.DeleteFunc(setups, func(d usteerDeviceSetup) bool { return !d.UsteerInstalled })
	errs := make([]error, len(setups))
	eachInParallel(len(setups), func(i int) {
		_, errs[i] = a.setupOneUsteerDevice(ctx, setups[i].DeviceID, setups[i].DeviceName, source, userID, set)
	})
	for i, d := range setups {
		if errs[i] != nil {
			failed = append(failed, d.DeviceName)
		}
	}
	if len(failed) > 0 {
		return "Updated settings in OpenManage, but could not push to: " + strings.Join(failed, ", ") + ". Check per-device status and retry."
	}
	return ""
}

func (a *app) apply11kWirelessOptIn(ctx context.Context, deviceID, userID string) (string, error) {
	key, err := encryptionKey()
	if err != nil {
		return "", nil
	}
	_, cfg, err := readDeviceUCIExport(ctx, a, deviceID)
	if err != nil {
		return "", err
	}
	wpad := a.deviceWifiPackageInfo(ctx, deviceID).Variant
	excluded, err := a.loadRoamingExcluded(ctx)
	if err != nil {
		return "", err
	}
	inputs, notes := build11kWirelessItems(cfg, wpad, excluded)
	if len(inputs) == 0 {
		return strings.Join(notes, " "), nil
	}
	items, _, msg := buildConfigBatchItemsWithSections(cfg, nil, inputs)
	if msg != "" || len(items) == 0 {
		return strings.Join(notes, " "), nil
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	rec, err := insertConfigBatchPreview(ctx, tx, userID, deviceID, items, settingsVersionMap(cfg, key), true)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	batch, code, errMsg := a.executeConfigChangeBatchSecrets(ctx, deviceID, rec.ID, userID, nil)
	if code != 0 {
		return "", errors.New(errMsg)
	}
	if batch.Status != "applied" {
		return "", errors.New(batch.Detail)
	}
	return strings.Join(notes, " "), nil
}

func (a *app) setupWifiUsteer(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "setup_wifi_usteer") {
		return
	}
	var in struct {
		DeviceID                 string `json:"device_id"`
		ApplyWireless11k         bool   `json:"apply_wireless_11k"`
		AcknowledgeWirelessOptIn bool   `json:"acknowledge_wireless_opt_in"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
	}
	if in.ApplyWireless11k && !in.AcknowledgeWirelessOptIn {
		writeError(w, http.StatusBadRequest, "confirm the opt-in acknowledgement before updating 802.11k/v on wireless interfaces")
		return
	}
	if in.DeviceID != "" && !validUUID(in.DeviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	set, err := a.loadUsteerSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read usteer settings")
		return
	}
	if !set.Enabled {
		writeError(w, http.StatusBadRequest, "enable usteer steering first")
		return
	}
	if in.DeviceID == "" && a.optimizeChangeRunning(r.Context()) {
		writeError(w, http.StatusConflict, "another Wi-Fi optimization run is already in progress")
		return
	}

	type devRow struct{ ID, Name string }
	var targets []devRow
	if in.DeviceID != "" {
		var name string
		if err := a.db.QueryRow(r.Context(), `SELECT name FROM devices WHERE id=$1 AND EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=devices.id) AND NOT wifi_absent`, in.DeviceID).Scan(&name); err != nil {
			writeError(w, http.StatusNotFound, "enrolled device not found")
			return
		}
		if !a.deviceHasWifiRadios(r.Context(), strings.ToLower(in.DeviceID)) {
			writeError(w, http.StatusBadRequest, "this device has no Wi-Fi radios")
			return
		}
		targets = append(targets, devRow{ID: strings.ToLower(in.DeviceID), Name: name})
	} else {
		rows, err := a.db.Query(r.Context(), `SELECT id::text, name FROM devices WHERE EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=devices.id) AND NOT wifi_absent ORDER BY CASE WHEN role='router' THEN 1 ELSE 0 END, name`)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load devices")
			return
		}
		var rawDevs []devRow
		for rows.Next() {
			var d devRow
			if err := rows.Scan(&d.ID, &d.Name); err != nil {
				rows.Close()
				writeError(w, http.StatusInternalServerError, "could not load devices")
				return
			}
			rawDevs = append(rawDevs, d)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not load devices")
			return
		}
		rows.Close()
		for _, d := range rawDevs {
			if !a.deviceHasWifiRadios(r.Context(), d.ID) {
				continue
			}
			targets = append(targets, d)
		}
	}

	user := r.Context().Value(userContextKey).(authUser)
	var failed []string
	var notes []string
	progress := make([]jobDevice, len(targets))
	for i, d := range targets {
		progress[i] = jobDevice{ID: d.ID, Name: d.Name}
	}
	job, err := a.startLongJob(r.Context(), "usteer_setup", in.DeviceID, progress)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	defer job.finish()
	// Leaving the page must not cancel the work: keep the route's time limit only.
	ctx, cancel := outlivingBrowser(r.Context())
	defer cancel()
	r = r.WithContext(ctx)
	setups := make([]usteerDeviceSetup, len(targets))
	errs := make([]error, len(targets))
	eachInParallel(len(targets), func(i int) {
		id := targets[i].ID
		setups[i], errs[i] = a.setupOneUsteerDevice(withJobStep(ctx, job), id, targets[i].Name, ingestSourceManual, user.ID, set)
		// Show each result as soon as its access point finishes.
		switch {
		case setups[i].NoWifiRadios:
			job.done(id, "skipped", "No Wi-Fi radios.")
		case in.ApplyWireless11k && (errs[i] == nil || usteerRunsDespite(setups[i])):
			job.step(id, "Waiting to turn on 802.11k/v")
		case errs[i] != nil:
			job.done(id, "failed", setups[i].Detail)
		default:
			job.done(id, "ok", "")
		}
	})
	// The 802.11k/v edits reload Wi-Fi, so they stay one access point at a time.
	for i, d := range targets {
		setup, err := setups[i], errs[i]
		if setup.NoWifiRadios {
			continue
		}
		if err != nil {
			failed = append(failed, d.Name)
			if !usteerRunsDespite(setup) {
				continue
			}
		}
		if in.ApplyWireless11k {
			job.step(d.ID, "Turning on 802.11k/v")
			note, err := a.apply11kWirelessOptIn(r.Context(), d.ID, user.ID)
			if err != nil {
				failed = append(failed, d.Name)
				job.done(d.ID, "failed", "Could not turn on 802.11k/v: "+err.Error())
				continue
			} else if note != "" {
				notes = append(notes, d.Name+": "+note)
			}
			if setup.Status == "ok" {
				job.done(d.ID, "ok", "")
			} else {
				job.done(d.ID, "failed", setup.Detail)
			}
		}
	}
	if tx, err := a.db.Begin(r.Context()); err == nil {
		_ = insertAuditEvent(r.Context(), tx, user.ID, "wifi.usteer.setup", "wifi_usteer", "setup", map[string]any{
			"devices": len(targets), "device_id": in.DeviceID, "apply_wireless_11k": in.ApplyWireless11k, "failed": failed,
		})
		_ = tx.Commit(r.Context())
	}
	resp, err := a.buildUsteerState(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "setup finished, could not reload state")
		return
	}
	if len(failed) > 0 {
		resp.Warning = "Setup incomplete on: " + strings.Join(failed, ", ") + "."
	} else if len(notes) > 0 {
		resp.Warning = strings.Join(notes, " ")
	}
	writeJSON(w, http.StatusOK, resp)
}

type statusErr struct {
	code int
	msg  string
}

func (e *statusErr) Error() string { return e.msg }

// revertAutoTuneStep puts the old value back after a step made roaming worse, and marks the
// step undone. Best effort: if it fails the pause still happens and the person can undo by hand.
func (a *app) revertAutoTuneStep(ctx context.Context, step usteerTuningStep) {
	old, err := strconv.Atoi(step.OldValue)
	if err != nil {
		return
	}
	if _, err := a.applyUsteerTuneStep(ctx, "", "undo", step.Setting, old, "Auto-tune put the previous value back because roaming trouble rose", true); err != nil {
		log.Printf("usteer auto-tune revert failed: %v", err)
		return
	}
	_, _ = a.db.Exec(ctx, `UPDATE wifi_usteer_tuning_history SET status='undone',
		undone_by_id=(SELECT MAX(id) FROM wifi_usteer_tuning_history WHERE source='undo') WHERE id=$1 AND status='applied'`, step.ID)
}

func (a *app) applyUsteerTuneStep(ctx context.Context, userID, source, setting string, nextVal int, reason string, pushDevices bool) (string, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	set := defaultUsteerSettings()
	var updatedAt time.Time
	err = tx.QueryRow(ctx, `SELECT enabled, band_steering, ask_to_move, hard_kick, hard_kick_acknowledged_at,
		auto_tune, roam_scan_snr, roam_trigger_snr, min_snr, band_steering_min_snr, updated_at, last_auto_tune_at
		FROM wifi_usteer_settings WHERE id=TRUE FOR UPDATE`).
		Scan(&set.Enabled, &set.BandSteering, &set.AskToMove, &set.HardKick, &set.HardKickAcknowledgedAt,
			&set.AutoTune, &set.RoamScanSNR, &set.RoamTriggerSNR, &set.MinSNR, &set.BandSteeringMinSNR, &updatedAt, &set.LastAutoTuneAt)
	if err != nil {
		return "", err
	}
	set.UpdatedAt = &updatedAt

	if !set.Enabled {
		return "", &statusErr{http.StatusBadRequest, "enable usteer steering before tuning thresholds"}
	}
	if source == "auto_tune" && !set.AutoTune {
		return "", &statusErr{http.StatusConflict, "auto-tune was turned off before the step could apply"}
	}
	oldVal, errMsg := applyUsteerSettingValue(&set, setting, nextVal)
	if errMsg != "" {
		return "", &statusErr{http.StatusBadRequest, errMsg}
	}

	var troubleBefore *float64
	if in, lerr := a.loadLearnedInput(ctx, time.Now()); lerr == nil {
		m := learnedMeasure(in.Advisor, time.Now().Add(-learnedBeforeWindow), time.Now())
		if m.Days > 0 {
			v := m.TroublePerDay
			troubleBefore = &v
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE wifi_usteer_settings SET roam_scan_snr=$1, roam_trigger_snr=$2, band_steering_min_snr=$3,
		updated_by=NULLIF($4,'')::uuid, updated_at=NOW(),
		last_auto_tune_at=CASE WHEN $5='auto_tune' THEN NOW() ELSE last_auto_tune_at END
		WHERE id=TRUE`, set.RoamScanSNR, set.RoamTriggerSNR, set.BandSteeringMinSNR, userID, source); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO wifi_usteer_tuning_history(source, setting, old_value, new_value, reason, trouble_before, status, created_by)
		VALUES($1,$2,$3,$4,$5,$6,'applied',NULLIF($7,'')::uuid)`,
		source, setting, strconv.Itoa(oldVal), strconv.Itoa(nextVal), reason, troubleBefore, userID); err != nil {
		return "", err
	}
	if err := setUserFact(ctx, tx, ufWifiUsteer, "settings", userID, false); err != nil {
		return "", err
	}
	if err := insertAuditEvent(ctx, tx, userID, "wifi.usteer.tune", "wifi_usteer", setting, map[string]any{
		"source": source, "old_value": oldVal, "new_value": nextVal,
	}); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	a.invalidateNetworkState()

	if pushDevices {
		ingestSrc := ingestSourceManual
		if source == "auto_tune" {
			ingestSrc = ingestSourceScheduled
		}
		return a.pushUsteerConfigToDevices(ctx, ingestSrc, userID, set), nil
	}
	return "", nil
}

func (a *app) applyWifiUsteerTune(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_wifi_usteer_tune") {
		return
	}
	var in struct {
		Setting  string `json:"setting"`
		NewValue int    `json:"new_value"`
		Reason   string `json:"reason"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid tuning request")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	warn, err := a.applyUsteerTuneStep(r.Context(), user.ID, "suggestion", in.Setting, in.NewValue, in.Reason, true)
	if err != nil {
		if se, ok := err.(*statusErr); ok {
			writeError(w, se.code, se.msg)
			return
		}
		writeError(w, http.StatusInternalServerError, "could not apply tuning step")
		return
	}
	resp, err := a.buildUsteerState(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "applied tuning step, could not reload state")
		return
	}
	resp.Warning = warn
	writeJSON(w, http.StatusOK, resp)
}

func (a *app) undoWifiUsteerTune(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "undo_wifi_usteer_tune") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid tuning step ID")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not undo tuning step")
		return
	}
	defer tx.Rollback(r.Context())

	set := defaultUsteerSettings()
	var updatedAt time.Time
	err = tx.QueryRow(r.Context(), `SELECT enabled, band_steering, ask_to_move, hard_kick, hard_kick_acknowledged_at,
		auto_tune, roam_scan_snr, roam_trigger_snr, min_snr, band_steering_min_snr, updated_at, last_auto_tune_at
		FROM wifi_usteer_settings WHERE id=TRUE FOR UPDATE`).
		Scan(&set.Enabled, &set.BandSteering, &set.AskToMove, &set.HardKick, &set.HardKickAcknowledgedAt,
			&set.AutoTune, &set.RoamScanSNR, &set.RoamTriggerSNR, &set.MinSNR, &set.BandSteeringMinSNR, &updatedAt, &set.LastAutoTuneAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read usteer settings")
		return
	}
	set.UpdatedAt = &updatedAt
	if !set.Enabled {
		writeError(w, http.StatusBadRequest, "enable usteer steering before undoing a threshold change")
		return
	}

	var step usteerTuningStep
	err = tx.QueryRow(r.Context(), `SELECT id, source, setting, old_value, new_value, status, created_at
		FROM wifi_usteer_tuning_history WHERE id=$1 FOR UPDATE`, id).
		Scan(&step.ID, &step.Source, &step.Setting, &step.OldValue, &step.NewValue, &step.Status, &step.CreatedAt)
	if err != nil {
		writeError(w, http.StatusNotFound, "tuning step not found")
		return
	}
	if step.Source == "undo" {
		writeError(w, http.StatusBadRequest, "undo steps cannot be undone")
		return
	}
	if step.Status != "applied" {
		writeError(w, http.StatusConflict, "only applied tuning steps can be undone")
		return
	}
	var hasNewer bool
	if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM wifi_usteer_tuning_history WHERE id>$1 AND status='applied')`, step.ID).
		Scan(&hasNewer); err != nil {
		writeError(w, http.StatusInternalServerError, "could not verify tuning history")
		return
	}
	if hasNewer {
		writeError(w, http.StatusConflict, "a newer tuning step exists; undo the latest applied step instead")
		return
	}
	if updatedAt.After(step.CreatedAt.Add(time.Second)) {
		writeError(w, http.StatusConflict, "steering settings were edited manually after this step; adjust thresholds directly")
		return
	}

	oldInt, err := strconv.Atoi(step.OldValue)
	if err != nil {
		writeError(w, http.StatusBadRequest, "stored old value cannot be restored")
		return
	}
	if _, msg := applyUsteerSettingValue(&set, step.Setting, oldInt); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	var undoID int64
	if err := tx.QueryRow(r.Context(), `INSERT INTO wifi_usteer_tuning_history(source, setting, old_value, new_value, reason, status, created_by)
		VALUES('undo',$1,$2,$3,'Administrator undid previous tuning step','applied',$4) RETURNING id`,
		step.Setting, step.NewValue, step.OldValue, user.ID).Scan(&undoID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record undo step")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE wifi_usteer_tuning_history SET status='undone', undone_by_id=$2 WHERE id=$1`, step.ID, undoID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update tuning history")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE wifi_usteer_settings SET roam_scan_snr=$1, roam_trigger_snr=$2, band_steering_min_snr=$3,
		updated_by=$4, updated_at=NOW() WHERE id=TRUE`, set.RoamScanSNR, set.RoamTriggerSNR, set.BandSteeringMinSNR, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not restore setting")
		return
	}
	if err := setUserFact(r.Context(), tx, ufWifiUsteer, "settings", user.ID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record setting change")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "wifi.usteer.undo", "wifi_usteer", step.Setting, map[string]any{"step_id": step.ID, "restored": oldInt}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not audit tuning undo")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not undo tuning step")
		return
	}
	a.invalidateNetworkState()

	warn := a.pushUsteerConfigToDevices(r.Context(), ingestSourceManual, user.ID, set)
	resp, err := a.buildUsteerState(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "undone, could not reload state")
		return
	}
	resp.Warning = warn
	writeJSON(w, http.StatusOK, resp)
}

var usteerAutoTuneRunning atomic.Bool

// maybeRunUsteerAutoTune claims at most one 24 h slot in PostgreSQL from the monitoring scheduler
// when enabled and auto_tune is opted in. It stops (and pauses auto_tune) if trouble rose.
func (a *app) maybeRunUsteerAutoTune(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	set, err := a.loadUsteerSettings(cctx)
	if err != nil || !set.Enabled || !set.AutoTune {
		return
	}
	if a.optimizeChangeRunning(cctx) {
		return
	}
	if !usteerAutoTuneRunning.CompareAndSwap(false, true) {
		return
	}
	tag, err := a.db.Exec(cctx, `UPDATE wifi_usteer_settings SET last_auto_tune_at=NOW()
		WHERE id=TRUE AND enabled AND auto_tune
		AND (last_auto_tune_at IS NULL OR last_auto_tune_at <= NOW() - ($1 * INTERVAL '1 second'))`,
		int(usteerAutoTuneInterval.Seconds())-60)
	if err != nil || tag.RowsAffected() == 0 {
		usteerAutoTuneRunning.Store(false)
		return
	}

	go func() {
		defer usteerAutoTuneRunning.Store(false)
		rctx, rcancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer rcancel()
		history, err := a.loadUsteerTuningHistory(rctx)
		if err != nil {
			return
		}
		now := time.Now()
		in, err := a.loadLearnedInput(rctx, now)
		if err != nil {
			return
		}
		pausedAt, _ := a.loadLastUsteerPause(rctx)
		if worse, reason := worseAutoTuneStep(history, pausedAt, in, now); worse != nil {
			a.revertAutoTuneStep(rctx, *worse)
			if tx, terr := a.db.Begin(rctx); terr == nil {
				_, err1 := tx.Exec(rctx, `UPDATE wifi_usteer_settings SET auto_tune=FALSE, updated_at=NOW() WHERE id=TRUE AND auto_tune`)
				if err1 == nil {
					err1 = insertAuditEvent(rctx, tx, "", "wifi.usteer.auto_tune_paused", "wifi_usteer", "auto_tune", map[string]any{"reason": reason})
				}
				if err1 == nil {
					_ = tx.Commit(rctx)
				} else {
					_ = tx.Rollback(rctx)
				}
			}
			log.Printf("usteer auto-tune paused: %s", reason)
			return
		}
		sug := suggestUsteerTuning(in, set, latestAppliedTuneAt(history), now)
		if sug == nil {
			return
		}
		if _, err := a.applyUsteerTuneStep(rctx, "", "auto_tune", sug.Setting, sug.NewValue, sug.Reason, true); err != nil {
			log.Printf("usteer auto-tune step failed: %v", err)
		}
	}()
}

// usteerRunsDespite is a partly set up access point that still steers.
func usteerRunsDespite(s usteerDeviceSetup) bool {
	return s.Status == "partial" && s.UsteerInstalled && s.UsteerRunning && s.ConfigApplied
}
