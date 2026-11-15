package main

import (
	"context"
	"net/http"
	"strings"
)

// HTTP surface of the address plan (plan.md Section 11, phase I5). Reading: administrators
// and operators (proposals) or any signed-in role (roles only). Changing roles and tags:
// administrators only. Responses carry addresses and masked MAC hints, never a full MAC.

type planRoleJSON struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Name       string `json:"name"`
	Start      string `json:"start"`
	End        string `json:"end"`
	Clients    int    `json:"clients"`
}

type planTagJSON struct {
	DeviceID string `json:"device_id"`
	IP       string `json:"ip"`
	MACHint  string `json:"mac_hint"`
	Role     string `json:"role"`
}

// planSuggestionJSON is a hostname-based role hint for an untagged live client.
type planSuggestionJSON struct {
	DeviceID string `json:"device_id"`
	IP       string `json:"ip"`
	MACHint  string `json:"mac_hint"`
	Role     string `json:"role"`
}

func (a *app) loadPlanTags(ctx context.Context, deviceID string) (map[string]string, error) {
	rows, err := a.db.Query(ctx, `SELECT mac_digest, role FROM ipam_plan_tags WHERE device_id=$1`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var d, r string
		if err := rows.Scan(&d, &r); err != nil {
			return nil, err
		}
		out[d] = r
	}
	return out, rows.Err()
}

// getIPAMPlan serves GET /api/ipam/plan.
func (a *app) getIPAMPlan(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_i_p_a_m_plan") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	in, status, msg := a.loadIPAMInputs(ctx)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	v := buildIPAMView(in)
	roles, tagged, proposals := []planRoleJSON{}, []planTagJSON{}, []planProposal{}
	suggestions := []planSuggestionJSON{}
	for _, rt := range in.Routers {
		pr, err := loadPlanRoles(ctx, a.db, rt.DeviceID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the address plan")
			return
		}
		tags, err := a.loadPlanTags(ctx, rt.DeviceID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the address plan")
			return
		}
		subnets := routerSubnets(v, rt.DeviceID)
		all := planLiveClientsAll(append([]*ipamObservation{rt.Obs}, a.ipamObs.others(rt.DeviceID)...), subnets, tags, key, rt.DeviceID)
		clients := planTaggedClients(all)
		counts := map[string]int{}
		for _, c := range clients {
			counts[c.Role]++
			tagged = append(tagged, planTagJSON{DeviceID: rt.DeviceID, IP: c.IP, MACHint: maskMAC(c.MAC), Role: c.Role})
		}
		for _, x := range pr {
			roles = append(roles, planRoleJSON{DeviceID: rt.DeviceID, DeviceName: rt.Name, Name: x.Name, Start: x.Start, End: x.End, Clients: counts[x.Name]})
		}
		if !canDo(user.Role, "ipam_see_names") {
			continue
		}
		// Suggest a defined role for untagged clients whose hostname gives a clear hint. It is
		// only a hint: tagging stays a manual, audited action.
		for _, c := range all {
			if c.Role != "" {
				continue
			}
			if role := suggestPlanRoleFor(c.MAC, c.Hostname, pr); role != "" {
				suggestions = append(suggestions, planSuggestionJSON{DeviceID: rt.DeviceID, IP: c.IP, MACHint: maskMAC(c.MAC), Role: role})
			}
		}
		reserved := map[string]bool{}
		for _, res := range ipamReservations(rt.Cfg) {
			for _, m := range res.MACs {
				reserved[m] = true
			}
		}
		proposals = append(proposals, planProposals(v, rt.DeviceID, pr, clients, reserved)...)
	}
	if !canDo(user.Role, "ipam_see_names") {
		tagged = []planTagJSON{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"mode": "ask", "roles": roles, "tagged": tagged, "proposals": proposals, "suggestions": suggestions})
}

type planRoleRequest struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// putPlanRole serves PUT /api/devices/{id}/ipam-plan/roles/{name} (administrators).
func (a *app) putPlanRole(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_plan_role") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	deviceID, name := strings.ToLower(r.PathValue("id")), strings.ToLower(strings.TrimSpace(r.PathValue("name")))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in planRoleRequest
	if err := decodeJSONBody(w, r, planBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid role")
		return
	}
	in.Start, in.End = strings.TrimSpace(in.Start), strings.TrimSpace(in.End)
	ctx := r.Context()
	v, ok := a.loadIPAMView(w, r)
	if !ok {
		return
	}
	if !isDHCPRouter(v, deviceID) {
		writeError(w, http.StatusNotFound, "that device is not a DHCP host")
		return
	}
	lo, hi, msg := validatePlanRole(name, in.Start, in.End, routerSubnets(v, deviceID))
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the role")
		return
	}
	defer tx.Rollback(ctx)
	// One writer per router at a time, so the overlap check and the insert cannot interleave.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ipam-plan-roles:'||$1::text, 0))`, deviceID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the role")
		return
	}
	existing, err := loadPlanRoles(ctx, tx, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the address plan")
		return
	}
	if other := planRangesOverlap(existing, name, lo, hi); other != "" {
		writeError(w, http.StatusConflict, "the range overlaps the "+other+" role")
		return
	}
	known := false
	for _, e := range existing {
		known = known || e.Name == name
	}
	if !known && len(existing) >= planMaxRolesPerRouter {
		writeError(w, http.StatusConflict, "a router can have at most 12 roles")
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO ipam_plan_roles(device_id,name,range_start,range_end,updated_by) VALUES($1,$2,$3,$4,NULLIF($5,'')::uuid)
		ON CONFLICT (device_id,name) DO UPDATE SET range_start=EXCLUDED.range_start, range_end=EXCLUDED.range_end, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
		deviceID, name, in.Start, in.End, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the role")
		return
	}
	if err = setUserFact(ctx, tx, ufIPAMPlan, "role:"+deviceID+":"+name, user.ID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the role")
		return
	}
	defer a.invalidateNetworkState()
	if err = insertAuditEvent(ctx, tx, user.ID, "ipam.plan.role_set", "device", deviceID, map[string]any{"role": name, "start": in.Start, "end": in.End}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the role")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the role")
		return
	}
	a.wakePlanAuto(deviceID)
	w.WriteHeader(http.StatusNoContent)
}

