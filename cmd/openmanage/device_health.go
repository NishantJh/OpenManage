package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

type healthCheckResponse struct {
	DeviceID  string            `json:"device_id"`
	CheckedAt time.Time         `json:"checked_at"`
	Status    string            `json:"status"`
	Results   []operationResult `json:"results"`
	Detail    *healthDetail     `json:"detail,omitempty"`
}

// boundedBuffer keeps at most limit bytes. It must not embed bytes.Buffer: io.Copy
// would then use the promoted ReadFrom and bypass the limit in Write.
type boundedBuffer struct {
	mu    sync.Mutex // an abandoned command can still write while the result is read
	buf   bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.limit - b.buf.Len()
	if remaining <= 0 {
		return 0, errors.New("output limit exceeded")
	}
	if len(p) > remaining {
		_, _ = b.buf.Write(p[:remaining])
		return remaining, errors.New("output limit exceeded")
	}
	return b.buf.Write(p)
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// markSignInFailed stops a device that refused the sign-in from showing as online. Scheduled
// checks are off by default, so a manual check must record it too.
func (a *app) markSignInFailed(ctx context.Context, deviceID string) {
	tag, err := a.db.Exec(ctx, `UPDATE devices SET status='degraded',updated_at=NOW() WHERE id=$1 AND status<>'degraded'`, deviceID)
	if err == nil && tag.RowsAffected() > 0 {
		a.invalidateNetworkState()
	}
}

func (a *app) runDeviceHealthCheck(w http.ResponseWriter, r *http.Request) {
	if _, ok := pathDeviceID(w, r); !ok {
		return
	}
	if !requireOperationRoles(w, r, healthOperations) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()

	target, err := a.loadDeviceTarget(ctx, r.PathValue("id"))
	switch {
	case err == nil:
	case errors.Is(err, errTargetNotFound):
		writeError(w, http.StatusNotFound, "device not found")
		return
	case errors.Is(err, errTargetNotPrivate):
		writeError(w, http.StatusUnprocessableEntity, "health checks only permit private IP addresses")
		return
	case errors.Is(err, errTargetNotEnrolled):
		writeError(w, http.StatusConflict, "device must be enrolled before running a health check")
		return
	case errors.Is(err, errTargetKeyUnavailable):
		writeError(w, http.StatusServiceUnavailable, "SSH operations are disabled: server encryption key is not configured")
		return
	case errors.Is(err, errTargetDecrypt):
		writeError(w, http.StatusInternalServerError, "stored SSH credential could not be decrypted; verify the configured encryption key and restore")
		return
	case errors.Is(err, errTargetBadCredential):
		writeError(w, http.StatusInternalServerError, "stored SSH credential is not a supported private key")
		return
	default:
		writeError(w, http.StatusInternalServerError, "could not load device")
		return
	}

	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	var dialErr *sshDialError
	if errors.As(err, &dialErr) {
		a.recordHealthCheckOutcome(r, "device.health_check.failed", target.ID, "connection_failed")
		writeError(w, http.StatusBadGateway, "could not connect to the enrolled device over SSH")
		return
	}
	if signInRefused(err) {
		a.markSignInFailed(r.Context(), target.ID)
	}
	if errors.Is(err, errHostKeyMismatch) {
		a.recordHealthCheckOutcome(r, "device.health_check.failed", target.ID, "host_key_changed")
		writeErrorCode(w, http.StatusConflict, hostKeyChangedCode, hostKeyChangedText)
		return
	}
	if signInRefused(err) {
		a.recordHealthCheckOutcome(r, "device.health_check.failed", target.ID, "ssh_or_host_key_failed")
		writeError(w, http.StatusBadGateway, "the device refused the sign-in")
		return
	}
	if err != nil {
		a.recordHealthCheckOutcome(r, "device.health_check.failed", target.ID, "ssh_or_host_key_failed")
		writeError(w, http.StatusBadGateway, "SSH connection or pinned host-key verification failed")
		return
	}
	defer session.Close()

	results := make([]operationResult, 0, len(healthOperations))
	failures := 0
	for _, op := range healthOperations {
		if ctx.Err() != nil {
			failures++
			results = append(results, operationResult{Name: op.Name, Label: op.Label, Status: "error", Error: "health check timed out"})
			break
		}
		result := session.run(op)
		if result.Status != "ok" {
			failures++
		}
		results = append(results, result)
	}

	var detail *healthDetail
	var offload *offloadRecord
	if ctx.Err() == nil {
		detail = collectHealthDetail(ctx, session)
		if res := session.run(offloadDetectOperation); res.Status == "ok" {
			if off := parseOffloadDetect(res.Output); off.Known {
				offload = &off
			}
		}
		// Reported, but it does not mark the device degraded: that status means SSH checks failed.
		if row, _, ok := a.checkWifiOnAir(ctx, session, target.ID); ok {
			results = append(results, row)
		}
	}

	deviceStatus := "online"
	outcome := "success"
	if failures > 0 {
		deviceStatus = "degraded"
		outcome = "partial"
	}
	inv := inventoryFromResults(results)
	// The LAN address rides the same session (C9), best effort and never added to the response
	// rows, so the raw answer is not exposed and a missing br-lan cannot degrade health.
	if res := session.run(bridgeMACOperation); res.Status == "ok" {
		inv.MAC = parseBridgeMAC(res.Output)
	}
	inv.Offload = offload
	// Manual checks also write devices.status, so they alert too; otherwise the next
	// scheduled check would read the new status as "unchanged" and stay silent. The device
	// work has its own timeout; persist with a fresh short context so a slow check still
	// records the result instead of returning 500.
	saveCtx, cancelSave := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelSave()
	var prevStatus string
	_ = a.db.QueryRow(saveCtx, `SELECT status FROM devices WHERE id=$1`, r.PathValue("id")).Scan(&prevStatus)
	tx, err := a.db.Begin(saveCtx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "health check completed but its result could not be persisted")
		return
	}
	defer tx.Rollback(saveCtx)
	statusChanged, err := bumpIfStatusChanges(saveCtx, tx, r.PathValue("id"), deviceStatus)
	if statusChanged {
		defer a.invalidateNetworkState()
	}
	if err == nil {
		_, err = tx.Exec(saveCtx, `UPDATE devices SET status=$1,last_seen_at=NOW(),updated_at=NOW() WHERE id=$2`,
			deviceStatus, r.PathValue("id"))
	}
	if err == nil {
		err = insertAuditEvent(saveCtx, tx, currentUser(r).ID, "device.health_check", "device", r.PathValue("id"), map[string]any{
			"device_name": target.Name, "outcome": outcome, "commands_run": len(results), "commands_failed": failures,
			"inventory_reported": inv.Model != "" || inv.Firmware != "",
		})
	}
	if err == nil {
		err = tx.Commit(saveCtx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "health check completed but its result could not be persisted")
		return
	}

	a.ingestFactsAs(saveCtx, ingestSourceManual, r.PathValue("id"), inv)
	a.ingestHealthDetail(saveCtx, ingestSourceManual, r.PathValue("id"), detail)
	a.alertDeviceStatus(ctx, r.PathValue("id"), target.Name, prevStatus, deviceStatus)
	// Last, on its own time: neighbours scanning takes longer than the device's own checks.
	hctx, cancelHeard := context.WithTimeout(r.Context(), healthListenLimit)
	defer cancelHeard()
	if row, ok := a.wifiHeardRow(hctx, r.PathValue("id")); ok && deviceStatus == "online" {
		results = append(results, row)
	}
	writeJSON(w, http.StatusOK, healthCheckResponse{
		DeviceID: r.PathValue("id"), CheckedAt: time.Now().UTC(), Status: deviceStatus, Results: results, Detail: detail,
	})
}

// recordHealthCheckOutcome writes a minimal, secret-free audit record for failed connection attempts.
func (a *app) recordHealthCheckOutcome(r *http.Request, action, deviceID, reason string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if err = insertAuditEvent(ctx, tx, user.ID, action, "device", deviceID, map[string]string{"reason": reason}); err == nil {
		_ = tx.Commit(ctx)
	}
}
