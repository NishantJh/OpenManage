package main

import (
	"encoding/json"
	"net/http"
	"regexp"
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
	// DetectedUplink is read-only: what the last uplink probe saw. "wired" (a cable reaches
	// the gateway), "wireless" (a Wi-Fi link does), or "" when unknown. Ignored on PUT.
	DetectedUplink string `json:"detected_uplink,omitempty"`
}

// detectedUplinkFrom turns stored uplink-probe fields into "wired", "wireless" or "". A
// bridge counts only when the gateway port behind it is known to be wired or wireless.
func detectedUplinkFrom(fields map[string]string) string {
	switch fields["default_kind"] {
	case "wired":
		return "wired"
	case "wireless":
		return "wireless"
	case "bridge":
		if k := fields["port_kind"]; k == "wired" || k == "wireless" {
			return k
		}
	}
	return ""
}

func (a *app) getDeviceWiring(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_wiring") {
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
	var raw []byte
	if a.db.QueryRow(r.Context(), `SELECT fields::text FROM device_records WHERE device_id=$1 AND category='wifi' AND entity=$2 LIMIT 1`,
		deviceID, entityMeshUplink).Scan(&raw) == nil {
		var f map[string]string
		if json.Unmarshal(raw, &f) == nil {
			out.DetectedUplink = detectedUplinkFrom(f)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) putDeviceWiring(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_device_wiring") {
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
	if err = syncWiringLink(r.Context(), tx, deviceID, role, in.Uplink, in.Name, in.Port, in.LocalPort, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the wiring")
		return
	}
	if err = setUserFact(r.Context(), tx, ufWiring, deviceID, user.ID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the wiring")
		return
	}
	defer a.invalidateNetworkState()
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

// portNamePattern matches the interface names the topology reports (lan1, br-lan, phy0-ap0).
var portNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.@:-]{1,32}$`)

// patchDevicePortLabel sets or clears the optional human note on one port ("Living room TV").
// The note is display metadata only; it is never sent to a device or used for a plan.
func (a *app) patchDevicePortLabel(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "patch_device_port_label") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		Port  string `json:"port"`
		Label string `json:"label"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid port note")
		return
	}
	in.Port = strings.TrimSpace(in.Port)
	in.Label = strings.TrimSpace(in.Label)
	if !portNamePattern.MatchString(in.Port) {
		writeError(w, http.StatusBadRequest, "invalid port name")
		return
	}
	if len([]rune(in.Label)) > 80 ||
		strings.ContainsFunc(in.Label, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		writeError(w, http.StatusBadRequest, "the note must be at most 80 printable characters")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	defer tx.Rollback(r.Context())
	var exists bool
	if err = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM devices WHERE id=$1)`, deviceID).Scan(&exists); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	changed := true
	if in.Label == "" {
		tag, execErr := tx.Exec(r.Context(), `DELETE FROM device_port_labels WHERE device_id=$1 AND port=$2`, deviceID, in.Port)
		err = execErr
		if err == nil {
			changed = tag.RowsAffected() > 0
		}
	} else {
		_, err = tx.Exec(r.Context(), `INSERT INTO device_port_labels (device_id,port,label,updated_by) VALUES($1,$2,$3,$4)
			ON CONFLICT (device_id,port) DO UPDATE SET label=EXCLUDED.label,updated_at=NOW(),updated_by=EXCLUDED.updated_by`,
			deviceID, in.Port, in.Label, user.ID)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	if err = setUserFact(r.Context(), tx, ufWiring, deviceID+":"+in.Port, user.ID, in.Label == ""); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	defer a.invalidateNetworkState()
	// The note text itself is not logged: it is free text that could hold anything. A clear
	// that removed nothing is not an event either.
	if changed {
		if err = insertAuditEvent(r.Context(), tx, user.ID, "device.port_label", "device", deviceID,
			map[string]any{"port": in.Port, "has_label": in.Label != ""}); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the note")
			return
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"port": in.Port, "label": in.Label})
}