// deletePlanRole serves DELETE /api/devices/{id}/ipam-plan/roles/{name}. Tags of the role go
// with it; no device is touched.
func (a *app) deletePlanRole(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "delete_plan_role") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	deviceID, name := strings.ToLower(r.PathValue("id")), strings.ToLower(strings.TrimSpace(r.PathValue("name")))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the role")
		return
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM ipam_plan_roles WHERE device_id=$1 AND name=$2`, deviceID, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the role")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "role not found")
		return
	}
	if err = setUserFact(ctx, tx, ufIPAMPlan, "role:"+deviceID+":"+name, user.ID, true); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the role")
		return
	}
	defer a.invalidateNetworkState()
	if err = insertAuditEvent(ctx, tx, user.ID, "ipam.plan.role_removed", "device", deviceID, map[string]any{"role": name}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the role")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the role")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type planTagRequest struct {
	IP   string `json:"ip"`
	Role string `json:"role"` // empty removes the tag
}

// putPlanTag serves PUT /api/devices/{id}/ipam-plan/tags (administrators). The client is the
// device live at the address; its MAC is resolved here, stored only as a keyed digest, and
// never returned.
func (a *app) putPlanTag(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_plan_tag") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in planTagRequest
	if err := decodeJSONBody(w, r, planBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid tag")
		return
	}
	in.Role = strings.ToLower(strings.TrimSpace(in.Role))
	if _, ok := strictIPv4(strings.TrimSpace(in.IP)); !ok {
		writeError(w, http.StatusBadRequest, "ip must be an IPv4 address")
		return
	}
	in.IP = strings.TrimSpace(in.IP)
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	ctx := r.Context()
	var isHost bool
	if err := a.db.QueryRow(ctx, `SELECT dhcp_host FROM devices WHERE id=$1`, deviceID).Scan(&isHost); err != nil || !isHost {
		writeError(w, http.StatusNotFound, "that device is not a DHCP host")
		return
	}
	var own *ipamObservation
	if obs, ok := a.ipamObs.get(deviceID); ok {
		own = &obs
	}
	macs, perr := resolveMACsFromIP(in.IP, append([]*ipamObservation{own}, a.ipamObs.others(deviceID)...)...)
	if perr != nil {
		writeError(w, perr.Status, perr.Message)
		return
	}
	mac := macs[0]
	digest := planTagDigest(key, deviceID, mac)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the tag")
		return
	}
	defer tx.Rollback(ctx)
	action := "ipam.plan.tag_removed"
	if in.Role == "" {
		_, err = tx.Exec(ctx, `DELETE FROM ipam_plan_tags WHERE device_id=$1 AND mac_digest=$2`, deviceID, digest)
	} else {
		action = "ipam.plan.tag_set"
		var n int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM ipam_plan_roles WHERE device_id=$1 AND name=$2`, deviceID, in.Role).Scan(&n); err == nil && n == 0 {
			writeError(w, http.StatusNotFound, "role not found")
			return
		}
		if err == nil {
			var tags int
			if err = tx.QueryRow(ctx, `SELECT count(*) FROM ipam_plan_tags WHERE device_id=$1 AND mac_digest<>$2`, deviceID, digest).Scan(&tags); err == nil && tags >= planMaxTagsPerRouter {
				writeError(w, http.StatusConflict, "too many tagged devices on this router")
				return
			}
		}
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO ipam_plan_tags(device_id,mac_digest,role,mac_hint,updated_by) VALUES($1,$2,$3,$4,NULLIF($5,'')::uuid)
				ON CONFLICT (device_id,mac_digest) DO UPDATE SET role=EXCLUDED.role, mac_hint=EXCLUDED.mac_hint, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
				deviceID, digest, in.Role, maskMAC(mac), user.ID)
		}
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufIPAMPlan, "tag:"+deviceID+":"+digest, user.ID, in.Role == "")
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, action, "device", deviceID, map[string]any{"role": in.Role, "ip": in.IP, "mac_hint": maskMAC(mac)})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the tag")
		return
	}
	a.wakePlanAuto(deviceID)
	w.WriteHeader(http.StatusNoContent)
}
