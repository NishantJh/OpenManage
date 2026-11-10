package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Controlled DHCP reservation changes (plan.md Section 11, phase I3). Same shape as the
// Section 3 workflow: preview (reads the router, stores what would change), apply (admin;
// re-reads, refuses if stale, stages in an rpcd session, `uci apply` with rollback armed,
// verifies over a fresh SSH session, then confirms). Names and full MACs are stored sealed;
// responses carry masked MAC hints only and no log or audit line carries a name or MAC.

const (
	reservationBodyLimit = 4 * 1024
	reservationAckCode   = "client_impact_ack_required"
)

func reservationAAD(deviceID string) string {
	return "openmanage:dhcp-reservation:v1:" + deviceID
}

// reservationStored is the JSON kept in config_changes.reservation_change.
type reservationStored struct {
	Op           string   `json:"op"`
	Section      string   `json:"section"`
	OldIP        string   `json:"old_ip,omitempty"`
	NewIP        string   `json:"new_ip,omitempty"`
	OldHints     []string `json:"old_mac_hints,omitempty"`
	NewHints     []string `json:"new_mac_hints,omitempty"`
	Sealed       string   `json:"sealed"` // base64(sealSecret(reservationSecret))
	ListDigest   string   `json:"list_digest"`
	Warnings     []string `json:"warnings"`
	ClientImpact []string `json:"client_impact"`
	Acknowledged bool     `json:"acknowledged"`
	// Pool is set for a pool edge change (phase I3b). It holds offsets and an address only.
	Pool *dhcpPoolChange `json:"pool,omitempty"`
}

type reservationSecret struct {
	Old *dhcpHostValues `json:"old,omitempty"`
	New *dhcpHostValues `json:"new,omitempty"`
}

type dhcpHostView struct {
	Name     string   `json:"name"`
	IP       string   `json:"ip"`
	MACHints []string `json:"mac_hints"`
}

type dhcpReservationRecord struct {
	ID                       int64           `json:"id"`
	DeviceID                 string          `json:"device_id"`
	Op                       string          `json:"op"`
	Section                  string          `json:"section"`
	Status                   string          `json:"status"`
	Detail                   string          `json:"detail"`
	CreatedAt                time.Time       `json:"created_at"`
	ExpiresAt                time.Time       `json:"expires_at"`
	FinishedAt               *time.Time      `json:"finished_at"`
	Old                      *dhcpHostView   `json:"old"`
	New                      *dhcpHostView   `json:"new"`
	Warnings                 []string        `json:"warnings"`
	ClientImpact             []string        `json:"client_impact"`
	ClientImpactAcknowledged bool            `json:"client_impact_acknowledged"`
	Pool                     *dhcpPoolChange `json:"pool,omitempty"`
	// UndoOf is set on a change that restores an earlier one; CanUndo on an applied change
	// that can still be undone (list only).
	UndoOf  *int64 `json:"undo_of,omitempty"`
	CanUndo bool   `json:"can_undo,omitempty"`
}

func maskedHints(macs []string) []string {
	out := make([]string, 0, len(macs))
	for _, m := range macs {
		out = append(out, maskMAC(m))
	}
	return out
}

func hostView(v *dhcpHostValues) *dhcpHostView {
	if v == nil {
		return nil
	}
	return &dhcpHostView{Name: v.Name, IP: v.IP, MACHints: maskedHints(v.MACs)}
}

