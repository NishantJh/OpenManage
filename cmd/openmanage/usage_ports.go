package main

import (
	"context"
	"encoding/hex"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
)

// Usage page helpers: hide DSA conduit ports and show which devices sit behind each wired port.
//
// On a DSA switch (e.g. Archer AX23) eth0 is the CPU port: it carries every user port's traffic
// (lan1..lan4), so listing it next to them counts each byte twice. The device operation prints
// "conduit NAME" for such interfaces (sysfs dsa/tagging) and they are dropped here, except the
// Internet port itself (main router: WAN read from the physical port).
//
// "Who is on this port" comes from each bridge's forwarding table (sysfs brforward, MACs the
// bridge learned per port). Kept in memory only, like leases: no MAC addresses are stored, and
// the table is empty after a restart until the next read.

// portClientsScript prints "brport BRIDGE PORT NUMBER" per bridge port and "fdb BRIDGE MAC LO HI"
// per learned (non-local) MAC; LO/HI are the hex bytes of the port number. Read-only, capped.
const portClientsScript = `for b in /sys/class/net/br-*; do [ -d "$b/brif" ] || continue; bn=${b##*/}; ` +
	`for p in $b/brif/*; do [ -e "$p/port_no" ] && echo "brport $bn ${p##*/} $(($(cat $p/port_no)))"; done; ` +
	`hexdump -v -e '16/1 "%02x " "\n"' $b/brforward 2>/dev/null | head -n 256 | ` +
	`awk -v b="$bn" '$8=="00" {printf "fdb %s %s:%s:%s:%s:%s:%s %s %s\n", b,$1,$2,$3,$4,$5,$6,$7,$13}'; done; `

const (
	portClientsMaxPerPort = 64
	portClientsMaxTotal   = 512
)

// portMACs maps a port interface name to the MACs learned behind it.
type portMACs map[string][]string

var fdbBridgeName = regexp.MustCompile(`^br-[A-Za-z0-9_.-]{1,28}$`)

// parseConduits returns the interfaces the device marked as DSA conduits.
func parseConduits(output string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "conduit" && usageIfaceName.MatchString(f[1]) {
			out[f[1]] = true
		}
	}
	return out
}

// dropConduits removes conduit interfaces from the counters, keeping the Internet port.
func dropConduits(counters []ifaceCounter, conduits map[string]bool, wan string) []ifaceCounter {
	out := counters[:0:0]
	for _, c := range counters {
		if conduits[c.Name] && c.Name != wan {
			continue
		}
		out = append(out, c)
	}
	return out
}

// parsePortClients maps each bridge's learned MACs to the port they were learned on. Multicast
// and malformed entries are skipped.
func parsePortClients(output string) portMACs {
	portName := map[string]map[int]string{} // bridge -> port number -> interface
	type entry struct {
		br, mac string
		port    int
	}
	var fdb []entry
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 4 && f[0] == "brport" && fdbBridgeName.MatchString(f[1]) && usageIfaceName.MatchString(f[2]):
			if n, err := strconv.Atoi(f[3]); err == nil && n >= 0 {
				if portName[f[1]] == nil {
					portName[f[1]] = map[int]string{}
				}
				portName[f[1]][n] = f[2]
			}
		case len(f) == 5 && f[0] == "fdb" && fdbBridgeName.MatchString(f[1]):
			lo, e1 := strconv.ParseUint(f[3], 16, 8)
			hi, e2 := strconv.ParseUint(f[4], 16, 8)
			mac, ok := normalizeMAC(f[2])
			if e1 != nil || e2 != nil || !ok {
				continue
			}
			if hw, _ := net.ParseMAC(mac); hw[0]&1 == 1 {
				continue
			}
			fdb = append(fdb, entry{f[1], mac, int(hi)<<8 | int(lo)})
		}
	}
	out := portMACs{}
	seen := map[string]bool{}
	total := 0
	for _, e := range fdb {
		name := portName[e.br][e.port]
		if name == "" || seen[name+" "+e.mac] || len(out[name]) >= portClientsMaxPerPort || total >= portClientsMaxTotal {
			continue
		}
		seen[name+" "+e.mac] = true
		out[name] = append(out[name], e.mac)
		total++
	}
	return out
}

// portClientCache holds each device's latest per-port MACs.
type portClientCache struct {
	mu   sync.Mutex
	data map[string]portMACs
}

func (c *portClientCache) set(deviceID string, m portMACs) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data == nil {
		c.data = map[string]portMACs{}
	}
	if len(m) == 0 {
		delete(c.data, deviceID)
		return
	}
	c.data[deviceID] = m
}

