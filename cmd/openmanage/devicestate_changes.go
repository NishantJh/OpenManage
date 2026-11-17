package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// deviceChangeView is one "what changed" line in plain words. Only an Admin's lines carry
// setting values; never a secret.
type deviceChangeView struct {
	ID         int64     `json:"id"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Summary    string    `json:"summary"`
	Source     string    `json:"source"`
	Outside    bool      `json:"outside"`
	Reviewed   bool      `json:"reviewed"`
	At         time.Time `json:"at"`
}

const (
	deviceChangesDefault = 30
	deviceChangesMax     = 100
)

// listDeviceChanges serves GET /api/device-changes?device_id=&limit=. Read-only, every role;
// only an Admin sees old and new values in a line (store review R8). Only configuration changes are listed (facts and observations are
// not something a person changed). Outside changes are "reviewed" once someone chose Keep it.
func (a *app) listDeviceChanges(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_changes") {
		return
	}
	deviceID := r.URL.Query().Get("device_id")
	if deviceID != "" && !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	limit := deviceChangesDefault
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > deviceChangesMax {
			writeError(w, http.StatusBadRequest, "limit must be 1 to 100")
			return
		}
		limit = n
	}
	w.Header().Set("Cache-Control", "no-store")
	user, _ := r.Context().Value(userContextKey).(authUser)
	out, err := a.deviceChanges(r.Context(), deviceID, limit, user.Role == roleAdmin)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list changes")
		return
	}
	// A check that cannot run is said here too, so an empty list never reads as "nothing changed".
	problems, err := a.configCheckProblems(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list changes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": out, "check_problems": problems})
}

func (a *app) deviceChanges(ctx context.Context, deviceID string, limit int, withValues bool) ([]deviceChangeView, error) {
	rows, err := a.db.Query(ctx, `SELECT dc.id, dc.device_id::text, d.name, dc.category, dc.entity, dc.key, dc.field, dc.kind, dc.summary, dc.source,
			NOT dc.own_change, NOT (dc.own_change OR COALESCE(cs.drift AND cs.acknowledged_at IS NULL, false)), dc.created_at
		FROM device_changes dc JOIN devices d ON d.id=dc.device_id
		LEFT JOIN config_snapshots cs ON cs.id=dc.snapshot_id
		WHERE ($1 = '' OR dc.device_id::text = $1)
		ORDER BY dc.created_at DESC, dc.id DESC LIMIT $2`, deviceID, limit*4)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []deviceChangeView{}
	for rows.Next() {
		var v deviceChangeView
		var category, entity, key, field, kind string
		if err := rows.Scan(&v.ID, &v.DeviceID, &v.DeviceName, &category, &entity, &key, &field, &kind, &v.Summary, &v.Source, &v.Outside, &v.Reviewed, &v.At); err != nil {
			return nil, err
		}
		if !isConfigRecord(category, entity) || volatileRecord(category, entity) {
			continue
		}
		if !withValues {
			v.Summary = changeLineWithoutValues(v.DeviceName, category, entity, key, field, kind, v.Summary)
		}
		if len(out) < limit {
			out = append(out, v)
		}
	}
	return out, rows.Err()
}

// keepOutsideChanges serves POST /api/devices/{id}/changes/keep: "Keep it". It acknowledges
// every unreviewed outside change on the device. Nothing is written to the device.
func (a *app) keepOutsideChanges(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !requireOperationRoles(w, r, []operation{configExportOperation}) {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var newest int64
	err := a.db.QueryRow(r.Context(), `SELECT id FROM config_snapshots
		WHERE device_id=$1 AND drift AND acknowledged_at IS NULL ORDER BY captured_at DESC, id DESC LIMIT 1`, deviceID).Scan(&newest)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]any{"acknowledged": 0})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not keep the changes")
		return
	}
	n, err := a.acknowledgeDriftUpTo(r.Context(), user.ID, deviceID, newest)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not keep the changes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"acknowledged": n})
}
