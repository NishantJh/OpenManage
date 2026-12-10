package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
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
	markReservedDevices(out)
	return out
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

// fillVLANPlanInputsFromStoreData populates plan inputs from stored snapshots, stored
// port observations, and board capabilities (no live SSH), and collects extra IPAM
// subnets across stored configurations.
func fillVLANPlanInputsFromStoreData(devices []vlanPlanInput, configs map[string]stateConfig, obsBy map[string]vlanObservation, capsBy map[string]deviceCapabilities) ([]vlanPlanInput, []string) {
	out := append([]vlanPlanInput(nil), devices...)
	var extraSubnets []string
	seenSubnet := map[string]bool{}
	for _, sc := range configs {
		for _, sub := range ipamSubnets(sc.Cfg) {
			if sub.CIDR != "" && !seenSubnet[sub.CIDR] {
				seenSubnet[sub.CIDR] = true
				extraSubnets = append(extraSubnets, sub.CIDR)
			}
		}
	}
	for i := range out {
		d := &out[i]
		if c, ok := capsBy[d.ID]; ok {
			d.SwitchHint = c.SwitchKind
		}
		sc, haveCfg := configs[d.ID]
		obs, haveObs := obsBy[d.ID]
		if !haveCfg || !haveObs {
			d.Reachable = false
			d.Reason = "no stored snapshot or port reading yet; run Refresh on Connections first"
			continue
		}
		d.Reachable = true
		d.Cfg = sc.Cfg
		d.Obs = obs
		d.Net = parseNetworkConfig(sc.Cfg)
		d.Firewall = parseFirewallConfig(sc.Cfg)
	}
	markReservedDevices(out)
	return out, extraSubnets
}

func (a *app) loadPlanSwitchHints(ctx context.Context) []vlanManualSwitchInfo {
	if a == nil || a.db == nil {
		return nil
	}
	apBySwitch := map[string][]string{}
	if rows, err := a.db.Query(ctx, `SELECT u.uplink_name, d.name
		FROM device_uplinks u JOIN devices d ON d.id=u.device_id
		WHERE u.uplink_kind='switch' AND u.uplink_name <> '' ORDER BY d.name`); err == nil {
		for rows.Next() {
			var swName, apName string
			if rows.Scan(&swName, &apName) == nil {
				apBySwitch[swName] = append(apBySwitch[swName], apName)
			}
		}
		if rows.Err() != nil {
			clear(apBySwitch)
		}
		rows.Close()
	}
	rows, err := a.db.Query(ctx, `SELECT name, address, port_count FROM network_switches ORDER BY lower(name), id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []vlanManualSwitchInfo
	for rows.Next() {
		var s vlanManualSwitchInfo
		if rows.Scan(&s.Name, &s.Address, &s.PortCount) == nil {
			s.APNames = apBySwitch[s.Name]
			out = append(out, s)
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

func (a *app) loadVLANPlanInputsFromStore(ctx context.Context) ([]vlanPlanInput, []string, []vlanManualSwitchInfo, int, string) {
	devices, status, msg := a.loadVLANPlanInputs(ctx)
	if status != 0 {
		return nil, nil, nil, status, msg
	}
	ids := make([]string, len(devices))
	for i := range devices {
		ids[i] = devices[i].ID
	}
	configs, err := a.stateConfigs(ctx, ids)
	if err != nil {
		if errors.Is(err, errEncryptionKeyMissing) {
			return nil, nil, nil, http.StatusServiceUnavailable, "stored configurations cannot be opened: server encryption key is not configured"
		}
		return nil, nil, nil, http.StatusInternalServerError, "could not load stored configurations"
	}
	obsBy, _, err := a.loadPortObservations(ctx, ids)
	if err != nil {
		return nil, nil, nil, http.StatusInternalServerError, "could not load stored port observations"
	}
	capsBy := make(map[string]deviceCapabilities, len(ids))
	for _, id := range ids {
		if caps, err := a.loadCapabilities(ctx, id); err == nil {
			capsBy[id] = caps
		}
	}
	filled, extraSubnets := fillVLANPlanInputsFromStoreData(devices, configs, obsBy, capsBy)
	return filled, extraSubnets, a.loadPlanSwitchHints(ctx), 0, ""
}

// postVLANPlan serves POST /api/network/vlan-plan. Admin only and read-only: reads stored
// snapshots, port observations, board capabilities, manual switches, and IPAM subnets without
// opening SSH to any device.
func (a *app) postVLANPlan(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	var in vlanPlanRequest
	if err := decodeJSONBody(w, r, vlanPlanBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid plan request")
		return
	}
	devices, extraSubnets, manualSwitches, status, msg := a.loadVLANPlanInputsFromStore(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	in.ExtraSubnets = append(in.ExtraSubnets, extraSubnets...)
	in.ManualSwitches = append(in.ManualSwitches, manualSwitches...)
	plan, msg := buildVLANPlan(devices, in, time.Now().UTC())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// markReservedDevices sets Reserved on every device that some device's DHCP config holds a
// MAC reservation (dhcp host with an ip) for. Such a device keeps its address when its
// DHCP client id changes, so the DUID blocker does not apply. Detected from configs, not hardcoded.
func markReservedDevices(devices []vlanPlanInput) {
	reserved := map[string]bool{}
	for _, d := range devices {
		for _, sec := range uciSections(d.Cfg, "dhcp", "host") {
			ip := d.Cfg["dhcp."+sec+".ip"]
			if ip == "" || ip == "ignore" {
				continue
			}
			for _, raw := range strings.Fields(d.Cfg["dhcp."+sec+".mac"]) {
				if m, ok := normalizeMAC(raw); ok {
					reserved[m] = true
				}
			}
		}
	}
	for i := range devices {
		if m, ok := normalizeMAC(devices[i].MAC); ok && reserved[m] {
			devices[i].Reserved = true
		}
	}
}
