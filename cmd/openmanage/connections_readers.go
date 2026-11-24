package main

import (
	"context"

	"github.com/NishantJh/OpenManage/cmd/openmanage/vlanplan"
)

// Readers for the connections store (C7, docs/connections.md section 5). Every feature asks
// this file instead of inferring an uplink from a forwarding table, so one answer is used
// everywhere: the port a device reaches the LAN through, the path to the router, and the
// medium (cable or Wi-Fi backhaul). The store is the only source; these helpers add no SSH
// read and never write.

// deviceLink returns the stored uplink row of one device, if it has one.
func deviceLink(links []networkLink, deviceID string) *networkLink {
	for i := range links {
		if links[i].ChildKind == linkDevice && links[i].ChildID == deviceID {
			return &links[i]
		}
	}
	return nil
}

// deviceLinkPort is the port a device reaches the LAN through. An AP uses it to tell its
// own clients from the whole LAN seen on its uplink port.
func deviceLinkPort(links []networkLink, deviceID string) string {
	if l := deviceLink(links, deviceID); l != nil {
		return l.ChildPort
	}
	return ""
}

// networkPath walks the stored links upward from one device to the router and returns the
// hops from the router down. A switch row is a child too, so a path through a switch is
// included. ok is false when the walk does not reach the router (a missing or looping hop).
func networkPath(links []networkLink, routerID, deviceID string, names map[string]string) ([]vlanplan.PathLink, bool) {
	byChild := map[string]networkLink{}
	for _, l := range links {
		byChild[l.ChildKind+"\x00"+l.ChildID] = l
	}
	kind, id := linkDevice, deviceID
	var rev []vlanplan.PathLink
	seen := map[string]bool{}
	reached := false
	for i := 0; i < 64; i++ {
		k := kind + "\x00" + id
		if seen[k] {
			return nil, false
		}
		seen[k] = true
		l, ok := byChild[k]
		if !ok {
			return nil, false
		}
		rev = append(rev, vlanplan.PathLink{
			ParentKind: l.ParentKind, ParentID: l.ParentID,
			ParentName: names[l.ParentKind+"\x00"+l.ParentID], ParentPort: l.ParentPort,
			ChildKind: l.ChildKind, ChildID: l.ChildID,
			ChildName: names[l.ChildKind+"\x00"+l.ChildID], ChildPort: l.ChildPort,
			Medium: l.Medium, State: l.State,
		})
		if l.ParentKind == linkDevice && l.ParentID == routerID {
			reached = true
			break
		}
		if l.ParentKind == linkInternet {
			return nil, false
		}
		kind, id = l.ParentKind, l.ParentID
	}
	if !reached {
		return nil, false
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev, true
}

// attachVLANPaths gives each device the stored path from the router. A device without a
// complete path keeps an empty one, and the plan blocks instead of guessing a port.
func (a *app) attachVLANPaths(ctx context.Context, devices []vlanPlanInput) []vlanPlanInput {
	links, err := loadLinks(ctx, a.db)
	if err != nil {
		return devices
	}
	names := map[string]string{}
	routerID := ""
	for _, d := range devices {
		names[linkDevice+"\x00"+d.ID] = d.Name
		if routerID == "" && d.Role == "router" {
			routerID = d.ID
		}
	}
	if rows, err := a.db.Query(ctx, `SELECT id::text,name FROM network_switches`); err == nil {
		for rows.Next() {
			var id, name string
			if rows.Scan(&id, &name) == nil {
				names[linkSwitch+"\x00"+id] = name
			}
		}
		rows.Close()
	}
	if routerID == "" {
		return devices
	}
	for i := range devices {
		if devices[i].ID == routerID {
			continue
		}
		if path, ok := networkPath(links, routerID, devices[i].ID, names); ok {
			devices[i].Path = path
		}
	}
	return devices
}

// deviceLinkMediums maps each device to the medium of its stored uplink. Used by the mesh
// check and the roaming check, which only need to know cable or Wi-Fi backhaul.
func deviceLinkMediums(links []networkLink) map[string]string {
	out := map[string]string{}
	for _, l := range links {
		if l.ChildKind == linkDevice {
			out[l.ChildID] = l.Medium
		}
	}
	return out
}

// deviceMediums maps each device to its stored uplink medium, best effort.
func (a *app) deviceMediums(ctx context.Context) map[string]string {
	links, err := loadLinks(ctx, a.db)
	if err != nil {
		return nil
	}
	return deviceLinkMediums(links)
}

// pathHasWifiBackhaul reports whether any hop of a stored path is wireless.
func pathHasWifiBackhaul(path []vlanplan.PathLink) bool {
	for _, h := range path {
		if h.Medium == mediumWifiBackhaul {
			return true
		}
	}
	return false
}

// pathPortsFromRouter returns the router's port and the device's own port for a stored path,
// or ok false when the path is incomplete. Main-package callers use this; the planner has
// its own copy so the pure package stays independent.
func pathPortsFromRouter(path []vlanplan.PathLink, routerID string) (routerPort, uplink string, ok bool) {
	if len(path) == 0 {
		return "", "", false
	}
	for _, h := range path {
		if (h.State != linkConfirmed && h.State != linkInferred) || h.Medium == mediumWifiBackhaul {
			return "", "", false
		}
		if h.ParentKind == linkDevice && h.ParentID == routerID && h.ParentPort != "" {
			routerPort = h.ParentPort
		}
	}
	uplink = path[len(path)-1].ChildPort
	return routerPort, uplink, routerPort != "" && uplink != ""
}
