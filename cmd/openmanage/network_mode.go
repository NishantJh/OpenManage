package main

import (
	"context"
	"net/http"
	"strings"
)

// AP-only mode, slices AO0 and AO2 (docs/ap-only-mode.md). The mode is derived from the
// stored device roles and is never stored: a managed device with role router means router
// mode; no such device means AP-only. Upgrade safety: a device that looks like a router
// (a WAN interface or a DHCP server on its LAN) but has no role keeps router mode until
// the role question is answered. While apOnlyUnlocked is false every install stays in
// router mode exactly as today.

type networkModeInfo struct {
	Mode       string `json:"network_mode"` // router, ap_only
	Reason     string `json:"reason,omitempty"`
	RouterKind string `json:"router_kind"` // openwrt, other, unknown
	RouterID   string `json:"router_id,omitempty"`
}

// routerKind reads the user's answer about the main router. A missing row is "unknown".
func (a *app) routerKind(ctx context.Context) string {
	var kind string
	if err := a.db.QueryRow(ctx, `SELECT router_kind FROM router_settings WHERE id=TRUE`).Scan(&kind); err != nil {
		return "unknown"
	}
	switch kind {
	case "openwrt", "other":
		return kind
	}
	return "unknown"
}

// routerFingerprintKind reads the last stored fingerprint verdict.
func (a *app) routerFingerprintKind(ctx context.Context) string {
	var kind string
	if err := a.db.QueryRow(ctx, `SELECT fingerprint_kind FROM router_settings WHERE id=TRUE`).Scan(&kind); err != nil {
		return ""
	}
	return kind
}

// cfgHasWAN reports a WAN interface in a stored network configuration.
func cfgHasWAN(cfg uciConfig) bool {
	for path, typ := range cfg {
		if typ != "interface" || !strings.HasPrefix(path, "network.") || strings.Count(path, ".") != 1 {
			continue
		}
		name := strings.TrimPrefix(path, "network.")
		if name == "wan" || name == "wan6" || strings.HasPrefix(name, "wan_") {
			return true
		}
	}
	return false
}

// cfgServesDHCP reports a DHCP server on the LAN in a stored network configuration.
func cfgServesDHCP(cfg uciConfig) bool {
	if cfg["dhcp.lan"] != "dhcp" {
		return false
	}
	return cfg["dhcp.lan.ignore"] != "1"
}

// networkModeDevice is the only input the derived mode needs from the store.
type networkModeDevice struct {
	ID   string
	Role string
}

// deriveNetworkMode is the pure mode rule. unlocked is the compile-time gate; tests call
// it with both values. A device that looks like a router but has no role keeps router
// mode (upgrade safety). An offline router keeps its role, so it is still router mode.
func deriveNetworkMode(devices []networkModeDevice, cfgs map[string]uciConfig, unlocked bool, routerKind string) networkModeInfo {
	info := networkModeInfo{Mode: "router", RouterKind: routerKind}
	if !unlocked {
		info.Reason = "AP-only mode is not enabled yet."
		return info
	}
	for _, d := range devices {
		if d.Role == "router" {
			info.RouterID = d.ID
			info.Reason = "A managed device has the router role."
			return info
		}
	}
	for _, d := range devices {
		cfg, ok := cfgs[d.ID]
		if !ok {
			info.RouterID = d.ID
			info.Reason = "A device has no stored configuration yet, so its role cannot be checked; router mode is kept until it is read."
			return info
		}
		// Stock OpenWrt keeps wan/wan6 sections even on a plain AP. A device whose own LAN is
		// a DHCP client gets its address from another device, so it cannot be the router.
		if cfg["network.lan.proto"] == "dhcp" {
			continue
		}
		if cfgHasWAN(cfg) || cfgServesDHCP(cfg) {
			info.RouterID = d.ID
			info.Reason = "A device looks like a router but has no role; answer the role question first."
			return info
		}
	}
	info.Mode = "ap_only"
	info.Reason = "No managed device has the router role."
	return info
}