func (c *portClientCache) get(deviceID, port string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.data[deviceID][port]...)
}

// snapshot returns the current per-device, per-port address lists for cross-device ownership.
func (c *portClientCache) snapshot() map[string]portMACs {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]portMACs, len(c.data))
	for device, ports := range c.data {
		out[device] = ports
	}
	return out
}

type portClientView struct {
	// ID is the same keyed client hash the map and Usage links use; empty when no
	// encryption key is configured. It lets a wired device open on the floor plan.
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	MACHint string `json:"mac_hint"`
	MAC     string `json:"mac,omitempty"` // administrators only; filled per request
	IP      string `json:"ip,omitempty"`
	// rawMAC is the wired client's full address, kept in memory only (never serialised) so
	// withUsageMACs can show it to administrators when no stored client row exists.
	rawMAC string
}

// deleteUsageIface forgets an interface that is now known to be a conduit, so old rows from
// before this check disappear from the page.
func deleteUsageIface(ctx context.Context, tx pgx.Tx, deviceID, iface string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM usage_hourly WHERE device_id=$1 AND iface=$2`, deviceID, iface); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM usage_counters WHERE device_id=$1 AND iface=$2`, deviceID, iface)
	return err
}

// portClientsAreLocal reports whether the bridge FDB entries on one port belong to devices
// plugged into that port. An access point's uplink port carries the whole LAN behind the router,
// so its FDB entries are the router's clients, not clients of the AP. Without a wired uplink port
// on record there is no safe way to tell the two apart, so an AP reports no port clients at all.
func portClientsAreLocal(role, port, uplinkPort string) bool {
	if role != "access_point" {
		return true
	}
	return uplinkPort != "" && port != uplinkPort
}

// fillPortClients adds the devices behind each wired port, named from the user's label, the Wi-Fi
// client table or a DHCP lease; unnamed ones show the masked MAC. Hidden devices are left out.
func (a *app) fillPortClients(ctx context.Context, list []usageInterface) {
	type ref struct {
		i   int
		mac string
	}
	roles := map[string]string{}
	uplinkPorts := map[string]string{}
	if rows, err := a.db.Query(ctx, `SELECT d.id::text, d.role, COALESCE(ul.local_port, '')
		FROM devices d LEFT JOIN device_uplinks ul ON ul.device_id=d.id`); err == nil {
		for rows.Next() {
			var id, role, uplink string
			if rows.Scan(&id, &role, &uplink) == nil {
				roles[id], uplinkPorts[id] = role, uplink
			}
		}
		rows.Close()
	}
	// A MAC seen on a local port of another enrolled device is behind that device, not plugged
	// into this port. An AP's local port wins over a router's uplink port so a wired device
	// attached to an AP is not also reported on the router. Connected Wi-Fi clients are never
	// wired clients, even though a router learns them on the port that faces their AP.
	owners := map[string]string{}
	for device, ports := range a.portClients.snapshot() {
		for port, macs := range ports {
			if !portClientsAreLocal(roles[device], port, uplinkPorts[device]) {
				continue
			}
			for _, mac := range macs {
				if owners[mac] == "" || roles[device] == "access_point" {
					owners[mac] = device
				}
			}
		}
	}
	key, keyErr := encryptionKey()
	wireless := map[string]bool{}
	if keyErr == nil {
		if rows, err := a.db.Query(ctx, `SELECT client_key FROM wifi_client_state WHERE connected`); err == nil {
			for rows.Next() {
				var k []byte
				if rows.Scan(&k) == nil {
					wireless[string(k)] = true
				}
			}
			rows.Close()
		}
	}
	var refs []ref
	keyOf := map[string]string{}
	for i := range list {
		if list[i].Kind != "port" {
			continue
		}
		if !portClientsAreLocal(roles[list[i].DeviceID], list[i].Name, uplinkPorts[list[i].DeviceID]) {
			continue
		}
		for _, m := range a.portClients.get(list[i].DeviceID, list[i].Name) {
			if owners[m] != "" && owners[m] != list[i].DeviceID {
				continue
			}
			if keyErr == nil {
				k := clientKey(key, m)
				if wireless[string(k)] {
					continue
				}
				keyOf[m] = string(k)
			}
			refs = append(refs, ref{i, m})
		}
	}
	if len(refs) == 0 {
		return
	}
	type known struct {
		name   string
		hidden bool
	}
	byKey := map[string]known{}
	if keyErr == nil {
		var keys [][]byte
		for _, r := range refs {
			keys = append(keys, []byte(keyOf[r.mac]))
		}
		if rows, err := a.db.Query(ctx, `SELECT client_key, COALESCE(NULLIF(label,''), dhcp_name, ''), hidden FROM wifi_clients WHERE client_key = ANY($1::bytea[])`, keys); err == nil {
			for rows.Next() {
				var k []byte
				var kn known
				if rows.Scan(&k, &kn.name, &kn.hidden) == nil {
					byKey[string(k)] = kn
				}
			}
			rows.Close()
		}
	}
	ips := a.clientIPs.all()
	for _, r := range refs {
		kn := byKey[keyOf[r.mac]]
		if kn.hidden {
			continue
		}
		name := kn.name
		if name == "" {
			name = a.leaseNames.lookup(r.mac)
		}
		view := portClientView{Name: name, MACHint: maskMAC(r.mac), IP: ips[r.mac], rawMAC: r.mac}
		if k := keyOf[r.mac]; k != "" {
			view.ID = hex.EncodeToString([]byte(k))
		}
		list[r.i].Clients = append(list[r.i].Clients, view)
	}
	for i := range list {
		c := list[i].Clients
		sort.SliceStable(c, func(x, y int) bool { return (c[x].Name == "") != (c[y].Name == "") && c[x].Name != "" })
	}
}

