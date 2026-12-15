package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// D2 live link status for Dual WAN (docs/dev/design/dual-wan.md).
// GET /api/devices/{id}/mwan3-status reads only stored volatile facts (network / wan link).
// POST /api/devices/{id}/mwan3-status/check runs `ubus call mwan3 status` live, stores the
// parsed per-interface status in device_records, and returns it.

const entityWanLink = "wan link"

var mwan3StatusOperation = readOperation(
	"mwan3_status",
	"Read internet backup status",
	"ubus call mwan3 status 2>/dev/null || true",
)

type mwan3InterfaceStatus struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Enabled    bool   `json:"enabled"`
	Running    bool   `json:"running"`
	Up         bool   `json:"up"`
	Tracking   string `json:"tracking,omitempty"`
	OnlineSec  int64  `json:"online_sec"`
	OfflineSec int64  `json:"offline_sec"`
	UptimeSec  int64  `json:"uptime_sec"`
}

type mwan3StatusResponse struct {
	CheckedAt  string                 `json:"checked_at,omitempty"`
	Interfaces []mwan3InterfaceStatus `json:"interfaces"`
}

func parseMwan3Status(raw string) []mwan3InterfaceStatus {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var doc struct {
		Interfaces map[string]struct {
			Status   string `json:"status"`
			Enabled  bool   `json:"enabled"`
			Running  bool   `json:"running"`
			Up       bool   `json:"up"`
			Tracking string `json:"tracking"`
			Online   int64  `json:"online"`
			Offline  int64  `json:"offline"`
			Uptime   int64  `json:"uptime"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || len(doc.Interfaces) == 0 {
		return nil
	}
	out := make([]mwan3InterfaceStatus, 0, len(doc.Interfaces))
	for name, st := range doc.Interfaces {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		status := strings.TrimSpace(st.Status)
		if status == "" {
			if st.Up {
				status = "online"
			} else {
				status = "offline"
			}
		}
		out = append(out, mwan3InterfaceStatus{
			Name:       name,
			Status:     status,
			Enabled:    st.Enabled,
			Running:    st.Running,
			Up:         st.Up,
			Tracking:   strings.TrimSpace(st.Tracking),
			OnlineSec:  st.Online,
			OfflineSec: st.Offline,
			UptimeSec:  st.Uptime,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (a *app) ingestMwan3Status(ctx context.Context, source, deviceID string, items []mwan3InterfaceStatus) error {
	recs := make([]deviceRecord, 0, len(items))
	for _, it := range items {
		recs = append(recs, deviceRecord{
			Category: "network",
			Entity:   entityWanLink,
			Key:      it.Name,
			Fields: map[string]string{
				"status":      it.Status,
				"enabled":     strconv.FormatBool(it.Enabled),
				"running":     strconv.FormatBool(it.Running),
				"up":          strconv.FormatBool(it.Up),
				"tracking":    it.Tracking,
				"online_sec":  strconv.FormatInt(it.OnlineSec, 10),
				"offline_sec": strconv.FormatInt(it.OfflineSec, 10),
				"uptime_sec":  strconv.FormatInt(it.UptimeSec, 10),
			},
		})
	}
	return a.ingestRecords(ctx, source, deviceID, recordWrite{
		Records: recs,
		Replace: func(category, entity string) bool {
			return category == "network" && entity == entityWanLink
		},
	})
}

func (a *app) loadStoredMwan3Status(ctx context.Context, deviceID string) (mwan3StatusResponse, error) {
	rows, err := a.db.Query(ctx,
		`SELECT key, fields, updated_at FROM device_records WHERE device_id=$1 AND category='network' AND entity=$2 ORDER BY key`,
		deviceID, entityWanLink)
	if err != nil {
		return mwan3StatusResponse{Interfaces: []mwan3InterfaceStatus{}}, err
	}
	defer rows.Close()
	resp := mwan3StatusResponse{Interfaces: []mwan3InterfaceStatus{}}
	var latest time.Time
	for rows.Next() {
		var key string
		var raw []byte
		var updatedAt time.Time
		if err := rows.Scan(&key, &raw, &updatedAt); err != nil {
			return mwan3StatusResponse{Interfaces: []mwan3InterfaceStatus{}}, err
		}
		if updatedAt.After(latest) {
			latest = updatedAt
		}
		var f map[string]string
		_ = json.Unmarshal(raw, &f)
		onlineSec, _ := strconv.ParseInt(f["online_sec"], 10, 64)
		offlineSec, _ := strconv.ParseInt(f["offline_sec"], 10, 64)
		uptimeSec, _ := strconv.ParseInt(f["uptime_sec"], 10, 64)
		resp.Interfaces = append(resp.Interfaces, mwan3InterfaceStatus{
			Name:       key,
			Status:     f["status"],
			Enabled:    f["enabled"] == "true",
			Running:    f["running"] == "true",
			Up:         f["up"] == "true",
			Tracking:   f["tracking"],
			OnlineSec:  onlineSec,
			OfflineSec: offlineSec,
			UptimeSec:  uptimeSec,
		})
	}
	if !latest.IsZero() {
		resp.CheckedAt = latest.UTC().Format(time.RFC3339)
	}
	return resp, rows.Err()
}

func (a *app) getMwan3Status(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_status") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	resp, err := a.loadStoredMwan3Status(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read internet backup status")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *app) checkMwan3Status(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "read_device_status") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := settingsReadError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openPooledDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not reach the device")
		return
	}
	defer session.Close()
	res := session.run(mwan3StatusOperation)
	if res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "could not read internet backup status from the device")
		return
	}
	items := parseMwan3Status(res.Output)
	if err := a.ingestMwan3Status(context.WithoutCancel(ctx), ingestSourceManual, deviceID, items); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save internet backup status")
		return
	}
	resp := mwan3StatusResponse{
		CheckedAt:  time.Now().UTC().Format(time.RFC3339),
		Interfaces: items,
	}
	if resp.Interfaces == nil {
		resp.Interfaces = []mwan3InterfaceStatus{}
	}
	writeJSON(w, http.StatusOK, resp)
}
