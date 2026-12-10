package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// Device-data slice S12 (docs/device-data.md 8.3): the topology page and the VLAN reads keep
// what a device told them in the store, and the topology page opens from the store without SSH.
// What the fixed port read (vlanObservationOperation) returns is stored as typed observations:
//
//	network / port           (key = interface)  kind, up, speed_mbps, bridge
//	network / forwarding     (key = MAC)        port it was learned on
//	network / arp            (key = IPv4)       MAC
//	network / live route     (key = CIDR)       route the device holds
//	network / port summary   (key "ports")      release
//
// Ports, forwarding rows and ARP rows churn on every read, so they are volatile: stored, but they
// never produce a change or move the state version.
const (
	entityPort      = "port"
	entityForward   = "forwarding"
	entityARP       = "arp"
	entityLiveRoute = "live route"
	entityPortSum   = "port summary"

	vlanReasonNotRead = "Not read yet. Press Refresh to read the devices."
)

func isPortObservation(category, entity string) bool {
	if category != "network" {
		return false
	}
	switch entity {
	case entityPort, entityForward, entityARP, entityLiveRoute, entityPortSum:
		return true
	}
	return false
}

func portObservationRecords(obs vlanObservation) []deviceRecord {
	out := []deviceRecord{{Category: "network", Entity: entityPortSum, Key: "ports", Fields: map[string]string{"release": obs.Release}}}
	names := map[string]bool{}
	for n := range obs.Kinds {
		names[n] = true
	}
	for n := range obs.Links {
		names[n] = true
	}
	for n := range obs.MemberBridge {
		names[n] = true
	}
	for n := range names {
		l := obs.Links[n]
		f := map[string]string{"kind": obs.Kinds[n], "up": strconv.FormatBool(l.Up), "speed_mbps": strconv.Itoa(l.SpeedMbps)}
		put(f, "bridge", obs.MemberBridge[n])
		if _, ok := obs.Links[n]; ok {
			f["linked"] = "true"
		}
		out = append(out, deviceRecord{Category: "network", Entity: entityPort, Key: n, Fields: f})
	}
	for mac, port := range obs.FDB {
		out = append(out, deviceRecord{Category: "network", Entity: entityForward, Key: mac, Fields: map[string]string{"port": port}})
	}
	for ip, mac := range obs.Neighbours {
		out = append(out, deviceRecord{Category: "network", Entity: entityARP, Key: ip, Fields: map[string]string{"mac": mac}})
	}
	for _, cidr := range obs.Routes {
		out = append(out, deviceRecord{Category: "network", Entity: entityLiveRoute, Key: cidr, Fields: map[string]string{"cidr": cidr}})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id() < out[j].id() })
	return out
}

// ingestPortObservation stores one fixed port read. The newest read replaces the device's
// earlier one. Best effort: a store failure never fails the read.
func (a *app) ingestPortObservation(ctx context.Context, source, deviceID string, obs vlanObservation) {
	a.recordLinkEvents(ctx, deviceID, obs)
	w := recordWrite{
		Records: portObservationRecords(obs),
		Replace: isPortObservation,
	}
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	if err := a.ingestRecords(ictx, source, deviceID, w); err != nil {
		log.Printf("port observations could not be stored for device %s", deviceID)
	}
}