func sealReservation(key []byte, deviceID string, plan reservationPlan) (string, error) {
	raw, err := json.Marshal(reservationSecret{Old: plan.Old, New: plan.New})
	if err != nil {
		return "", err
	}
	sealed, err := sealSecret(key, raw, reservationAAD(deviceID))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func openReservation(key []byte, deviceID string, st reservationStored) (reservationSecret, error) {
	var sec reservationSecret
	sealed, err := base64.StdEncoding.DecodeString(st.Sealed)
	if err != nil {
		return sec, err
	}
	raw, err := openSecret(key, sealed, reservationAAD(deviceID))
	if err != nil {
		return sec, err
	}
	return sec, json.Unmarshal(raw, &sec)
}

func (st reservationStored) plan(sec reservationSecret) reservationPlan {
	return reservationPlan{Op: st.Op, Section: st.Section, Old: sec.Old, New: sec.New, Pool: st.Pool, Warnings: st.Warnings, ClientImpact: st.ClientImpact}
}

const reservationColumns = configChangeColumns + `, reservation_change`

func scanReservationRecord(row pgx.Row, key []byte, out *dhcpReservationRecord, extra ...any) (reservationStored, reservationSecret, error) {
	var st reservationStored
	var sec reservationSecret
	var raw []byte
	err := row.Scan(append([]any{&out.ID, &out.DeviceID, new(string), new(string), new(string), &out.Status, &out.Detail, &out.CreatedAt, &out.FinishedAt, &raw}, extra...)...)
	if err != nil {
		return st, sec, err
	}
	if err = json.Unmarshal(raw, &st); err != nil {
		return st, sec, err
	}
	if sec, err = openReservation(key, out.DeviceID, st); err != nil {
		return st, sec, err
	}
	out.Op, out.Section = st.Op, st.Section
	out.ExpiresAt = out.CreatedAt.Add(changePreviewTTL)
	out.Old, out.New = hostView(sec.Old), hostView(sec.New)
	out.Warnings, out.ClientImpact, out.ClientImpactAcknowledged = nonNil(st.Warnings), nonNil(st.ClientImpact), st.Acknowledged
	out.Pool = st.Pool
	return st, sec, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// reservationAuditDetails never carries a name or a full MAC.
func reservationAuditDetails(id int64, st reservationStored, extra map[string]any) map[string]any {
	ip, hints := st.NewIP, st.NewHints
	if st.Op == reservationOpRemove {
		ip, hints = st.OldIP, st.OldHints
	}
	if st.Pool != nil {
		ip = st.Pool.IP
	}
	d := map[string]any{"change_id": id, "op": st.Op, "section": st.Section, "ip": ip, "mac_hints": nonNil(hints),
		"client_impact": len(st.ClientImpact) > 0, "client_impact_acknowledged": st.Acknowledged}
	for k, v := range extra {
		d[k] = v
	}
	return d
}

// readDHCPHosts lists the live host sections with their real ids over an open session.
func readDHCPHosts(s *deviceSession) ([]dhcpHost, error) {
	res := s.runWrite(opUCIGetHosts, map[string]string{"config": "dhcp", "type": "host"})
	if res.Status != "ok" {
		return nil, errors.New("could not read the DHCP reservations")
	}
	return parseDHCPHosts(res.Output)
}

func (a *app) deviceIsDHCPHost(ctx context.Context, deviceID string) (bool, error) {
	var host bool
	err := a.db.QueryRow(ctx, `SELECT dhcp_host FROM devices WHERE id=$1`, deviceID).Scan(&host)
	return host, err
}

func (a *app) previewDHCPReservation(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !requireOperationRoles(w, r, changeOperations) {
		return
	}
	var in dhcpReservationRequest
	if err := decodeJSONBody(w, r, reservationBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid reservation request")
		return
	}
	req, msg := validateReservationRequest(in)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	a.previewReservation(w, r, deviceID, req, nil)
}

// reservationUndo marks a preview that restores an earlier applied change. verify checks the
// live host list still matches what that change wrote and returns a refusal reason if not.
type reservationUndo struct {
	OfID   int64
	verify func(hosts []dhcpHost) string
}

// previewReservation reads the router, plans the request and stores the preview. It answers
// the request itself. undo is nil for an ordinary preview.
func (a *app) previewReservation(w http.ResponseWriter, r *http.Request, deviceID string, req dhcpReservationRequest, undo *reservationUndo) {
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "reservation changes are disabled: server encryption key is not configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	isHost, err := a.deviceIsDHCPHost(ctx, deviceID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load device")
		return
	}
	if !isHost {
		writeError(w, http.StatusUnprocessableEntity, "reservations can only be changed on the router marked as the DHCP host")
		return
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, m := targetError(err)
		writeError(w, status, m)
		return
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	hosts, herr := readDHCPHosts(session)
	var cfg uciConfig
	if herr == nil {
		cfg, herr = exportDeviceConfig(session)
	}
	var pools []dhcpPoolSection
	if herr == nil && req.Op == reservationOpPool {
		var perr error
		if pools, perr = readDHCPPools(session); perr != nil {
			herr = perr
		}
	}
	session.Close()
	if herr != nil {
		if req.Op == reservationOpPool {
			writeError(w, http.StatusBadGateway, "could not read the current DHCP pool settings from the device")
			return
		}
		writeError(w, http.StatusBadGateway, "could not read the current reservations from the device")
		return
	}
	if undo != nil {
		if why := undo.verify(hosts); why != "" {
			writeError(w, http.StatusConflict, why)
			return
		}
	}
	newSection := ""
	if req.Op == reservationOpAdd {
		if newSection, err = newReservationSection(hosts); err != nil {
			writeError(w, http.StatusInternalServerError, "could not prepare the reservation")
			return
		}
	}
	var obs *ipamObservation
	if o, ok := a.ipamObs.get(deviceID); ok {
		obs = &o
	}
	var plan reservationPlan
	var perr *reservationPlanError
	if req.Op == reservationOpPool {
		var msg string
		plan, msg = planPoolSet(cfg, pools, req.Interface, req.PoolStart, req.PoolLimit, obs)
		if msg != "" {
			perr = &reservationPlanError{Status: http.StatusUnprocessableEntity, Message: msg}
		}
	} else {
		plan, perr = planReservation(req, hosts, ipamSubnets(cfg), obs, newSection, a.ipamObs.others(deviceID)...)
	}
	if perr != nil {
		if perr.Code != "" {
			writeJSON(w, perr.Status, map[string]any{"error": perr.Message, "code": perr.Code})
			return
		}
		writeError(w, perr.Status, perr.Message)
		return
	}
	if len(plan.ClientImpact) > 0 && !req.AcknowledgeClientImpact {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":         "this change can move a connected device to a new address; acknowledge it to continue",
			"code":          reservationAckCode,
			"client_impact": plan.ClientImpact,
			"warnings":      nonNil(plan.Warnings),
		})
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var undoOf int64
	if undo != nil {
		undoOf = undo.OfID
	}
	rec, err := a.storeReservationPreviewUndo(ctx, key, deviceID, user.ID, plan, dhcpHostListDigest(key, hosts), req.AcknowledgeClientImpact, undoOf)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the reservation preview")
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

// storeReservationPreview records a preview and its audit event in one transaction.
func (a *app) storeReservationPreview(ctx context.Context, key []byte, deviceID, userID string, plan reservationPlan, listDigest string, acknowledged bool) (dhcpReservationRecord, error) {
	return a.storeReservationPreviewUndo(ctx, key, deviceID, userID, plan, listDigest, acknowledged, 0)
}

// storeReservationPreviewUndo is storeReservationPreview that also links the preview to the
// change it restores (undoOf > 0).
func (a *app) storeReservationPreviewUndo(ctx context.Context, key []byte, deviceID, userID string, plan reservationPlan, listDigest string, acknowledged bool, undoOf int64) (dhcpReservationRecord, error) {
	var rec dhcpReservationRecord
	sealed, err := sealReservation(key, deviceID, plan)
	if err != nil {
		return rec, err
	}
	st := reservationStored{Op: plan.Op, Section: plan.Section, Sealed: sealed, ListDigest: listDigest,
		Warnings: nonNil(plan.Warnings), ClientImpact: nonNil(plan.ClientImpact), Acknowledged: acknowledged && len(plan.ClientImpact) > 0}
	if plan.Old != nil {
		st.OldIP, st.OldHints = plan.Old.IP, maskedHints(plan.Old.MACs)
	}
	st.Pool = plan.Pool
	if plan.New != nil {
		st.NewIP, st.NewHints = plan.New.IP, maskedHints(plan.New.MACs)
	}
	stJSON, err := json.Marshal(st)
	if err != nil {
		return rec, err
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return rec, err
	}
	defer tx.Rollback(ctx)
	_, _, err = scanReservationRecord(tx.QueryRow(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,created_by,reservation_change)
		VALUES($1,$2,'','','previewed',NULLIF($3,'')::uuid,$4) RETURNING `+reservationColumns, deviceID, dhcpReservationSetting, userID, stJSON), key, &rec)
	if err == nil && undoOf > 0 {
		_, err = tx.Exec(ctx, `UPDATE config_changes SET undo_of=$2 WHERE id=$1`, rec.ID, undoOf)
	}
	if err == nil {
		extra := map[string]any(nil)
		if undoOf > 0 {
			extra = map[string]any{"undo_of": undoOf}
		}
		err = insertAuditEvent(ctx, tx, userID, "device.dhcp_reservation.preview", "device", deviceID, reservationAuditDetails(rec.ID, st, extra))
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	return rec, err
}

func (a *app) listDHCPReservationChanges(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !requireOperationRoles(w, r, changeOperations) {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "reservation history is unavailable: server encryption key is not configured")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+reservationColumns+`, undo_of,
			(status='applied' AND undo_of IS NULL AND reservation_change->>'op' IN ('add','edit') AND NOT EXISTS (SELECT 1 FROM ipam_auto_changes x WHERE x.change_id=c.id OR x.undo_change_id=c.id) AND NOT `+reservationSupersededSQL+` AND finished_at > NOW() - make_interval(secs => $2)
			 AND NOT EXISTS (SELECT 1 FROM config_changes u WHERE u.undo_of=c.id AND u.status IN ('applying','applied')))
		FROM config_changes c
		WHERE device_id=$1 AND reservation_change IS NOT NULL ORDER BY created_at DESC, id DESC LIMIT 50`, deviceID, practiceUndoWindow.Seconds())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load reservation changes")
		return
	}
	defer rows.Close()
	out := []dhcpReservationRecord{}
	for rows.Next() {
		var rec dhcpReservationRecord
		st, sec, err := scanReservationRecord(rows, key, &rec, &rec.UndoOf, &rec.CanUndo)
		if err == nil && rec.CanUndo {
			_, _, why := reservationUndoRequestFor(st, sec)
			rec.CanUndo = why == ""
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read reservation changes")
			return
		}
		out = append(out, rec)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read reservation changes")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// applyDHCPReservation runs a previewed change. It answers 200 with the final record whether
// the change was applied, rolled back or failed; the status says which.
func (a *app) applyDHCPReservation(w http.ResponseWriter, r *http.Request) {
	changeID, err := strconv.ParseInt(r.PathValue("change"), 10, 64)
	if err != nil || changeID < 1 {
		writeError(w, http.StatusBadRequest, "invalid change ID")
		return
	}
	if !requireOperationRoles(w, r, changeOperations) {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "reservation changes are disabled: server encryption key is not configured")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	rec, st, sec, status, code, msg := a.claimDHCPReservation(ctx, key, changeID, user.ID)
	if status != 0 {
		if code != "" {
			writeErrorCode(w, status, code, msg)
		} else {
			writeError(w, status, msg)
		}
		return
	}
	outcome, detail := a.runDHCPReservation(ctx, key, rec.DeviceID, st, sec, user.ID)

	if err := a.finishReservation(&rec, st, outcome, detail, user.ID, map[string]any{"detail": detail}); err != nil {
		writeError(w, http.StatusInternalServerError, "the change finished as "+outcome+" but could not be recorded")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// finishReservation records the final status of a claimed change and its audit event in one
// transaction, with a fresh context: the caller may be close to its deadline. userID is empty
// for an automatic change (phase I3b).
func (a *app) finishReservation(rec *dhcpReservationRecord, st reservationStored, outcome, detail, userID string, extra map[string]any) error {
	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := a.db.Begin(saveCtx)
	if err == nil {
		defer tx.Rollback(saveCtx)
		err = tx.QueryRow(saveCtx, `UPDATE config_changes SET status=$2, detail=$3, finished_at=NOW() WHERE id=$1
			RETURNING status, detail, finished_at`, rec.ID, outcome, detail).Scan(&rec.Status, &rec.Detail, &rec.FinishedAt)
	}
	if err == nil {
		err = insertAuditEvent(saveCtx, tx, userID, "device.dhcp_reservation."+outcome, "device", rec.DeviceID,
			reservationAuditDetails(rec.ID, st, extra))
	}
	if err == nil {
		err = tx.Commit(saveCtx)
	}
	return err
}

// claimDHCPReservation moves a fresh preview to "applying", serialised with every other
// config change, restore, firmware and package job on the device.
func (a *app) claimDHCPReservation(ctx context.Context, key []byte, changeID int64, userID string) (dhcpReservationRecord, reservationStored, reservationSecret, int, string, string) {
	var rec dhcpReservationRecord
	var st reservationStored
	var sec reservationSecret
	fail := func(status int, msg string) (dhcpReservationRecord, reservationStored, reservationSecret, int, string, string) {
		return rec, st, sec, status, "", msg
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return fail(http.StatusInternalServerError, "could not start the change")
	}
	defer tx.Rollback(ctx)
	var deviceID string
	err = tx.QueryRow(ctx, `SELECT device_id::text FROM config_changes WHERE id=$1 AND reservation_change IS NOT NULL`, changeID).Scan(&deviceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fail(http.StatusNotFound, "reservation change not found")
	}
	if err == nil {
		_, err = tx.Exec(ctx, lockDeviceSQL, deviceID)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE config_changes SET status='failed', finished_at=NOW(),
			detail='interrupted while applying; the device rolled back on its own timer'
			WHERE device_id=$1 AND status='applying' AND created_at < NOW() - ($2 * INTERVAL '1 second')`,
			deviceID, int(staleApplyAfter.Seconds()))
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE config_changes SET status='expired', finished_at=NOW()
			WHERE device_id=$1 AND status='previewed' AND created_at < NOW() - ($2 * INTERVAL '1 second')`,
			deviceID, int(changePreviewTTL.Seconds()))
	}
	var restoring, upgrading, installing, isHost bool
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM device_restores WHERE device_id=$1 AND status='running')`, deviceID).Scan(&restoring)
	}
	if err == nil && restoring {
		return fail(http.StatusConflict, "a backup restore is running on this device")
	}
	if err == nil {
		err = tx.QueryRow(ctx, openUpgradeSQL, deviceID).Scan(&upgrading)
	}
	if err == nil && upgrading {
		return fail(http.StatusConflict, openUpgradeMessage)
	}
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT `+packageInstallRunningSQL, deviceID).Scan(&installing)
	}
	if err == nil && installing {
		return fail(http.StatusConflict, packageInstallBusyMessage)
	}
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT dhcp_host FROM devices WHERE id=$1`, deviceID).Scan(&isHost)
	}
	if err == nil && !isHost {
		return fail(http.StatusUnprocessableEntity, "reservations can only be changed on the router marked as the DHCP host")
	}
	if err == nil {
		st, sec, err = scanReservationRecord(tx.QueryRow(ctx, `UPDATE config_changes SET status='applying', applied_by=NULLIF($3,'')::uuid
			WHERE id=$1 AND device_id=$2 AND status='previewed' AND reservation_change IS NOT NULL RETURNING `+reservationColumns,
			changeID, deviceID, userID), key, &rec)
	}
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return fail(http.StatusConflict, "another configuration change is being applied to this device")
	case errors.Is(err, pgx.ErrNoRows):
		return fail(http.StatusConflict, "this preview was already used or has expired; preview the change again")
	case err != nil:
		return fail(http.StatusInternalServerError, "could not start the change")
	}
	if len(st.ClientImpact) > 0 && !st.Acknowledged {
		// Not committed: the deferred rollback undoes the claim and the row stays "previewed".
		return rec, st, sec, http.StatusConflict, reservationAckCode, "this change can move a connected device to a new address; preview it again and acknowledge it"
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(http.StatusInternalServerError, "could not start the change")
	}
	return rec, st, sec, 0, "", ""
}

