package main

import (
	"net/http"
	"strings"
)

// Device wiring (optional): physical port count and where the uplink goes. Port count 0 means
// auto (show only ports OpenManage can read). Uplink kind auto/router/switch; the switch name
// and port describe hardware OpenManage does not inventory and never configures.

type wiringResponse struct {
	PortCount int    `json:"port_count"`
	Uplink    string `json:"uplink_kind"`
	Name      string `json:"uplink_name"`
	Port      string `json:"uplink_port"`
	LocalPort string `json:"local_port"`
}

func (a *app) getDeviceWiring(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin", "operator", "readonly") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	out := wiringResponse{Uplink: "auto"}
	if err := a.db.QueryRow(r.Context(), `SELECT
			COALESCE((SELECT port_count FROM device_port_counts WHERE device_id=d.id),0),
			COALESCE((SELECT kind FROM device_uplinks WHERE device_id=d.id),'auto'),
			COALESCE((SELECT name FROM device_uplinks WHERE device_id=d.id),''),
			COALESCE((SELECT port FROM device_uplinks WHERE device_id=d.id),''),
			COALESCE((SELECT local_port FROM device_uplinks WHERE device_id=d.id),'')
		FROM devices d WHERE d.id=$1`, deviceID).Scan(&out.PortCount, &out.Uplink, &out.Name, &out.Port, &out.LocalPort); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) putDeviceWiring(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in wiringResponse
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid wiring")
		return
	}
	if in.PortCount < 0 || in.PortCount > 96 {
		writeError(w, http.StatusBadRequest, "the port count must be between 0 and 96 (0 means auto)")
		return
	}
	if in.Uplink == "" {
		in.Uplink = "auto"
	}
	if in.Uplink != "auto" && in.Uplink != "router" && in.Uplink != "switch" {
		writeError(w, http.StatusBadRequest, "the uplink must be auto, router or switch")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Port = strings.TrimSpace(in.Port)
	in.LocalPort = strings.TrimSpace(in.LocalPort)
	if len(in.Name) > 64 || len(in.Port) > 64 || len(in.LocalPort) > 64 ||
		strings.ContainsFunc(in.Name+in.Port+in.LocalPort, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		writeError(w, http.StatusBadRequest, "the switch name and ports must be short printable text")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the wiring")
		return
	}
	defer tx.Rollback(r.Context())
	var role string
	if err = tx.QueryRow(r.Context(), `SELECT role FROM devices WHERE id=$1`, deviceID).Scan(&role); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if role == "router" && in.Uplink != "auto" {
		writeError(w, http.StatusBadRequest, "the router is the top of the network; record its uplink port instead")
		return
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO device_port_counts (device_id,port_count,updated_by) VALUES($1,$2,$3)
		ON CONFLICT (device_id) DO UPDATE SET port_count=EXCLUDED.port_count,updated_at=NOW(),updated_by=EXCLUDED.updated_by`,
		deviceID, in.PortCount, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the wiring")
		return
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO device_uplinks (device_id,kind,name,port,local_port,updated_by) VALUES($1,$2,$3,$4,$5,$6)
		ON CONFLICT (device_id) DO UPDATE SET kind=EXCLUDED.kind,name=EXCLUDED.name,port=EXCLUDED.port,local_port=EXCLUDED.local_port,updated_at=NOW(),updated_by=EXCLUDED.updated_by`,
		deviceID, in.Uplink, in.Name, in.Port, in.LocalPort, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the wiring")
		return
	}
	if err = insertAuditEvent(r.Context(), tx, user.ID, "device.wiring", "device", deviceID,
		map[string]any{"port_count": in.PortCount, "uplink_kind": in.Uplink, "uplink_name": in.Name, "local_port": in.LocalPort}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the wiring")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the wiring")
		return
	}
	writeJSON(w, http.StatusOK, in)
}
