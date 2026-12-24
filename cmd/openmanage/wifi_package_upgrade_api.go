package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const wifiRouterRefusal = "the Wi-Fi package upgrade is only offered for access points, not the main router (a mesh Wi-Fi build may be installed on a router that has Wi-Fi radios)"

const (
	wifiUpgradeBodyLimit = 512
	wifiUpgradeListLimit = 20
)

// wifiUpgradeCancels maps a running job to the function that stops its staging phase.
var wifiUpgradeCancels sync.Map

type wifiPackageUpgrade struct {
	ID              int64          `json:"id"`
	DeviceID        string         `json:"device_id"`
	OldPackage      string         `json:"old_package"`
	OldVersion      string         `json:"old_version"`
	NewPackage      string         `json:"new_package"`
	Status          string         `json:"status"`
	Step            string         `json:"step"`
	Detail          string         `json:"detail"`
	Checks          []upgradeCheck `json:"checks"`
	OverlayFreeKB   int64          `json:"overlay_free_kb"`
	TmpFreeKB       int64          `json:"tmp_free_kb"`
	StagedNewKB     int64          `json:"staged_new_kb"`
	StagedOldKB     int64          `json:"staged_old_kb"`
	CancelRequested bool           `json:"cancel_requested"`
	SwapStartedAt   *time.Time     `json:"swap_started_at"`
	CreatedAt       time.Time      `json:"created_at"`
	FinishedAt      *time.Time     `json:"finished_at"`
}

const wifiUpgradeColumns = `id, device_id::text, old_package, old_version, new_package, status, step, detail, checks,
	overlay_free_kb, tmp_free_kb, staged_new_kb, staged_old_kb, cancel_requested, swap_started_at, created_at, finished_at`

func scanWifiUpgrade(row pgx.Row, u *wifiPackageUpgrade) error {
	var checks []byte
	if err := row.Scan(&u.ID, &u.DeviceID, &u.OldPackage, &u.OldVersion, &u.NewPackage, &u.Status, &u.Step, &u.Detail, &checks,
		&u.OverlayFreeKB, &u.TmpFreeKB, &u.StagedNewKB, &u.StagedOldKB, &u.CancelRequested, &u.SwapStartedAt, &u.CreatedAt, &u.FinishedAt); err != nil {
		return err
	}
	u.Checks = []upgradeCheck{}
	return json.Unmarshal(checks, &u.Checks)
}

type wifiUpgradeRequest struct {
	ConfirmName         string `json:"confirm_name"`
	ApplyNow            bool   `json:"apply_now"`
	AcknowledgeWifiDrop bool   `json:"acknowledge_wifi_restart"`
	// AcknowledgeExtraPackages covers the apk dependency drift the preview listed.
	AcknowledgeExtraPackages bool `json:"acknowledge_extra_packages"`
	// Target is an optional wpad-mesh-* build to switch to (PS1); empty is the R1b upgrade.
	Target string `json:"target"`
	// Auto is the Simple-mode path: no typed device name and no extra-package tick (those are
	// shown as information). The Wi-Fi restart acknowledgement stays: it affects the network.
	Auto bool `json:"auto"`
}

// validWifiWant accepts an empty target or an allowlisted mesh build.
func validWifiWant(t string) bool { return t == "" || meshWpadFull[t] }

// getWifiPackagePreview reads one device (read-only) and reports what the upgrade would
// replace, the space figures and every check, without changing anything.
func (a *app) getWifiPackagePreview(w http.ResponseWriter, r *http.Request) {
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "get_wifi_package_preview") {
		return
	}
	want := strings.TrimSpace(r.URL.Query().Get("target"))
	if !validWifiWant(want) {
		writeError(w, http.StatusBadRequest, "unsupported Wi-Fi package target")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	var role string
	if err := a.db.QueryRow(ctx, "SELECT role FROM devices WHERE id=$1", deviceID).Scan(&role); errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the device")
		return
	} else if role == "router" && want == "" {
		writeError(w, http.StatusUnprocessableEntity, wifiRouterRefusal)
		return
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	pf, msg := wifiPackagePreflight(session, want, false)
	if msg != "" {
		writeError(w, http.StatusBadGateway, msg)
		return
	}
	a.ingestManifest(ctx, ingestSourceManual, deviceID, pf.Manifest)
	writeJSON(w, http.StatusOK, pf.Preview)
}