// reservationDeps are the device-side effects of a run, so tests can substitute a fake.
type reservationDeps struct {
	open     func() (*deviceSession, error)
	snapshot func(final bool) string // returns "" on success, else a short reason
}

func (a *app) runDHCPReservation(ctx context.Context, key []byte, deviceID string, st reservationStored, sec reservationSecret, userID string) (string, string) {
	deps, msg := a.reservationDepsFor(ctx, deviceID, userID)
	if msg != "" {
		return "failed", msg
	}
	return runReservationOnDevice(deps, key, st.plan(sec), st.ListDigest)
}

// reservationDepsFor builds the device-side effects of a run. Tests replace them through
// app.reservationDeps; the real ones open a verified SSH session and take snapshots.
func (a *app) reservationDepsFor(ctx context.Context, deviceID, userID string) (reservationDeps, string) {
	if a.reservationDeps != nil {
		return a.reservationDeps(ctx, deviceID), ""
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		_, msg := targetError(err)
		return reservationDeps{}, msg
	}
	return reservationDeps{
		open: func() (*deviceSession, error) { return openDeviceSession(ctx, target, changeStepTimeout) },
		snapshot: func(final bool) string {
			if _, fail := a.captureSnapshot(ctx, deviceID, userID, final); fail != nil {
				return fail.msg
			}
			return ""
		},
	}, ""
}

