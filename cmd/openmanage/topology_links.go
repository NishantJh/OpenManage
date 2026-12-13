package main

import (
	"context"
	"sort"
)

const maxTopologyHops = 8

// computeLinkHops computes each non-router device's hop count from a managed router using stored
// network_links rows. Cycle-safe and capped at maxTopologyHops. In AP-only networks (no device
// with role "router"), or for orphan/cyclic/unknown links, no entry is returned so callers emit
// JSON null rather than 0.
func computeLinkHops(inputs []vlanDeviceInput, links []networkLink) map[string]int {
	routers := map[string]bool{}
	for _, d := range inputs {
		if d.Role == "router" {
			routers[d.ID] = true
		}
	}
	if len(routers) == 0 {
		return map[string]int{}
	}
	parentOf := map[string]networkLink{}
	for _, l := range links {
		if l.State == linkUnknown || l.ParentKind == linkInternet || l.ParentID == "" {
			continue
		}
		parentOf[string(l.ChildKind)+":"+l.ChildID] = l
	}
	out := map[string]int{}
	for _, d := range inputs {
		if routers[d.ID] {
			continue
		}
		curKey := string(linkDevice) + ":" + d.ID
		visited := map[string]bool{curKey: true}
		steps := 0
		for {
			l, ok := parentOf[curKey]
			if !ok {
				break
			}
			steps++
			if steps > maxTopologyHops {
				steps = maxTopologyHops
			}
			if l.ParentKind == linkDevice && routers[l.ParentID] {
				out[d.ID] = steps
				break
			}
			nextKey := string(l.ParentKind) + ":" + l.ParentID
			if visited[nextKey] {
				break // cycle detected: leave hops unknown (null)
			}
			visited[nextKey] = true
			curKey = nextKey
		}
	}
	return out
}

// topologyLinks turns the stored network_links rows into the topology page's link list, so the
// page, /api/network/links, network state, Map, Usage and IPAM all show the same parent and
// port. Pure: tests call it with fixed rows. The router has no uplink, so it gets no row; a
// device with no stored link gets an "unknown" row with a plain note. switchNames maps a stored
// switch id to its name (an unmanaged switch has no device row).
func topologyLinks(inputs []vlanDeviceInput, links []networkLink, switchNames map[string]string) []vlanTopologyLink {
	return topologyLinksWithRates(inputs, links, switchNames, nil, nil)
}

