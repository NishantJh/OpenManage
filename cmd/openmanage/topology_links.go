package main

import (
	"context"
	"sort"
)

// topologyLinks turns the stored network_links rows into the topology page's link list, so the
// page, /api/network/links, network state, Map, Usage and IPAM all show the same parent and
// port. Pure: tests call it with fixed rows. The router has no uplink, so it gets no row; a
// device with no stored link gets an "unknown" row with a plain note. switchNames maps a stored
// switch id to its name (an unmanaged switch has no device row).
func topologyLinks(inputs []vlanDeviceInput, links []networkLink, switchNames map[string]string) []vlanTopologyLink {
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
		switch l.Medium {
		case mediumWifiBackhaul, mediumWifi:
			link.Kind = "wifi"
			link.Note = "Wireless backhaul: tagged VLANs are not reliable over it."
		default:
			link.Kind = "wired"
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
		}
		out = append(out, link)
	}
	return out
}

// loadTopologyLinks reads the stored links and switch names for topologyLinks. A failed read
// leaves the list empty (every device shows "not placed yet"); it never fails the page.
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
	return topologyLinks(inputs, links, names)
}