// loadPortObservations reads the stored port observation of each device. A device with no stored
// summary row has none (ok false). at is when the newest row was read.
func (a *app) loadPortObservations(ctx context.Context, deviceIDs []string) (map[string]vlanObservation, map[string]time.Time, error) {
	obsBy, atBy := map[string]vlanObservation{}, map[string]time.Time{}
	if len(deviceIDs) == 0 {
		return obsBy, atBy, nil
	}
	rows, err := a.db.Query(ctx, `SELECT device_id::text, entity, key, fields, read_at FROM device_records
		WHERE category='network' AND entity IN ('port','forwarding','arp','live route','port summary')
		AND device_id = ANY($1::uuid[])`, deviceIDs)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, entity, key string
		var f map[string]string
		var at time.Time
		if err := rows.Scan(&id, &entity, &key, &f, &at); err != nil {
			return nil, nil, err
		}
		o, seen := obsBy[id]
		if !seen {
			o = vlanObservation{Kinds: map[string]string{}, Links: map[string]vlanLinkState{}, MemberBridge: map[string]string{},
				Neighbours: map[string]string{}, FDB: map[string]string{}}
		}
		switch entity {
		case entityPortSum:
			o.Release = f["release"]
			atBy[id] = at
		case entityPort:
			if f["kind"] != "" {
				o.Kinds[key] = f["kind"]
			}
			if f["linked"] == "true" {
				speed, _ := strconv.Atoi(f["speed_mbps"])
				o.Links[key] = vlanLinkState{Up: f["up"] == "true", SpeedMbps: speed}
			}
			if f["bridge"] != "" {
				o.MemberBridge[key] = f["bridge"]
			}
		case entityForward:
			o.FDB[key] = f["port"]
		case entityARP:
			o.Neighbours[key] = f["mac"]
		case entityLiveRoute:
			o.Routes = append(o.Routes, key)
		}
		obsBy[id] = o
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for id, o := range obsBy {
		if _, ok := atBy[id]; !ok {
			delete(obsBy, id) // no summary row: not a complete read
			continue
		}
		o.Routes = uniqueSorted(o.Routes)
		obsBy[id] = o
	}
	return obsBy, atBy, nil
}

// fillVLANInputsFromStore gives every device the stored configuration and port observation, with
// no device contact. Devices with nothing stored stay unreadable with a plain "not read yet".
// Only devices that are not already read (Reachable) are filled.
func (a *app) fillVLANInputsFromStore(ctx context.Context, devices []vlanDeviceInput) ([]vlanDeviceInput, error) {
	out := append([]vlanDeviceInput(nil), devices...)
	ids := make([]string, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	obsBy, atBy, err := a.loadPortObservations(ctx, ids)
	if err != nil {
		return nil, err
	}
	cfgBy, err := a.stateConfigs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		d := &out[i]
		if d.Reachable {
			continue
		}
		obs, hasObs := obsBy[d.ID]
		sc, hasCfg := cfgBy[d.ID]
		if !hasObs || !hasCfg || sc.Err != nil {
			if d.Reason == "" {
				d.Reason = vlanReasonNotRead
			}
			continue
		}
		d.Obs, d.Cfg, d.Reachable = obs, parseNetworkConfig(sc.Cfg), true
		d.Reason = ""
		d.ReadAt = atBy[d.ID]
		if sc.ReadAt.Before(d.ReadAt) {
			d.ReadAt = sc.ReadAt
		}
	}
	return out, nil
}

// loadVLANTopologyDevices lists enrolled devices with their wiring, labels and status.
func (a *app) loadVLANTopologyDevices(ctx context.Context) ([]vlanDeviceInput, int, string) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, d.address, d.role, d.status,
			COALESCE(ul.kind,'auto'), COALESCE(ul.name,''), COALESCE(ul.port,''), COALESCE(ul.local_port,''),
			COALESCE(df.mac,''),
			COALESCE((SELECT jsonb_object_agg(pl.port,pl.label) FROM device_port_labels pl WHERE pl.device_id=d.id),'{}'::jsonb)
		FROM devices d JOIN device_credentials c ON c.device_id=d.id
		LEFT JOIN device_uplinks ul ON ul.device_id=d.id
		LEFT JOIN device_facts df ON df.device_id=d.id
		ORDER BY d.name`)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not load devices"
	}
	defer rows.Close()
	var devices []vlanDeviceInput
	for rows.Next() {
		var d vlanDeviceInput
		var status string
		var labels []byte
		if err := rows.Scan(&d.ID, &d.Name, &d.Address, &d.Role, &status, &d.UplinkKind, &d.UplinkName, &d.UplinkPort, &d.UplinkLocalPort, &d.MAC, &labels); err != nil {
			return nil, http.StatusInternalServerError, "could not read devices"
		}
		d.Offline = status == "offline"
		if len(labels) > 0 {
			_ = json.Unmarshal(labels, &d.PortLabels) // labels are optional display data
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
