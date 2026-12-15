package main

import (
	"context"
	"net"
	"sort"
	"strings"
)

// Router LAN move vs devices with a fixed upstream (settings-write audit W8). An access point
// set up with a static address, gateway and DNS keeps pointing at the old router address, so
// after the router moves it never reconnects and OpenManage loses it. A senior admin moves
// those devices first (or sets them to DHCP) and only then the router.

// staticUpstreamDevices names the devices whose stored config would be stranded by a move of
// the router from oldAddr (in oldNet) to a new subnet newNet (nil when unknown or unchanged).
// cfgs is keyed by device id; names by the same id.
func staticUpstreamDevices(cfgs map[string]uciConfig, names map[string]string, oldAddr string, oldNet, newNet *net.IPNet) []string {
	var out []string
	for id, cfg := range cfgs {
		if staticStranded(cfg, oldAddr, oldNet, newNet) {
			n := names[id]
			if n == "" {
				n = id
			}
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func staticStranded(cfg uciConfig, oldAddr string, oldNet, newNet *net.IPNet) bool {
	for key, val := range cfg {
		if !strings.HasPrefix(key, "network.") {
			continue
		}
		parts := strings.Split(key, ".")
		if len(parts) != 3 || cfg["network."+parts[1]+".proto"] != "static" {
			continue
		}
		switch parts[2] {
		case "gateway", "dns":
			for _, f := range strings.Fields(val) {
				if f == oldAddr {
					return true
				}
			}
		case "ipaddr":
			if oldNet == nil || newNet == nil {
				continue
			}
			for _, line := range strings.Split(val, "\n") {
				host := strings.TrimSpace(line)
				if i := strings.IndexByte(host, '/'); i >= 0 {
					host = host[:i]
				}
				if ip := net.ParseIP(host); ip != nil && oldNet.Contains(ip) && !newNet.Contains(ip) {
					return true
				}
			}
		}
	}
	return false
}

// routerMoveSubnets returns the subnet of the old and new management address. A nil result
// means the prefix is unknown, so the subnet rule is skipped and only gateway/DNS count.
func routerMoveSubnets(oldValue, oldMask, newValue, newMask string) (oldNet, newNet *net.IPNet) {
	parse := func(addr, mask string) *net.IPNet {
		addr = firstAddressValue(addr)
		if _, n, err := net.ParseCIDR(addr); err == nil {
			return n
		}
		ip := net.ParseIP(addr).To4()
		m := net.ParseIP(firstAddressValue(mask)).To4()
		if ip == nil || m == nil {
			return nil
		}
		return &net.IPNet{IP: ip.Mask(net.IPMask(m)), Mask: net.IPMask(m)}
	}
	return parse(oldValue, oldMask), parse(newValue, newMask)
}

// strandedByRouterMove reads the other devices' stored configs and lists the ones a router
// move would strand. Errors read as "none": the move itself is still guarded by its own checks.
func (a *app) strandedByRouterMove(ctx context.Context, selfID, oldAddr string, oldNet, newNet *net.IPNet) []string {
	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices WHERE id<>$1`, selfID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	names := map[string]string{}
	var ids []string
	for rows.Next() {
		var id, name string
		if rows.Scan(&id, &name) == nil {
			names[id] = name
			ids = append(ids, id)
		}
	}
	cfgs, err := a.stateConfigs(ctx, ids)
	if err != nil {
		return nil
	}
	plain := map[string]uciConfig{}
	for id, sc := range cfgs {
		if sc.Err == nil {
			plain[id] = sc.Cfg
		}
	}
	return staticUpstreamDevices(plain, names, oldAddr, oldNet, newNet)
}
