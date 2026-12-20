package main

import (
	"context"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AO3 "Find everything on my network" sweep (docs/ap-only-mode.md). One click, read-only:
// one access point pings its own LAN subnet, a short pause after every 20 pings (BusyBox sleep takes whole seconds), then reads the
// neighbour table. It never writes a setting, never installs a package and never leaves
// the AP's own subnet. The schedule is a later UI step; this is the click path.

const (
	ipamSweepTimeout = 30 * time.Second
	ipamSweepOutput  = 64 << 10
	ipamSweepMax     = 254
)

var ipamSweepOperation = withSweepOutput(withTimeout(ipamSweepTimeout, readOperation("subnet_sweep", "Find devices on the network",
	`b=192.168.1; i=1; while [ $i -le 254 ]; do ping -c 1 -W 1 $b.$i >/dev/null 2>&1 & i=$((i+1)); if [ $((i % 20)) -eq 0 ]; then sleep 1; fi; done; wait; `+
		`awk 'NR>1 && $4 ~ /:/ && $4 != "00:00:00:00:00:00" {print "neigh", $1, $4}' /proc/net/arp 2>/dev/null; true`)))

func withSweepOutput(op operation) operation {
	op.OutputLimit = ipamSweepOutput
	return op
}

// sweepSubnetBase returns the first three octets of a private /24, or "" when the subnet
// is not a private /24. Only a /24 is swept, so the work is bounded to 254 addresses.
func sweepSubnetBase(raw string) string {
	ip, n, err := net.ParseCIDR(strings.TrimSpace(raw))
	if err != nil || ip.To4() == nil || n.IP.To4() == nil || !ip.IsPrivate() {
		return ""
	}
	ones, bits := n.Mask.Size()
	if bits != 32 || ones != 24 {
		return ""
	}
	v := ip.To4()
	return strconv.Itoa(int(v[0])) + "." + strconv.Itoa(int(v[1])) + "." + strconv.Itoa(int(v[2]))
}

// sweepCommand builds the fixed command for one /24. The base is validated by
// sweepSubnetBase, so no browser text reaches the shell.
func sweepCommand(base string) string {
	return strings.Replace(ipamSweepOperation.command, "b=192.168.1", "b="+base, 1)
}

type ipamSweepAddress struct {
	IP      string `json:"ip"`
	MACHint string `json:"mac_hint"`
	// MAC is the full address. The sweep is admin only, so the admin sees what LuCI shows.
	MAC string `json:"mac"`
	// Vendor is the maker from the address prefix, or a hint from the known name when the
	// prefix is private or unknown.
	Vendor  string `json:"vendor,omitempty"`
	Private bool   `json:"private,omitempty"`
	// Name is what OpenManage already knows for this address (reservation, lease, device).
	Name string `json:"name,omitempty"`
}

type ipamSweepResult struct {
	Subnet    string             `json:"subnet"`
	DeviceID  string             `json:"device_id"`
	Addresses []ipamSweepAddress `json:"addresses"`
}

// filterSweepNeighbours keeps only addresses inside the swept /24. /proc/net/arp covers
// every interface on the device, so the answer must not leak another subnet.
func filterSweepNeighbours(neigh map[string]string, subnet string, names map[string]string) []ipamSweepAddress {
	_, n, err := net.ParseCIDR(subnet)
	if err != nil {
		return nil
	}
	out := []ipamSweepAddress{}
	for ip, mac := range neigh {
		parsed := net.ParseIP(ip)
		if parsed == nil || !n.Contains(parsed) {
			continue
		}
		nm, ok := normalizeMAC(mac)
		if !ok {
			continue
		}
		row := ipamSweepAddress{IP: ip, MACHint: maskMAC(nm), MAC: nm, Private: isPrivateMAC(nm), Name: names[ip]}
		row.Vendor = vendorForClient(row.Name, nm)
		out = append(out, row)
		if len(out) >= ipamSweepMax {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return ipSortKey(out[i].IP) < ipSortKey(out[j].IP) })
	return out
}

// runIPAMSweep serves POST /api/ipam/sweep. Admin only, click only, private /24 only,
// and only the access point's own LAN subnet.
func (a *app) runIPAMSweep(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_ipam_sweep") {
		return
	}
	var in struct {
		DeviceID string `json:"device_id"`
		Subnet   string `json:"subnet"`
	}
	if err := decodeJSONBody(w, r, 2048, &in); err != nil || !validUUID(in.DeviceID) {
		writeError(w, http.StatusBadRequest, "device_id and subnet are required")
		return
	}
	base := sweepSubnetBase(in.Subnet)
	if base == "" {
		writeError(w, http.StatusBadRequest, "the sweep needs a private /24 subnet, for example 192.168.1.0/24")
		return
	}
	var name string
	if err := a.db.QueryRow(r.Context(), `SELECT name FROM devices WHERE id=$1`, in.DeviceID).Scan(&name); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	cfg, _, found, err := a.latestSnapshotConfig(r.Context(), in.DeviceID)
	if err != nil || !found {
		writeError(w, http.StatusConflict, "this device has no stored configuration yet; read it first")
		return
	}
	apSubnet, ok := apLANSubnet(cfg, in.DeviceID, name)
	if !ok {
		// An AP that gets its address by DHCP has no static LAN address in its config: use the
		// address OpenManage already manages it at, which is on its own LAN.
		var address string
		_ = a.db.QueryRow(r.Context(), `SELECT address FROM devices WHERE id=$1`, in.DeviceID).Scan(&address)
		if s := apDHCPSubnet(cfg, address); s != "" {
			apSubnet, ok = ipamSubnet{CIDR: s}, true
		}
	}
	if !ok || apSubnet.CIDR != in.Subnet {
		writeError(w, http.StatusBadRequest, "the sweep may only scan this device's own LAN subnet")
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), in.DeviceID)
	if err != nil {
		writeError(w, http.StatusConflict, "could not load the device credential")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ipamSweepTimeout+5*time.Second)
	defer cancel()
	session, err := openPooledDeviceSession(ctx, target, ipamSweepTimeout)
	if err != nil {
		writeError(w, http.StatusConflict, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	op := ipamSweepOperation
	op.command = sweepCommand(base)
	res := session.run(op)
	if res.Status != "ok" {
		writeError(w, http.StatusConflict, "the device did not finish the sweep")
		return
	}
	obs := parseVLANObservation(res.Output)
	out := ipamSweepResult{Subnet: in.Subnet, DeviceID: in.DeviceID, Addresses: filterSweepNeighbours(obs.Neighbours, in.Subnet, a.sweepKnownNames(r.Context()))}
	// Imported lease names (AO7) are a name source only; fill any address still unnamed.
	if len(out.Addresses) > 0 {
		ips := make([]string, 0, len(out.Addresses))
		for _, addr := range out.Addresses {
			if addr.Name == "" {
				ips = append(ips, addr.IP)
			}
		}
		if len(ips) > 0 {
			names := map[string]string{}
			if rows, err := a.db.Query(r.Context(), `SELECT ip, hostname FROM imported_leases WHERE hostname <> '' AND ip = ANY($1::text[])`, ips); err == nil {
				for rows.Next() {
					var ip, name string
					if rows.Scan(&ip, &name) == nil {
						names[ip] = name
					}
				}
				if rows.Err() != nil {
					clear(names)
				}
				rows.Close()
			}
			for i := range out.Addresses {
				if out.Addresses[i].Name == "" {
					out.Addresses[i].Name = names[out.Addresses[i].IP]
				}
			}
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err == nil {
		defer tx.Rollback(r.Context())
		err = insertAuditEvent(r.Context(), tx, user.ID, "ipam.sweep", "device", in.DeviceID,
			map[string]any{"subnet": in.Subnet, "found": len(out.Addresses)})
		if err == nil {
			err = tx.Commit(r.Context())
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the sweep finished but could not be recorded")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// apDHCPSubnet returns the private /24 of an AP whose LAN is a DHCP client, taken from the
// address the AP is managed at. It returns "" for a static LAN (apLANSubnet handles that),
// for a non-private or non-IPv4 address, or when the address is not a plain host address.
func apDHCPSubnet(cfg uciConfig, address string) string {
	if cfg["network.lan.proto"] != "dhcp" {
		return ""
	}
	ip := net.ParseIP(strings.TrimSpace(address))
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return ""
	}
	return ip.To4().Mask(net.CIDRMask(24, 32)).String() + "/24"
}

// sweepKnownNames maps an address to the name OpenManage already has for it. Best effort:
// without a name the table still shows the address, MAC and maker.
func (a *app) sweepKnownNames(ctx context.Context) map[string]string {
	out := map[string]string{}
	in, status, _ := a.loadIPAMInputs(ctx)
	if status != 0 {
		return out
	}
	for _, row := range buildIPAMView(in).Addresses {
		name := row.Hostname
		if name == "" {
			name = row.Label
		}
		if name != "" {
			out[row.IP] = name
		}
	}
	return out
}