// wifiUsageClient is one connected client from the canonical wifi_client_state/wifi_clients
// tables, reduced to what a radio tile shows.
type wifiUsageClient struct {
	ID, Name, MACHint   string
	DeviceID, Interface string
	Hidden              bool
}

// attachWifiClients adds the connected Wi-Fi clients to the radio rows of list. It matches on
// the netdev interface and falls back to the friendly "SSID · band" label when the interface
// names differ, so the tiles use the same client store as the Map and the device page.
func attachWifiClients(list []usageInterface, clients []wifiUsageClient, labelOf func(deviceID, iface string) string) {
	byIface := map[string][]int{}
	byLabel := map[string][]int{}
	for i := range list {
		if list[i].Kind != "wifi" {
			continue
		}
		byIface[list[i].DeviceID+"|"+list[i].Name] = append(byIface[list[i].DeviceID+"|"+list[i].Name], i)
		if list[i].Label != "" {
			byLabel[list[i].DeviceID+"|"+list[i].Label] = append(byLabel[list[i].DeviceID+"|"+list[i].Label], i)
		}
	}
	if len(byIface) == 0 {
		return
	}
	for _, c := range clients {
		if c.Hidden {
			continue
		}
		target := byIface[c.DeviceID+"|"+c.Interface]
		if len(target) == 0 {
			if lbl := labelOf(c.DeviceID, c.Interface); lbl != "" {
				target = byLabel[c.DeviceID+"|"+lbl]
			}
		}
		for _, i := range target {
			list[i].Clients = append(list[i].Clients, portClientView{ID: c.ID, Name: c.Name, MACHint: c.MACHint})
		}
	}
	for i := range list {
		c := list[i].Clients
		sort.SliceStable(c, func(x, y int) bool { return (c[x].Name == "") != (c[y].Name == "") && c[x].Name != "" })
	}
}

// fillWifiClients reads the same canonical client store the Map and device page use, so a radio
// tile shows the clients actually connected to it instead of always 0.
func (a *app) fillWifiClients(ctx context.Context, list []usageInterface) {
	rows, err := a.db.Query(ctx, `SELECT encode(c.client_key,'hex'), COALESCE(NULLIF(c.label,''), c.dhcp_name, ''), c.mac_hint, c.hidden, s.device_id::text, s.interface
		FROM wifi_client_state s JOIN wifi_clients c ON c.client_key=s.client_key
		CROSS JOIN monitoring_settings m
		WHERE s.connected AND s.last_seen > NOW() - (2 * m.client_poll_interval_seconds * INTERVAL '1 second')`)
	if err != nil {
		return
	}
	defer rows.Close()
	var clients []wifiUsageClient
	for rows.Next() {
		var c wifiUsageClient
		if rows.Scan(&c.ID, &c.Name, &c.MACHint, &c.Hidden, &c.DeviceID, &c.Interface) == nil {
			clients = append(clients, c)
		}
	}
	attachWifiClients(list, clients, a.wifiLabels.get)
}

// forget drops a deleted device's port observations.
func (c *portClientCache) forget(deviceID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.data, deviceID)
}