// runReservationOnDevice performs the device side and returns the final status and a short,
// secret-free detail.
func runReservationOnDevice(deps reservationDeps, key []byte, plan reservationPlan, listDigest string) (string, string) {
	if msg := deps.snapshot(false); msg != "" {
		return "failed", "could not take a baseline snapshot: " + msg
	}
	session, err := deps.open()
	if err != nil {
		return "failed", "could not open a verified SSH session to the device"
	}
	defer session.Close()
	if plan.Op == reservationOpPool {
		return runPoolOnDevice(deps, session, plan)
	}
	hosts, err := readDHCPHosts(session)
	if err != nil {
		return "failed", "could not read the current reservations"
	}
	if reservationStale(hosts, plan, listDigest, key) {
		return "failed", "the reservations on the device changed since the preview; nothing was applied"
	}
	if plan.New != nil {
		if perr := checkReservationConflicts(hosts, plan.Section, *plan.New); perr != nil {
			return "failed", perr.Message + "; nothing was applied"
		}
	}
	if plan.New != nil {
		// The LAN may have been re-addressed since the preview: revalidate the address.
		ires := session.runWrite(opUCIGetInterfaces, map[string]string{"config": "network", "type": "interface"})
		cfg, err := parseNetworkInterfaces(ires.Output)
		ip, ok := strictIPv4(plan.New.IP)
		if ires.Status != "ok" || err != nil || !ok {
			return "failed", "could not read the router's LAN settings; nothing was applied"
		}
		if subnet, _ := reservationSubnet(ip, ipamSubnets(cfg)); subnet == nil {
			return "failed", reservationLANChangedDetail
		}
	}
	return applyStagedReservation(deps, session, plan)
}