// networkMode derives the mode from the store. It never contacts a device. While the
// gate is false it returns router mode without reading devices or snapshots, so a locked
// install does exactly the work it did before.
func (a *app) networkMode(ctx context.Context) (networkModeInfo, error) {
	if !apOnlyUnlocked {
		return networkModeInfo{Mode: "router", RouterKind: "unknown", Reason: "AP-only mode is not enabled yet."}, nil
	}
	kind := a.routerKind(ctx)
	rows, err := a.db.Query(ctx, `SELECT id::text, role FROM devices ORDER BY name, id`)
	if err != nil {
		return networkModeInfo{Mode: "router", RouterKind: kind}, err
	}
	var devices []networkModeDevice
	for rows.Next() {
		var d networkModeDevice
		if err := rows.Scan(&d.ID, &d.Role); err != nil {
			rows.Close()
			return networkModeInfo{Mode: "router", RouterKind: kind}, err
		}
		devices = append(devices, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return networkModeInfo{Mode: "router", RouterKind: kind}, err
	}
	cfgs := map[string]uciConfig{}
	for _, d := range devices {
		cfg, _, found, err := a.latestSnapshotConfig(ctx, d.ID)
		if err == nil && found {
			cfgs[d.ID] = cfg
		}
	}
	return deriveNetworkMode(devices, cfgs, apOnlyUnlocked, kind), nil
}

// dhcpCapable reports a managed device that runs the DHCP server.
func (a *app) dhcpCapable(ctx context.Context) bool {
	var ok bool
	err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE dhcp_host)`).Scan(&ok)
	return err == nil && ok
}

// routerCapability names what a router-only feature needs. "router" needs a managed
// OpenWrt router; "dhcp" additionally needs a managed DHCP server.
type routerCapability struct {
	Action   string
	Requires string
	Reason   string
}

// routerCapabilities is the one table the server guard and the UI read. Every action a
// handler passes to requireRouter must be here (guard test).
var routerCapabilities = []routerCapability{
	{"preview_vlan_apply", "router", "A VLAN needs your main router to run OpenWrt. Add an OpenWrt router to use it."},
	{"start_vlan_apply", "router", "A VLAN needs your main router to run OpenWrt. Add an OpenWrt router to use it."},
	{"preview_vlan_path_test", "router", "The tagged-path test needs your main router to run OpenWrt. Add an OpenWrt router to use it."},
	{"run_vlan_path_test", "router", "The tagged-path test needs your main router to run OpenWrt. Add an OpenWrt router to use it."},
	{"preview_guest_wizard", "router", "A separate guest network needs your main router to run OpenWrt. Use the shared guest network instead."},
	{"preview_dhcp_reservation", "dhcp", "Reservations need a managed DHCP server. Your router's DHCP is handled elsewhere."},
	{"apply_dhcp_reservation", "dhcp", "Reservations need a managed DHCP server. Your router's DHCP is handled elsewhere."},
	{"apply_device_offload", "router", "Faster routing needs your main router to run OpenWrt. Add an OpenWrt router to use it."},
}

func routerCapabilityFor(action string) (routerCapability, bool) {
	for _, c := range routerCapabilities {
		if c.Action == action {
			return c, true
		}
	}
	return routerCapability{}, false
}

// routerCapabilityAllowed is the pure decision behind requireRouter. Tests call it with
// both modes.
func routerCapabilityAllowed(cap routerCapability, mode string, dhcp bool) bool {
	if mode == "router" {
		return cap.Requires != "dhcp" || dhcp
	}
	return false
}

// requireRouter refuses a router-only write with 409 router_required when the install is
// in AP-only mode. It returns true when the handler may continue. A database error fails
// open, so a transient read never blocks a working router install.
func (a *app) requireRouter(w http.ResponseWriter, r *http.Request, action string) bool {
	if !apOnlyUnlocked {
		return true
	}
	cap, ok := routerCapabilityFor(action)
	if !ok {
		return true
	}
	mode, err := a.networkMode(r.Context())
	if err != nil {
		return true
	}
	if routerCapabilityAllowed(cap, mode.Mode, a.dhcpCapable(r.Context())) {
		return true
	}
	writeErrorCode(w, http.StatusConflict, "router_required", cap.Reason)
	return false
}

// routerKindClaim returns the one plain question when the user's answer and the
// fingerprint disagree, or "" when they agree or one is unknown. The user always wins;
// this only raises the question.
func routerKindClaim(userKind, seenKind string) string {
	if userKind == "openwrt" && seenKind == "other" {
		return "You said your main router runs OpenWrt, but it does not look like it. Which is right?"
	}
	if userKind == "other" && seenKind == "openwrt" {
		return "You said your main router is not OpenWrt, but it looks like it is. Which is right?"
	}
	return ""
}