func (a *app) startWifiPackageUpgrade(w http.ResponseWriter, r *http.Request) {
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "start_wifi_package_upgrade") {
		return
	}
	var in wifiUpgradeRequest
	if err := decodeJSONBody(w, r, wifiUpgradeBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid upgrade request")
		return
	}
	if !validWifiWant(in.Target) {
		writeError(w, http.StatusBadRequest, "unsupported Wi-Fi package target")
		return
	}
	if !in.ApplyNow {
		writeError(w, http.StatusBadRequest, "explicitly set apply_now to true to authorize replacing the Wi-Fi package now")
		return
	}
	if !in.AcknowledgeWifiDrop {
		writeError(w, http.StatusBadRequest, "acknowledge that Wi-Fi restarts on this access point and its clients reconnect")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi package upgrade")
		return
	}
	defer tx.Rollback(r.Context())
	var deviceName, deviceRole string
	err = tx.QueryRow(r.Context(), "SELECT name, role FROM devices WHERE id=$1 FOR NO KEY UPDATE", deviceID).Scan(&deviceName, &deviceRole)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi package upgrade")
		return
	}
	if deviceRole == "router" && in.Target == "" {
		writeError(w, http.StatusUnprocessableEntity, wifiRouterRefusal)
		return
	}
	if !in.Auto && in.ConfirmName != deviceName {
		writeError(w, http.StatusBadRequest, "type the device name exactly to confirm the Wi-Fi package upgrade")
		return
	}
	busy, err := deviceBusy(r.Context(), tx, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi package upgrade")
		return
	}
	// nosemgrep
	if busy != "" {
		writeError(w, http.StatusConflict, busy)
		return
	}
	var job wifiPackageUpgrade
	err = scanWifiUpgrade(tx.QueryRow(r.Context(), `INSERT INTO wifi_package_upgrades (device_id, step, created_by)
		VALUES ($1,'checking the device',$2) RETURNING `+wifiUpgradeColumns, deviceID, user.ID), &job)
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "device.wifi_package_upgrade", "device", deviceID,
			map[string]any{"upgrade_id": job.ID, "apply_now": true, "acknowledge_wifi_restart": true, "acknowledge_extra_packages": in.AcknowledgeExtraPackages, "auto": in.Auto, "target": in.Target})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi package upgrade and record audit event")
		return
	}
	go a.runWifiPackageUpgradeJob(job.ID, in.AcknowledgeExtraPackages || in.Auto, in.Target)
	writeJSON(w, http.StatusAccepted, job)
}

func (a *app) listWifiPackageUpgrades(w http.ResponseWriter, r *http.Request) {
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "list_wifi_package_upgrades") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+wifiUpgradeColumns+` FROM wifi_package_upgrades
		WHERE device_id=$1 ORDER BY created_at DESC, id DESC LIMIT $2`, deviceID, wifiUpgradeListLimit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list Wi-Fi package upgrades")
		return
	}
	defer rows.Close()
	out := []wifiPackageUpgrade{}
	for rows.Next() {
		var u wifiPackageUpgrade
		if err := scanWifiUpgrade(rows, &u); err != nil {
			writeError(w, http.StatusInternalServerError, "could not list Wi-Fi package upgrades")
			return
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not list Wi-Fi package upgrades")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// cancelWifiPackageUpgrade stops a job that has not started its swap. After the swap
// starts the on-device script owns the outcome and cancelling is refused.
func (a *app) cancelWifiPackageUpgrade(w http.ResponseWriter, r *http.Request) {
	deviceID := strings.ToLower(r.PathValue("id"))
	id, perr := strconv.ParseInt(r.PathValue("upgrade_id"), 10, 64)
	if !validUUID(deviceID) || perr != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if !require(w, r, "cancel_wifi_package_upgrade") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not cancel the Wi-Fi package upgrade")
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `UPDATE wifi_package_upgrades SET cancel_requested=TRUE
		WHERE id=$1 AND device_id=$2 AND status='running' AND swap_started_at IS NULL`, id, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not cancel the Wi-Fi package upgrade")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "this upgrade can no longer be cancelled: it has finished or its swap has started")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "device.wifi_package_upgrade_cancel", "device", deviceID, map[string]any{"upgrade_id": id}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record audit event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not cancel the Wi-Fi package upgrade")
		return
	}
	if cancel, ok := wifiUpgradeCancels.Load(id); ok {
		cancel.(context.CancelFunc)()
	}
	w.WriteHeader(http.StatusAccepted)
}

