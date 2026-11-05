package main

import (
	"context"
	"net/http"
	"strings"
)

// One-click fixes for best-practice findings (plan pillar 7, C1c). A fix is only ever a
// settings batch built from the same typed fields the settings editor uses, so it goes
// through the Section 3 workflow: preview with a diff, baseline snapshot, apply with the
// device-side rollback timer, read back over a fresh SSH connection, then confirm.
// Findings with no safe automatic fix (open Wi-Fi, outdated security, WAN rules, SSH,
// UPnP, missing country code) get no fix; they need a human decision.

type practiceFixInfo struct {
	Summary    string `json:"summary"`
	Disruptive bool   `json:"disruptive"` // needs the disruption tickbox; Wi-Fi clients may reconnect
}

// practiceFix returns the batch that fixes the finding with this code on this
// configuration, or ok=false when the code has no fix or the fix does not apply (the
// section or option is missing, the value is already right, or the current value has no
// known safe replacement).
func practiceFix(cfg uciConfig, code string) ([]configBatchInput, practiceFixInfo, bool) {
	var key, value, summary string
	name, arg, _ := strings.Cut(code, ":")
	switch name {
	case "ntp_off":
		key, value, summary = "system.ntp.enabled", "1", "Turn time sync on"
	case "ap_dhcp_on":
		key, value, summary = "dhcp.lan.ignore", "1", "Turn the DHCP server off on this access point"
	case "wifi_no_pmf":
		key, value, summary = "wireless."+arg+".ieee80211w", "1", "Set management-frame protection to optional"
	case "wifi_wide_2g":
		key = "wireless." + arg + ".htmode"
		switch strings.ToUpper(cfg["wireless."+arg+".htmode"]) {
		case "HT40":
			value = "HT20"
		case "VHT40":
			value = "VHT20"
		case "HE40":
			value = "HE20"
		default:
			return nil, practiceFixInfo{}, false
		}
		summary = "Use a 20 MHz channel on the 2.4 GHz radio"
	case "mesh_on_ap":
		var ok bool
		if key, value, ok = meshOffChange(cfg, arg); !ok {
			return nil, practiceFixInfo{}, false
		}
		summary = "Turn off wireless meshing (the cable to the router is checked first)"
	default:
		return nil, practiceFixInfo{}, false
	}
	f, ok := settingsField(key)
	if !ok || !batchEditableField(f) || f.validate(value) != "" {
		return nil, practiceFixInfo{}, false
	}
	current, exists := readSettingFromConfig(cfg, f)
	if !exists || current == value || requiresExistingValueUnlock(f, current) {
		return nil, practiceFixInfo{}, false
	}
	return []configBatchInput{{Setting: key, Value: value}}, practiceFixInfo{Summary: summary, Disruptive: f.Risk == riskDisruptive}, true
}

type practiceFixRequest struct {
	DeviceID              string `json:"device_id"`
	Code                  string `json:"code"`
	AcknowledgeDisruption bool   `json:"acknowledge_disruption"`
}

// practiceFixPreview serves POST /api/settings/best-practice/fix. It re-reads the live
// device (the stored snapshot may be old), checks the problem is still there, and stores
// a normal settings-batch preview. The client then applies it through the existing
// POST /api/devices/{id}/config-change-batches/{change}/apply. Nothing changes on the device here.
func (a *app) practiceFixPreview(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var req practiceFixRequest
	if err := decodeJSONBody(w, r, 4096, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if !validUUID(req.DeviceID) || !practiceCodeRe.MatchString(req.Code) {
		writeError(w, http.StatusBadRequest, "invalid device or check")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "settings changes are disabled: server encryption key is not configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	var name, role string
	if err := a.db.QueryRow(ctx, `SELECT name, role FROM devices WHERE id=$1`, req.DeviceID).Scan(&name, &role); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	_, cfg, err := readDeviceUCIExport(ctx, a, req.DeviceID)
	if err != nil {
		status, msg := settingsReadError(err)
		writeError(w, status, msg)
		return
	}
	still := false
	for _, f := range practiceChecks(practiceDevice{ID: req.DeviceID, Name: name, Role: role, Cfg: cfg}) {
		if f.Code == req.Code {
			still = true
		}
	}
	if !still {
		writeError(w, http.StatusConflict, "the device no longer has this problem; run the checks again")
		return
	}
	changes, info, ok := practiceFix(cfg, req.Code)
	if !ok {
		writeError(w, http.StatusConflict, "this finding has no automatic fix")
		return
	}
	if info.Disruptive && !req.AcknowledgeDisruption {
		writeError(w, http.StatusBadRequest, "acknowledge that this change may make Wi-Fi clients reconnect")
		return
	}
	if strings.HasPrefix(req.Code, "mesh_on_ap:") {
		u, probed := a.probeMeshUplink(ctx, req.DeviceID)
		if !probed {
			writeError(w, http.StatusBadGateway, "could not check how this device reaches the router, so meshing was left on")
			return
		}
		if ok, why := meshUplinkProof(u); !ok {
			writeError(w, http.StatusConflict, "meshing was left on: "+why)
			return
		}
	}
	versions := settingsVersionMap(cfg, key)
	in := configBatchRequest{BaseVersions: versions, Changes: changes, AcknowledgeDisruption: req.AcknowledgeDisruption}
	needsAck, msg := validateConfigBatch(in)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	items, status, msg := buildConfigBatchItems(cfg, changes)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the settings preview")
		return
	}
	defer tx.Rollback(ctx)
	record, err := insertConfigBatchPreview(ctx, tx, user.ID, req.DeviceID, items, versions, needsAck)
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "best_practice.fix_previewed", "device", req.DeviceID, map[string]any{"code": req.Code, "change_id": record.ID})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the settings preview")
		return
	}
	writeJSON(w, http.StatusCreated, configChangeBatch{configChangeRecord: record, Changes: items, DisruptionAcknowledged: needsAck})
}