// applyStagedReservation stages the plan in an rpcd session limited to the dhcp package,
// applies it with the rollback armed, reads it back over a fresh session and confirms. The
// caller has already checked staleness and validity and still holds the open session.
func applyStagedReservation(deps reservationDeps, session *deviceSession, plan reservationPlan) (string, string) {
	res := session.runWrite(opSessionCreate, map[string]int{"timeout": changeRollbackSeconds * 2})
	var rpc struct {
		ID string `json:"ubus_rpc_session"`
	}
	if res.Status != "ok" || json.Unmarshal([]byte(res.Output), &rpc) != nil || rpc.ID == "" {
		return "failed", "could not open an rpcd session on the device"
	}
	defer session.runWrite(opSessionDestroy, map[string]string{"ubus_rpc_session": rpc.ID})
	if res = session.runWrite(opSessionGrant, map[string]any{"ubus_rpc_session": rpc.ID, "scope": "uci",
		"objects": [][]string{{"dhcp", "read"}, {"dhcp", "write"}}}); res.Status != "ok" {
		return "failed", "could not grant access to the DHCP settings; nothing was applied"
	}
	op, params := reservationStage(rpc.ID, plan)
	if plan.Op == reservationOpPool {
		op, params = poolStage(rpc.ID, *plan.Pool)
	}
	if res = session.runWrite(op, params); res.Status != "ok" {
		return "failed", op.Label + " failed; nothing was applied"
	}
	if res = session.runWrite(opUCIApply, map[string]any{"ubus_rpc_session": rpc.ID, "rollback": true, "timeout": changeRollbackSeconds}); res.Status != "ok" {
		return "failed", "the device refused to apply (another apply may be pending); nothing was applied"
	}
	rollback := func(reason string) (string, string) {
		if res := session.runWrite(opUCIRollback, map[string]string{"ubus_rpc_session": rpc.ID}); res.Status != "ok" {
			return "rolled_back", reason + "; the device's rollback timer will restore the previous configuration within " + strconv.Itoa(changeRollbackSeconds) + " seconds"
		}
		return "rolled_back", reason + "; the previous configuration was restored"
	}
	verify, err := deps.open()
	if err != nil {
		return rollback("OpenManage could not reconnect after applying")
	}
	if !readBackMatches(verify, plan) {
		verify.Close()
		return rollback("the new " + planNoun(plan) + " did not read back")
	}
	res = verify.runWrite(opUCIConfirm, map[string]string{"ubus_rpc_session": rpc.ID})
	verify.Close()
	if res.Status != "ok" {
		return rollback("the device did not accept the confirmation")
	}
	detail := "applied, verified over a new connection, and confirmed"
	if msg := deps.snapshot(true); msg != "" {
		detail += "; the follow-up snapshot failed, so the next snapshot will show this change as drift"
	}
	return "applied", detail
}

func planNoun(plan reservationPlan) string {
	if plan.Op == reservationOpPool {
		return "DHCP pool setting"
	}
	return "reservation"
}

// readBackMatches reads the live state over the given (fresh) session and compares it with
// the plan exactly.
func readBackMatches(verify *deviceSession, plan reservationPlan) bool {
	if plan.Op == reservationOpPool {
		pools, err := readDHCPPools(verify)
		return err == nil && plan.Pool != nil && poolVerified(pools, *plan.Pool)
	}
	got, err := readDHCPHosts(verify)
	return err == nil && reservationVerified(got, plan)
}