func topologyLinksWithRates(inputs []vlanDeviceInput, links []networkLink, switchNames map[string]string, wifiRates, wifiRetries map[string]int) []vlanTopologyLink {
	if len(inputs) > vlanMaxDevices {
		inputs = inputs[:vlanMaxDevices]
	}
	byID := map[string]vlanDeviceInput{}
	for _, d := range inputs {
		byID[d.ID] = d
	}
	stored := map[string]networkLink{}
	for _, l := range links {
		if l.ChildKind == linkDevice {
			stored[l.ChildID] = l
		}
	}
	hopsBy := computeLinkHops(inputs, links)
	sorted := append([]vlanDeviceInput(nil), inputs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	out := []vlanTopologyLink{}
	for _, d := range sorted {
		if d.Role == "router" {
			continue // the router has no uplink inside this LAN
		}
		link := vlanTopologyLink{DeviceID: d.ID, DeviceName: d.Name, Kind: "unknown"}
		if d.MAC != "" {
			link.MACHint = maskMAC(d.MAC)
		}
		l, ok := stored[d.ID]
		if !ok || l.ParentKind == linkInternet {
			link.Note = "No matching entry was found in any forwarding table. It may sit behind a device OpenManage does not manage."
			out = append(out, link)
			continue
		}
		link.Port = l.ParentPort
		link.Medium = string(l.Medium)
		if h, ok := hopsBy[d.ID]; ok {
			hv := h
			link.Hops = &hv
		}
		switch l.Medium {
		case mediumWifiBackhaul, mediumWifi:
			link.Kind = "wifi"
			link.Note = "Wireless backhaul: tagged VLANs are not reliable over it."
			if r := wifiRates[d.ID]; r > 0 {
				rv := r
				link.SpeedMbps = &rv
			}
			if r := wifiRetries[d.ID]; r > 0 {
				rv := r
				link.RetriesPct = &rv
			}
		default:
			link.Kind = "wired"
			if sp := cableLinkSpeed(byID, d, l); sp > 0 {
				sv := sp
				link.SpeedMbps = &sv
			}
		}
		switch l.ParentKind {
		case linkDevice:
			if p, ok := byID[l.ParentID]; ok {
				link.BehindDeviceID, link.BehindDeviceName = p.ID, p.Name
			}
		case linkSwitch:
			if name := switchNames[l.ParentID]; name != "" {
				link.Note = "Set by you: plugged into " + name + " (a switch OpenManage does not manage)."
			}
		}
		if l.State == linkConflict {
			link.Note = "Two readings disagree about where this is plugged in. Check it on this page."
		}
		if l.State == linkUnknown {
			link.Kind = "unknown"
			link.Hops = nil
			link.SpeedMbps = nil
		}
		out = append(out, link)
	}
	return out
}

// cableLinkSpeed returns the stored negotiated port speed for a wired link, checking the parent's
// port first and falling back to the child's uplink local port. Returns 0 when unavailable.
func cableLinkSpeed(byID map[string]vlanDeviceInput, child vlanDeviceInput, l networkLink) int {
	if l.ParentKind == linkDevice && l.ParentPort != "" {
		if p, ok := byID[l.ParentID]; ok {
			if st, ok := p.Obs.Links[l.ParentPort]; ok && st.SpeedMbps > 0 {
				return st.SpeedMbps
			}
		}
	}
	if child.UplinkLocalPort != "" {
		if st, ok := child.Obs.Links[child.UplinkLocalPort]; ok && st.SpeedMbps > 0 {
			return st.SpeedMbps
		}
	}
	return 0
}

// loadWifiBackhaulRates reads the latest stored link_rate_mbps and retry percentage from
// wifi_signal_hourly for any device whose LAN MAC appears as a Wi-Fi station. Store-only: no
// new polls or SSH reads. The retry percentage is tx_retries over tx_packets for the latest
// hour; a row without counters yields no retry value.
func (a *app) loadWifiBackhaulRates(ctx context.Context, inputs []vlanDeviceInput) (map[string]int, map[string]int) {
	rates := map[string]int{}
	retries := map[string]int{}
	if len(inputs) == 0 {
		return rates, retries
	}
	key, err := encryptionKey()
	if err != nil {
		return rates, retries
	}
	byKey := map[string]string{}
	keys := make([][]byte, 0, len(inputs))
	for _, d := range inputs {
		if d.MAC == "" {
			continue
		}
		ck := clientKey(key, d.MAC)
		byKey[string(ck)] = d.ID
		keys = append(keys, ck)
	}
	if len(keys) == 0 {
		return rates, retries
	}
	rows, err := a.db.Query(ctx, `SELECT DISTINCT ON (client_key) client_key, link_rate_mbps, tx_retries, tx_packets
		FROM wifi_signal_hourly
		WHERE client_key = ANY($1::bytea[])
		ORDER BY client_key, hour DESC`, keys)
	if err != nil {
		return rates, retries
	}
	defer rows.Close()
	for rows.Next() {
		var ck []byte
		var rate, txRetries, txPackets *int64
		if rows.Scan(&ck, &rate, &txRetries, &txPackets) != nil {
			continue
		}
		devID, ok := byKey[string(ck)]
		if !ok {
			continue
		}
		if rate != nil && *rate > 0 {
			rates[devID] = int(*rate)
		}
		if txRetries != nil && txPackets != nil && *txPackets > 0 {
			retries[devID] = int(*txRetries * 100 / *txPackets)
		}
	}
	return rates, retries
}

// loadTopologyLinks reads the stored links, switch names and stored backhaul rates for
// topologyLinks. A failed read leaves the list empty (every device shows "not placed yet");
// it never fails the page.
func (a *app) loadTopologyLinks(ctx context.Context, inputs []vlanDeviceInput) []vlanTopologyLink {
	links, err := loadLinks(ctx, a.db)
	if err != nil {
		return topologyLinks(inputs, nil, nil)
	}
	names := map[string]string{}
	if rows, err := a.db.Query(ctx, `SELECT id::text, name FROM network_switches`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, name string
			if rows.Scan(&id, &name) == nil {
				names[id] = name
			}
		}
		if rows.Err() != nil {
			links = nil
		}
	}
	rates, retries := a.loadWifiBackhaulRates(ctx, inputs)
	return topologyLinksWithRates(inputs, links, names, rates, retries)
}
