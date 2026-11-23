package main

import (
	"context"
	"net/http"
	"strings"
)

// POST /api/devices/{id}/setup-plan (OB0): the preview of one-button setup. It reads the stored
// configuration (never the device), builds the plan from the rule table and returns it. It
// writes nothing and sends nothing to any device. The request holds answers only; there is no
// field a secret could travel in.

type setupPlanResponse struct {
	Plan      setupPlan       `json:"plan"`
	Profile   *networkProfile `json:"profile,omitempty"` // what the other access points agree on
	Conflicts []string        `json:"conflicts"`
	MeshWpad  *meshWpadResult `json:"mesh_wpad,omitempty"`
}

func setupRoleOf(deviceRole string) string {
	switch deviceRole {
	case "router":
		return setupRoleRouter
	case "ap", "access_point":
		return setupRoleAP
	}
	return ""
}

// storedUserPackages counts the device's stored packages marked user-installed, and whether a
// full wpad (not mini or basic) is among them.
func (a *app) storedPackageFacts(ctx context.Context, deviceID string) (userInstalled int, fullWpad bool, err error) {
	rows, err := a.db.Query(ctx, `SELECT key, fields->>'user_installed' FROM device_records WHERE device_id=$1 AND category='device' AND entity='package'`, deviceID)
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var user *string
		if err := rows.Scan(&name, &user); err != nil {
			return 0, false, err
		}
		if user != nil && *user == "true" {
			userInstalled++
		}
		if strings.HasPrefix(name, "wpad-") && !strings.HasSuffix(name, "-mini") && !strings.HasSuffix(name, "-basic") {
			fullWpad = true
		}
	}
	return userInstalled, fullWpad, rows.Err()
}

// routerAddress is the address of the enrolled router, or the device's own gateway when no
// router is enrolled. An access point uses it as gateway and DNS.
func (a *app) routerAddress(ctx context.Context, cfg uciConfig) string {
	var addr string
	if err := a.db.QueryRow(ctx, `SELECT address FROM devices WHERE role='router' ORDER BY created_at LIMIT 1`).Scan(&addr); err == nil && addr != "" {
		return addr
	}
	return cfg["network.lan.gateway"]
}

func (a *app) previewSetupPlan(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_setup_plan") {
		return
	}
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in setupAnswers
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid setup request")
		return
	}
	var deviceRole string
	if err := a.db.QueryRow(r.Context(), `SELECT role FROM devices WHERE id=$1`, id).Scan(&deviceRole); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	role := setupRoleOf(deviceRole)
	if role == "" {
		writeError(w, http.StatusConflict, "give this device the role access point or router first")
		return
	}
	sc, found, err := a.stateConfigOf(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the stored configuration")
		return
	}
	if !found {
		writeError(w, http.StatusConflict, "read this device first: setup plans from what OpenManage has stored")
		return
	}
	users, fullWpad, err := a.storedPackageFacts(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the stored packages")
		return
	}
	in.FullWpad = in.FullWpad || fullWpad
	if in.GatewayDNS == "" && role == setupRoleAP {
		in.GatewayDNS = a.routerAddress(r.Context(), sc.Cfg)
	}
	resp := setupPlanResponse{Plan: buildSetupPlan(role, sc.Cfg, users, in), Conflicts: []string{}}
	if role == setupRoleAP && in.Mesh {
		nodes, err := a.meshNodes(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the stored mesh packages")
			return
		}
		m := meshWpadCheck(nodes)
		resp.MeshWpad = &m
		if reason := meshBlockReason(m); reason != "" {
			resp.Plan.Blocked = append(resp.Plan.Blocked, reason)
		} else {
			resp.Plan.Notes = append(resp.Plan.Notes, m.Message)
		}
	}
	if role == setupRoleAP {
		if devs, err := a.stateDevicesWithConfig(r.Context()); err == nil {
			var cfgs []uciConfig
			for _, d := range devs {
				if d.ID == id {
					continue
				}
				var other string
				if a.db.QueryRow(r.Context(), `SELECT role FROM devices WHERE id=$1`, d.ID).Scan(&other) != nil || setupRoleOf(other) != setupRoleAP {
					continue
				}
				if oc, ok, err := a.stateConfigOf(r.Context(), d.ID); err == nil && ok {
					cfgs = append(cfgs, oc.Cfg)
				}
			}
			if len(cfgs) > 0 {
				p, conflicts := deriveNetworkProfile(cfgs)
				resp.Profile, resp.Conflicts = &p, append(resp.Conflicts, conflicts...)
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}