func (a *app) setWifiUpgradeStep(ctx context.Context, id int64, step string) {
	if _, err := a.db.Exec(ctx, "UPDATE wifi_package_upgrades SET step=$2 WHERE id=$1 AND status='running'", id, step); err != nil {
		log.Printf("wifi package upgrade %d: could not record step", id)
	}
}

func (a *app) finishWifiUpgrade(id int64, res wifiUpgradeResult) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	checks := res.Checks
	if checks == nil {
		checks = []upgradeCheck{}
	}
	for i := range checks {
		checks[i].Detail = cleanPackageText(checks[i].Detail, packageDetailLimit)
	}
	encoded, _ := json.Marshal(checks)
	if _, err := a.db.Exec(ctx, `UPDATE wifi_package_upgrades SET status=$2, step='', detail=$3, checks=$4,
		old_package=$5, old_version=$6, new_package=$7, overlay_free_kb=$8, tmp_free_kb=$9, staged_new_kb=$10, staged_old_kb=$11, finished_at=NOW()
		WHERE id=$1 AND status='running'`, id, res.Status, cleanPackageText(res.Detail, packageDetailLimit), encoded,
		res.OldPackage, res.OldVersion, res.NewPackage, res.OverlayFreeKB, res.TmpFreeKB, res.StagedNewKB, res.StagedOldKB); err != nil {
		log.Printf("wifi package upgrade %d: could not record the result", id)
	}
}

func (a *app) runWifiPackageUpgradeJob(id int64, acknowledgedExtra bool, want string) {
	ctx, cancel := context.WithTimeout(context.Background(), wifiPkgJobTimeout)
	defer cancel()
	// Cancel stops staging only; the cancel function is dropped once the swap begins.
	stageCtx, stageCancel := context.WithCancel(ctx)
	wifiUpgradeCancels.Store(id, context.CancelFunc(stageCancel))
	defer wifiUpgradeCancels.Delete(id)
	defer stageCancel()

	var deviceID string
	if err := a.db.QueryRow(ctx, "SELECT device_id::text FROM wifi_package_upgrades WHERE id=$1", id).Scan(&deviceID); err != nil {
		a.finishWifiUpgrade(id, wifiUpgradeResult{Status: "failed", Detail: "could not load the Wi-Fi package upgrade"})
		return
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		_, msg := targetError(err)
		a.finishWifiUpgrade(id, wifiUpgradeResult{Status: "failed", Detail: msg})
		return
	}
	open := func(c context.Context) (*deviceSession, error) {
		return openDeviceSession(c, target, healthCheckTimeout)
	}
	res := runWifiPackageUpgrade(stageCtx, open, wifiUpgradeHooks{
		AcknowledgedExtra: acknowledgedExtra,
		Want:              want,
		Step:              func(s string) { a.setWifiUpgradeStep(ctx, id, s) },
		Inventory: func(m firmwareManifest, own bool) {
			src := ingestSourceRefresh
			if own {
				src = ingestSourceApply
			}
			a.ingestManifestAndInventory(ctx, src, deviceID, m)
		},
		BeginSwap: func() (context.Context, bool) {
			tag, err := a.db.Exec(ctx, `UPDATE wifi_package_upgrades SET swap_started_at=NOW()
				WHERE id=$1 AND status='running' AND cancel_requested=FALSE AND swap_started_at IS NULL`, id)
			if err != nil || tag.RowsAffected() == 0 {
				return nil, false
			}
			wifiUpgradeCancels.Delete(id)
			// The rest of the job (swap, polling, rollback) must not be cut short by a
			// late cancel, only by the job deadline.
			return ctx, true
		},
	})
	a.finishWifiUpgrade(id, res)
}

