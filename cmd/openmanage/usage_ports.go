package main

import (
	"context"
	"encoding/hex"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"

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
// bridge learned per port). The poll stores each client's place in network_links (C8,
// connections_wired.go), so the page keeps it after a restart and Map, IPAM and Usage all read
// the same row. The client key is a keyed hash: no MAC address is stored.

// portClientsScript prints "brport BRIDGE PORT NUMBER" per bridge port and "fdb BRIDGE MAC LO HI"
// per learned (non-local) MAC; LO/HI are the hex bytes of the port number. Read-only, capped
// after filtering out local entries so a busy bridge does not drop learned MACs.
const portClientsScript = `for b in /sys/class/net/br-*; do [ -d "$b/brif" ] || continue; bn=${b##*/}; ` +
	`for p in $b/brif/*; do [ -e "$p/port_no" ] && echo "brport $bn ${p##*/} $(($(cat $p/port_no)))"; done; ` +
	`hexdump -v -e '16/1 "%02x " "\n"' $b/brforward 2>/dev/null | ` +
	`awk -v b="$bn" '$8=="00" {printf "fdb %s %s:%s:%s:%s:%s:%s %s %s\n", b,$1,$2,$3,$4,$5,$6,$7,$13}' | ` +
	`head -n 512; done; `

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

// portClientView is one client the store says sits on a wired port (C8). Attachment is the
// plain-words place, shared with IPAM: "Plugged into <device>, port <p>" or "Behind <switch>,
// port unknown". It is empty for a Wi-Fi client.
type portClientView struct {
	// ID is the same keyed client hash the map and Usage links use; empty when no
	// encryption key is configured. It lets a wired device open on the floor plan.
	ID         string `json:"id,omitempty"`
	Name       string `json:"name"`
	MACHint    string `json:"mac_hint"`
	Vendor     string `json:"vendor,omitempty"`
	MAC        string `json:"mac,omitempty"` // administrators only; filled per request
	IP         string `json:"ip,omitempty"`
	Attachment string `json:"attachment,omitempty"`
	// rawMAC is the wired client's full address, kept in memory only (never serialised).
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

// fillPortClients adds the clients the store places behind each wired port (C8). The usage poll
// that last read the forwarding table wrote those rows; nothing is derived from in-memory state,
// so the page is the same after a restart. A wired-only client has no wifi_clients row, so its
// name comes from the latest stored lease and its masked MAC from the stored address rows.
func (a *app) fillPortClients(ctx context.Context, list []usageInterface) {
	atts, err := a.loadClientAttachments(ctx)
	if err != nil || len(atts) == 0 {
		return
	}
	byPort := map[string][]clientAttachment{}
	var ids []string
	for _, at := range atts {
		if at.DeviceID == "" {
			continue
		}
		byPort[at.DeviceID+"|"+at.Port] = append(byPort[at.DeviceID+"|"+at.Port], at)
		ids = append(ids, at.ClientID)
	}
	if len(byPort) == 0 {
		return
	}
	type known struct {
		name, hint string
		hidden     bool
		ciphertext []byte
	}
	key, keyErr := encryptionKey()
	byKey := map[string]known{}
	if rows, err := a.db.Query(ctx, `SELECT encode(client_key,'hex'), COALESCE(NULLIF(label,''), dhcp_name, ''), mac_hint, hidden, mac_ciphertext
		FROM wifi_clients WHERE encode(client_key,'hex') = ANY($1::text[])`, ids); err == nil {
		for rows.Next() {
			var id string
			var kn known
			if rows.Scan(&id, &kn.name, &kn.hint, &kn.hidden, &kn.ciphertext) == nil {
				byKey[id] = kn
			}
		}
		if rows.Err() != nil {
			clear(byKey)
		}
		rows.Close()
	}
	ips := map[string]string{}
	if keyErr == nil {
		for mac, ip := range a.clientIPs.all() {
			ips[hex.EncodeToString(clientKey(key, mac))] = ip
		}
	}
	// A wired-only client is not in wifi_clients. Its masked MAC and lease name come from the
	// stored address rows, which survive a restart, so Usage and the Map still name it.
	stored := map[string]known{}
	needFallback := false
	if keyErr == nil {
		for _, id := range ids {
			if kn := byKey[id]; kn.name == "" || kn.hint == "" {
				needFallback = true
				break
			}
		}
	}
	if needFallback {
		if rows, err := a.db.Query(ctx, `SELECT entity, key, COALESCE(fields->>'hostname','')
			FROM device_records WHERE category='addresses' AND entity IN ('lease','neighbour')
			ORDER BY read_at DESC LIMIT 4096`); err == nil {
			for rows.Next() {
				var entity, mac, name string
				if rows.Scan(&entity, &mac, &name) != nil {
					continue
				}
				id := hex.EncodeToString(clientKey(key, mac))
				kn := stored[id]
				if kn.hint == "" {
					kn.hint = maskMAC(mac)
				}
				if kn.name == "" && entity == "lease" {
					kn.name = name
				}
				stored[id] = kn
			}
			if rows.Err() != nil {
				clear(stored)
			}
			rows.Close()
		}
	}
	for i := range list {
		if list[i].Kind != "port" {
			continue
		}
		for _, at := range byPort[list[i].DeviceID+"|"+list[i].Name] {
			kn := byKey[at.ClientID]
			if kn.hidden {
				continue
			}
			if fb, ok := stored[at.ClientID]; ok {
				if kn.name == "" {
					kn.name = fb.name
				}
				if kn.hint == "" {
					kn.hint = fb.hint
				}
			}
			list[i].Clients = append(list[i].Clients, portClientView{
				ID: at.ClientID, Name: kn.name, MACHint: kn.hint, Vendor: vendorForClientRow(key, at.ClientID, kn.name, kn.hint, kn.ciphertext), IP: ips[at.ClientID], Attachment: at.Text,
			})
		}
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
	Ciphertext          []byte
	Vendor              string
	Freq                int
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
			if _, ch := wifiBandChannel(c.Freq); ch > 0 {
				list[i].Channel = ch
			}
			vendor := c.Vendor
			if vendor == "" {
				vendor = vendorForClient(c.Name, c.MACHint)
			}
			list[i].Clients = append(list[i].Clients, portClientView{ID: c.ID, Name: c.Name, MACHint: c.MACHint, Vendor: vendor})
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
	rows, err := a.db.Query(ctx, `SELECT encode(c.client_key,'hex'), COALESCE(NULLIF(c.label,''), c.dhcp_name, ''), c.mac_hint, c.hidden, s.device_id::text, s.interface, c.mac_ciphertext, COALESCE(s.freq_mhz,0)
		FROM wifi_client_state s JOIN wifi_clients c ON c.client_key=s.client_key
		CROSS JOIN monitoring_settings m
		WHERE s.connected AND s.last_seen > NOW() - (2 * m.client_poll_interval_seconds * INTERVAL '1 second')`)
	if err != nil {
		return
	}
	defer rows.Close()
	key, _ := encryptionKey()
	var clients []wifiUsageClient
	for rows.Next() {
		var c wifiUsageClient
		if rows.Scan(&c.ID, &c.Name, &c.MACHint, &c.Hidden, &c.DeviceID, &c.Interface, &c.Ciphertext, &c.Freq) == nil {
			c.Vendor = vendorForClientRow(key, c.ID, c.Name, c.MACHint, c.Ciphertext)
			clients = append(clients, c)
		}
	}
	if rows.Err() != nil {
		return
	}
	attachWifiClients(list, clients, a.wifiLabels.get)
}
