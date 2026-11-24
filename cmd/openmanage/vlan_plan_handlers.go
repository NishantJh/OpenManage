package main

import (
	"context"
	"net/http"
	"sync"
	"time"
)

const (
	vlanPlanBodyLimit = 4 << 10
	vlanPlanTimeout   = 30 * time.Second
	vlanPlanOpTTL     = 10 * time.Second
)

// readVLANPlanDevices reads at most three devices at a time.
func (a *app) readVLANPlanDevices(ctx context.Context, devices []vlanPlanInput) []vlanPlanInput {
	out := append([]vlanPlanInput(nil), devices...)
	const workers = 3
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := range out {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			out[i] = a.readVLANPlanDevice(ctx, out[i])
		}()
	}
	wg.Wait()
	// The same live read is a poll: record its links, then attach the stored router-to-device
	// paths the planner reads (C7b). No extra device contact.
	a.refreshNetworkLinks(ctx)
	return a.attachVLANPaths(ctx, out)
}

func (a *app) readVLANPlanDevice(ctx context.Context, in vlanPlanInput) vlanPlanInput {
	target, err := a.loadDeviceTarget(ctx, in.ID)
	if err != nil {
		in.Reason = vlanReasonNoSSH
		return in
	}
	session, err := openDeviceSession(ctx, target, vlanPlanOpTTL)
	if err != nil {
		in.Reason = vlanReasonNoSSH
		return in
	}
	defer session.Close()
	obs := session.run(vlanObservationOperation)
	export := session.run(withTimeout(vlanPlanOpTTL, settingsExportOperation))
	if obs.Status != "ok" || export.Status != "ok" {
		in.Reason = vlanReasonUnread
		return in
	}
	a.ingestLiveExport(ctx, ingestSourceRefresh, in.ID, "", false, export.Output)
	cfg, err := parseUCIExport(export.Output)
	if err != nil {
		in.Reason = vlanReasonUnread
		return in
	}
	in.Obs = parseVLANObservation(obs.Output)
	a.ingestPortObservation(ctx, ingestSourceRefresh, in.ID, in.Obs)
	in.Cfg = cfg
	in.Net = parseNetworkConfig(cfg)
	in.Firewall = parseFirewallConfig(cfg)
	in.Reachable = true
	return in
}

// loadVLANPlanInputs lists enrolled devices with a credential. The caller reads them
// live. Returned status is 0 on success.
func (a *app) loadVLANPlanInputs(ctx context.Context) ([]vlanPlanInput, int, string) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, d.address, d.role, COALESCE(df.mac,'')
		FROM devices d JOIN device_credentials c ON c.device_id=d.id
		LEFT JOIN device_facts df ON df.device_id=d.id
		ORDER BY d.name`)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not load devices"
	}
	defer rows.Close()
	var devices []vlanPlanInput
	for rows.Next() {
		var d vlanPlanInput
		if err := rows.Scan(&d.ID, &d.Name, &d.Address, &d.Role, &d.MAC); err != nil {
			return nil, http.StatusInternalServerError, "could not read devices"
		}
		devices = append(devices, d)
	}
	if rows.Err() != nil {
		return nil, http.StatusInternalServerError, "could not read devices"
	}
	if len(devices) > vlanMaxDevices {
		devices = devices[:vlanMaxDevices]
	}
	return devices, 0, ""
}

// postVLANPlan serves POST /api/network/vlan-plan. Admin only: it reads the full UCI
// export, which can contain WireGuard and Wi-Fi keys. Nothing is stored or written.
func (a *app) postVLANPlan(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	var in vlanPlanRequest
	if err := decodeJSONBody(w, r, vlanPlanBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid plan request")
		return
	}
	devices, status, msg := a.loadVLANPlanInputs(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), vlanPlanTimeout)
	defer cancel()
	devices = a.readVLANPlanDevices(ctx, devices)
	plan, msg := buildVLANPlan(devices, in, time.Now().UTC())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