// wifiRecoveryMargin is added to the job limit before a recovering job is given up on.
const wifiRecoveryMargin = 5 * time.Minute

// recoverWifiPackageUpgrades handles jobs left running by a restart. A job that never
// started its swap changed nothing and fails at once. A job whose swap started stays
// 'running' (so the device stays locked and nothing can delete the staging directory)
// until its detached script reports a final status or its maximum runtime has passed.
// It returns the ids of the jobs to watch.
func (a *app) recoverWifiPackageUpgrades(ctx context.Context, startedAt time.Time) ([]int64, error) {
	if _, err := a.db.Exec(ctx, `UPDATE wifi_package_upgrades SET status='failed', step='',
		detail='the server restarted before the swap started; nothing was changed on the device',
		finished_at=NOW() WHERE status='running' AND swap_started_at IS NULL AND created_at < $1`, startedAt); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(ctx, `UPDATE wifi_package_upgrades SET step='recovering: waiting for the swap script on the device to finish'
		WHERE status='running' AND swap_started_at IS NOT NULL AND created_at < $1 RETURNING id`, startedAt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// watchRecoveredWifiUpgrade polls the device's status file until the script is done or
// the deadline (swap start + job limit + margin) passes, then records the outcome.
func (a *app) watchRecoveredWifiUpgrade(ctx context.Context, id int64, open wifiOpener) {
	var started time.Time
	if err := a.db.QueryRow(ctx, "SELECT swap_started_at FROM wifi_package_upgrades WHERE id=$1 AND status='running'", id).Scan(&started); err != nil {
		return
	}
	pctx, cancel := context.WithDeadline(ctx, started.Add(wifiPkgJobTimeout+wifiRecoveryMargin))
	defer cancel()
	status := pollWifiSwap(pctx, open)
	res := wifiUpgradeResult{Status: "failed", Checks: []upgradeCheck{}}
	keep := true
	switch status {
	case "ok":
		keep = false
		res.Status = "done"
		res.Detail = "the swap script on the device reported success after a server restart; OpenManage's own read-back was not made, so check that Wi-Fi works"
	case "rolled-back":
		keep = false
		res.Status = "rolled_back"
		res.Detail = "the swap did not succeed and the previous package was restored by the device script"
	case "rollback-failed":
		res.Detail = "the swap and the automatic rollback both failed; Wi-Fi on this device may be down. The staged files stay in " + wifiPkgDir + " until the device reboots."
	case "stage-corrupt":
		keep = false
		res.Detail = "Not changed: the staged files did not match their hashes"
	default:
		res.Detail = "the server restarted during the swap and its outcome could not be confirmed in time. Check the AP: its Wi-Fi and installed wpad package."
	}
	if !keep {
		cctx, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
		if s, err := open(cctx); err == nil {
			s.runWriteRaw(opWifiPkgCleanup, nil)
			s.Close()
		}
		ccancel()
	}
	a.finishWifiUpgrade(id, res)
}

func (a *app) recoverWifiPackageUpgradesAtStartup(ctx context.Context) {
	startedAt := time.Now()
	for attempt := 0; attempt < 20; attempt++ {
		ids, err := a.recoverWifiPackageUpgrades(ctx, startedAt)
		if err == nil {
			for _, id := range ids {
				go func(id int64) {
					var deviceID string
					if a.db.QueryRow(ctx, "SELECT device_id::text FROM wifi_package_upgrades WHERE id=$1", id).Scan(&deviceID) != nil {
						return
					}
					target, terr := a.loadDeviceTarget(ctx, deviceID)
					if terr != nil {
						a.finishWifiUpgrade(id, wifiUpgradeResult{Status: "failed", Detail: "the server restarted during the swap and the device could not be reached to confirm it. Check the AP."})
						return
					}
					a.watchRecoveredWifiUpgrade(ctx, id, func(c context.Context) (*deviceSession, error) {
						return openDeviceSession(c, target, healthCheckTimeout)
					})
				}(id)
			}
			return
		}
		log.Printf("wifi package upgrades: could not look for interrupted upgrades; retrying")
		select {
		case <-time.After(30 * time.Second):
		case <-ctx.Done():
			return
		}
	}
}
