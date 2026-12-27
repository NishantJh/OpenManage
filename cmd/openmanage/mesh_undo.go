package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Mesh undo (lab 2026-12-04): the state each mesh apply replaced is kept (sealed) so the app can
// put every node back: old channel, old or no mesh interface, and the bridge STP option. The
// undo reuses undoMeshSAEOneDevice (60 s rollback, read-back, confirm) one node at a time, newest
// apply first. Nothing runs on a GET. The old mesh key never leaves the sealed row.

type meshUndoRequest struct {
	DeviceIDs             []string `json:"device_ids"`
	CableConnected        bool     `json:"cable_connected"`
	AcknowledgeDisconnect bool     `json:"acknowledge_disconnect"`
}

type meshUndoResponse struct {
	Status string                `json:"status"`
	Nodes  []meshApplyNodeResult `json:"nodes"`
}

type meshUndoRow struct {
	ID   int64
	Undo meshNodeUndo
}

// meshUndoBudget is the worst-case time of undoing n nodes: per node one wireless restore and
// one STP restore.
func meshUndoBudget(n int) time.Duration {
	return time.Duration(n)*(meshUndoTimeout+time.Duration(meshSTPRollbackSeconds+90)*time.Second) + 60*time.Second
}

func meshUndoAAD(deviceID string) string { return "mesh-undo:" + deviceID }

// storeMeshUndo keeps the old state of one node that the apply just configured.
func (a *app) storeMeshUndo(ctx context.Context, userID string, u meshNodeUndo) error {
	key, err := encryptionKey()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(u)
	if err != nil {
		return err
	}
	sealed, err := sealSecret(key, raw, meshUndoAAD(u.DeviceID))
	if err != nil {
		return err
	}
	_, err = a.db.Exec(ctx, `INSERT INTO mesh_apply_undo(device_id,created_by,state) VALUES($1,NULLIF($2,'')::uuid,$3)`, u.DeviceID, userID, sealed)
	return err
}

// markMeshUndone closes the newest open record of a device (its state was restored).
func (a *app) markMeshUndone(ctx context.Context, deviceID string) {
	_, _ = a.db.Exec(ctx, `UPDATE mesh_apply_undo SET undone_at=NOW() WHERE id=(
		SELECT id FROM mesh_apply_undo WHERE device_id=$1 AND undone_at IS NULL ORDER BY id DESC LIMIT 1)`, deviceID)
}

// undoableMeshDevices lists devices with an open record (newest apply per device).
func (a *app) undoableMeshDevices(ctx context.Context) ([]string, error) {
	rows, err := a.db.Query(ctx, `SELECT DISTINCT device_id::text FROM mesh_apply_undo WHERE undone_at IS NULL ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// loadMeshUndoRows returns the newest open record of each device, newest first (the order to undo).
func (a *app) loadMeshUndoRows(ctx context.Context, ids []string) ([]meshUndoRow, error) {
	key, err := encryptionKey()
	if err != nil {
		return nil, err
	}
	rows, err := a.db.Query(ctx, `SELECT DISTINCT ON (device_id) id, device_id::text, state FROM mesh_apply_undo
		WHERE undone_at IS NULL AND device_id::text = ANY($1) ORDER BY device_id, id DESC`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []meshUndoRow
	for rows.Next() {
		var id int64
		var dev string
		var sealed []byte
		if err := rows.Scan(&id, &dev, &sealed); err != nil {
			return nil, err
		}
		raw, err := openSecret(key, sealed, meshUndoAAD(dev))
		if err != nil {
			return nil, err
		}
		var u meshNodeUndo
		if err := json.Unmarshal(raw, &u); err != nil {
			return nil, err
		}
		out = append(out, meshUndoRow{ID: id, Undo: u})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Newest record first: rows came back ordered by device, so order by id descending.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].ID > out[j-1].ID; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// undoNetworkMesh serves POST /api/network/mesh/undo: restore each listed node to its state
// before the mesh apply. Same gates as the apply (cable in, reconnect acknowledged). It stops at
// the first node that fails and leaves later ones untouched and still undoable.
func (a *app) undoNetworkMesh(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "undo_network_mesh") {
		return
	}
	var req meshUndoRequest
	if err := decodeJSONBody(w, r, 16*1024, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid mesh undo request")
		return
	}
	if _, err := encryptionKey(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "mesh undo is disabled: server encryption key is not configured")
		return
	}
	if !req.CableConnected {
		writeError(w, http.StatusBadRequest, "plug the Ethernet setup cables back in before undoing the mesh")
		return
	}
	if !req.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "acknowledge that the wired network pauses and Wi-Fi clients reconnect")
		return
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, raw := range req.DeviceIDs {
		id := strings.ToLower(strings.TrimSpace(raw))
		if !validUUID(id) {
			writeError(w, http.StatusBadRequest, "invalid device ID")
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > meshMaxNodes {
		writeError(w, http.StatusBadRequest, "choose 1 to 3 access points")
		return
	}
	rows, err := a.loadMeshUndoRows(r.Context(), ids)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the saved mesh state")
		return
	}
	if len(rows) == 0 {
		writeError(w, http.StatusConflict, "nothing to undo: no saved mesh state for these access points (already undone, or set up before undo was kept)")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := context.WithoutCancel(r.Context())
	resp := meshUndoResponse{Status: "applied", Nodes: []meshApplyNodeResult{}}
	progress := make([]jobDevice, len(rows))
	for i, row := range rows {
		progress[i] = jobDevice{ID: row.Undo.DeviceID, Name: row.Undo.Name}
	}
	job, err := a.startLongJob(ctx, "mesh_undo", "", progress)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	defer job.finish()
	for i, row := range rows {
		job.step(row.Undo.DeviceID, "Putting the old setting back")
		status, detail := a.undoMeshSAEOneDevice(ctx, row.Undo, user.ID)
		resp.Nodes = append(resp.Nodes, meshApplyNodeResult{DeviceID: row.Undo.DeviceID, Name: row.Undo.Name, Status: status, Detail: detail})
		if status == "applied" {
			job.done(row.Undo.DeviceID, "ok", "")
		} else {
			job.done(row.Undo.DeviceID, "failed", detail)
		}
		if status != "applied" {
			resp.Status = "failed"
			for _, rest := range rows[i+1:] {
				job.done(rest.Undo.DeviceID, "skipped", "Not changed.")
				resp.Nodes = append(resp.Nodes, meshApplyNodeResult{DeviceID: rest.Undo.DeviceID, Name: rest.Undo.Name, Status: "skipped", Detail: "not changed; undo it again after fixing " + row.Undo.Name})
			}
			break
		}
		a.markMeshUndone(ctx, row.Undo.DeviceID)
	}
	if tx, err := a.db.Begin(ctx); err == nil {
		_ = insertAuditEvent(ctx, tx, user.ID, "network.mesh.undo", "network_mesh", "", map[string]any{"devices": len(rows), "status": resp.Status})
		_ = tx.Commit(ctx)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}
