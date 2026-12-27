package main

import (
	"context"
	"net"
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
// isFullWpadName is true for a wpad build that can do 802.11k/v/r. wpad-basic-mbedtls ends in its TLS
// library, so a suffix test once took it for a full build and the setup plan then asked for 802.11v
// on a package that cannot do it. Use the one classifier.
func isFullWpadName(name string) bool {
	return strings.HasPrefix(name, "wpad-") && variantOfPackage(name) == variantFull
}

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
		if isFullWpadName(name) {
			fullWpad = true
		}
	}
	return userInstalled, fullWpad, rows.Err()
}

// routerAddress picks the gateway for an access point: the enrolled router that sits in the
// access point's own subnet, else the access point's own stored gateway, else the only enrolled
// router. It never guesses a router from another subnet. Empty means "ask the user".
func (a *app) routerAddress(ctx context.Context, cfg uciConfig, newAddress string) string {
	var routers []string
	if rows, err := a.db.Query(ctx, `SELECT address FROM devices WHERE role='router' ORDER BY created_at`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var addr string
			if rows.Scan(&addr) == nil && addr != "" {
				routers = append(routers, addr)
			}
		}
		if rows.Err() != nil {
			routers = nil
		}
	}
	return pickRouterAddress(cfg, newAddress, routers)
}

// pickRouterAddress is the pure part of routerAddress.
func pickRouterAddress(cfg uciConfig, newAddress string, routers []string) string {
	own := strings.TrimSpace(strings.Split(cfg["network.lan.ipaddr"], "\n")[0])
	ones := 24
	if _, n, err := net.ParseCIDR(own); err == nil {
		ones, _ = n.Mask.Size()
	} else if m := net.ParseIP(cfg["network.lan.netmask"]); m != nil && m.To4() != nil {
		ones, _ = net.IPMask(m.To4()).Size()
	}
	ref := strings.TrimSpace(newAddress)
	if ref == "" {
		ref = own
	}
	// An explicit prefix on the new address wins over the stored one.
	if _, n, err := net.ParseCIDR(ref); err == nil {
		ones, _ = n.Mask.Size()
	}
	if i := strings.Index(ref, "/"); i >= 0 {
		ref = ref[:i]
	}
	if ip := net.ParseIP(ref); ip != nil && ip.To4() != nil {
		subnet := &net.IPNet{IP: ip.Mask(net.CIDRMask(ones, 32)), Mask: net.CIDRMask(ones, 32)}
		for _, r := range routers {
			if rip := net.ParseIP(r); rip != nil && subnet.Contains(rip) {
				return r
			}
		}
		if gw := strings.TrimSpace(cfg["network.lan.gateway"]); gw != "" {
			if gip := net.ParseIP(gw); gip != nil && subnet.Contains(gip) {
				return gw
			}
		}
		return ""
	}
	if gw := strings.TrimSpace(cfg["network.lan.gateway"]); gw != "" {
		return gw
	}
	if len(routers) == 1 {
		return routers[0]
	}
	return ""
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
	in.WifiAbsent = a.deviceWifiAbsent(r.Context(), id)
	excluded, err := a.loadRoamingExcluded(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the excluded networks")
		return
	}
	in.NoRoam = excluded
	if in.GatewayDNS == "" && role == setupRoleAP {
		in.GatewayDNS = a.routerAddress(r.Context(), sc.Cfg, in.Address)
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
				// The device's own country wins over a vote of its neighbours: it is what this
				// radio is set to now, and a neighbour may sit in another country.
				if own := ownRadioCountry(sc.Cfg); own != "" && p.Country != own {
					if p.Country != "" {
						conflicts = append(conflicts, "Other access points use country "+p.Country+"; this device is set to "+own+", so "+own+" is kept.")
					}
					p.Country = own
				}
				resp.Profile, resp.Conflicts = &p, append(resp.Conflicts, conflicts...)
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// ownRadioCountry is the country this device's radios are set to now, or "" when none is set
// (or only the world placeholder 00, which means no regulatory choice was made).
func ownRadioCountry(cfg uciConfig) string {
	for _, r := range uciSections(cfg, "wireless", "wifi-device") {
		if v := strings.ToUpper(strings.TrimSpace(cfg["wireless."+r+".country"])); v != "" && v != "00" {
			return v
		}
	}
	return ""
}
