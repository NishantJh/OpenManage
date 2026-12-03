package main

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/connections"
)

// Active port probe (C3p, docs/connections.md section 8). For each enrolled device A, A sends
// one unsolicited frame from its LAN bridge. Every other enrolled device's forwarding table is
// read for A's bridge MAC; the port that learned it is evidence that A is behind that port. The
// probe never changes a device configuration, never writes a confirmed link and never runs while
// another job holds a device. One audit line per run, at most once per five minutes.

const (
	portProbeRateWindow = 5 * time.Minute
	portProbeSettleWait = 2 * time.Second
	portProbeGap        = time.Second
	portProbeStepLimit  = 12 * time.Second
	portProbeOutputCap  = 64 << 10
)

var errPortProbeRead = errors.New("the forwarding table could not be read")

// portProbeSendOperation sends one frame from br-lan and prints its source MAC. It never
// changes configuration: arping is the first choice, a broadcast ping the fallback, and a
// device with neither is reported as "no sender". No package is installed.
//
// BusyBox ping sets SO_BROADCAST itself, so it sends a broadcast without -b; iputils ping
// needs -b. Stock OpenWrt 25.12 has no arping and a BusyBox ping that rejects -b, so the
// first ping attempt must not pass -b. A ping that sent the frame prints "packets
// transmitted" even when no host answers, which is why the output is checked instead of the
// exit status.
var portProbeSendOperation = operation{
	Name: "port_probe_send", Label: "Port probe", Class: operationRead, Roles: rolesOperate,
	Timeout: 10 * time.Second, OutputLimit: 1024, Audit: auditBestEffort,
	command: `b=br-lan; [ -d /sys/class/net/$b ] || { echo nobridge; exit 0; }; ` +
		`mac=$(cat /sys/class/net/$b/address 2>/dev/null); ` +
		`ip=$(ip -4 addr show $b 2>/dev/null | awk '/inet /{print $2; exit}' | cut -d/ -f1); ` +
		`[ -n "$ip" ] || { echo "noip $mac"; exit 0; }; ` +
		`if command -v arping >/dev/null 2>&1; then ` +
		`out=$(arping -U -c 1 -I $b "$ip" 2>&1); ` +
		`case "$out" in *Sent*|*sent*) echo "sent arping $mac"; exit 0;; esac; fi; ` +
		`if command -v ping >/dev/null 2>&1; then ` +
		`out=$(ping -c 1 -W 1 -I $b 255.255.255.255 2>&1); ` +
		`case "$out" in *transmitted*) echo "sent ping $mac"; exit 0;; esac; ` +
		`out=$(ping -c 1 -W 1 -b -I $b 255.255.255.255 2>&1); ` +
		`case "$out" in *transmitted*) echo "sent ping $mac"; exit 0;; esac; ` +
		`echo "sendfailed $mac"; exit 0; fi; ` +
		`echo "nosender $mac"`,
}

// portProbeFDBOperation reads the LAN bridge's forwarding table on an enrolled device. It
// prefers `bridge fdb`, falls back to `brctl showmacs`, and also reads a swconfig switch ARL
// table where the driver offers one (parser in swconfig_arl.go). The output is tagged per
// source so the Go side can parse all three shapes.
var portProbeFDBOperation = operation{
	Name: "port_probe_fdb", Label: "Forwarding table", Class: operationRead, Roles: rolesOperate,
	Timeout: 15 * time.Second, OutputLimit: portProbeOutputCap, Audit: auditBestEffort,
	command: `b=/sys/class/net/br-lan; [ -d "$b/brif" ] || exit 0; bn=br-lan; ` +
		`if command -v bridge >/dev/null 2>&1; then echo "@@bridge $bn"; bridge fdb show br "$bn" 2>/dev/null; ` +
		`elif command -v brctl >/dev/null 2>&1; then echo "@@brctl $bn"; brctl showmacs "$bn" 2>/dev/null; fi; ` +
		`if command -v swconfig >/dev/null 2>&1; then ` +
		`for s in $(swconfig list 2>/dev/null | sed -n 's/^\([^:]*\):.*/\1/p'); do ` +
		`if swconfig dev "$s" help 2>/dev/null | grep -q 'arl_table'; then echo "@@arl $s"; ` +
		`swconfig dev "$s" get arl_table 2>/dev/null; fi; done; fi; true`,
}

// portProbeDeps are the device-side actions, replaceable in tests.
type portProbeDeps struct {
	load func(ctx context.Context, id string) (deviceTarget, error)
	send func(ctx context.Context, target deviceTarget) (mac, method, reason string)
	fdb  func(ctx context.Context, target deviceTarget) (map[string]string, error)
	now  func() time.Time
	wait func(time.Duration)
}

func (a *app) portProbeDeps() portProbeDeps {
	if a.probeDeps != nil {
		return *a.probeDeps
	}
	return portProbeDeps{
		load: a.loadDeviceTarget,
		send: func(ctx context.Context, target deviceTarget) (string, string, string) {
			s, err := openDeviceSession(ctx, target, portProbeStepLimit)
			if err != nil {
				return "", "", "could not open a verified SSH session"
			}
			defer s.Close()
			res := s.run(portProbeSendOperation)
			if res.Status != "ok" {
				return "", "", "the device did not answer the probe"
			}
			p := parsePortProbeSend(res.Output)
			return p.mac, p.method, p.reason
		},
		fdb: func(ctx context.Context, target deviceTarget) (map[string]string, error) {
			s, err := openDeviceSession(ctx, target, portProbeStepLimit)
			if err != nil {
				return nil, err
			}
			defer s.Close()
			res := s.run(portProbeFDBOperation)
			if res.Status != "ok" {
				return nil, errPortProbeRead
			}
			return parsePortProbeFDB(res.Output), nil
		},
		now:  time.Now,
		wait: time.Sleep,
	}
}

// probeSend is the parsed result of one send operation.
type probeSend struct {
	mac, method, reason string
}

func parsePortProbeSend(out string) probeSend {
	f := strings.Fields(strings.TrimSpace(out))
	if len(f) == 1 && f[0] == "nobridge" {
		return probeSend{reason: "no LAN bridge"}
	}
	if len(f) < 2 {
		return probeSend{reason: "the device gave no answer"}
	}
	switch f[0] {
	case "sent":
		if len(f) < 3 || (f[1] != "arping" && f[1] != "ping") {
			return probeSend{reason: "the device reported a send it cannot name"}
		}
		mac, ok := normalizeMAC(f[2])
		if !ok {
			return probeSend{reason: "the device reported no usable bridge address"}
		}
		return probeSend{mac: mac, method: f[1]}
	case "nosender", "noip", "sendfailed":
		mac, ok := normalizeMAC(f[1])
		if !ok {
			return probeSend{reason: "the device reported no usable bridge address"}
		}
		switch f[0] {
		case "nosender":
			return probeSend{mac: mac, reason: "Install arping to use this check"}
		case "noip":
			return probeSend{mac: mac, reason: "the LAN bridge has no address"}
		default:
			return probeSend{mac: mac, reason: "the frame could not be sent"}
		}
	}
	return probeSend{reason: "the device gave no answer"}
}

// parsePortProbeFDB reads all three forwarding-table shapes. A named port from `bridge fdb`
// wins over a numeric brctl/swconfig port for the same MAC. Multicast, local and permanent
// entries are skipped: only a learned unicast row says a device is behind a port.
func parsePortProbeFDB(text string) map[string]string {
	out := map[string]string{}
	source := ""
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "@@") {
			f := strings.Fields(line)
			switch {
			case len(f) == 2 && (f[0] == "@@bridge" || f[0] == "@@brctl"):
				source = f[0]
			case len(f) == 2 && f[0] == "@@arl":
				source = f[0]
				j := i + 1
				var arl strings.Builder
				for ; j < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[j]), "@@"); j++ {
					arl.WriteString(lines[j])
					arl.WriteByte('\n')
				}
				for _, e := range parseSwconfigARL(arl.String()) {
					if _, seen := out[e.MAC]; !seen {
						out[e.MAC] = strconv.Itoa(e.Port)
					}
				}
				i = j - 1
			}
			continue
		}
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		switch source {
		case "@@bridge":
			if len(f) < 3 {
				continue
			}
			mac, ok := normalizeMAC(f[0])
			if !ok || isMulticastMAC(mac) {
				continue
			}
			port, skip := bridgeFDBPort(f)
			if skip || port == "" || port == "br-lan" {
				continue
			}
			out[mac] = port
		case "@@brctl":
			if len(f) < 3 || f[0] == "port" || f[2] == "yes" {
				continue
			}
			mac, ok := normalizeMAC(f[1])
			if !ok || isMulticastMAC(mac) {
				continue
			}
			if _, err := strconv.Atoi(f[0]); err != nil {
				continue
			}
			if _, seen := out[mac]; !seen {
				out[mac] = f[0]
			}
		}
	}
	return out
}

// bridgeFDBPort finds the "dev PORT" pair and skips rows that are not a learned unicast entry.
func bridgeFDBPort(f []string) (string, bool) {
	for _, word := range f[1:] {
		switch word {
		case "self", "permanent", "local", "static":
			return "", true
		}
	}
	for i := 1; i+1 < len(f); i++ {
		if f[i] == "dev" {
			return f[i+1], false
		}
	}
	return "", true
}

func isMulticastMAC(mac string) bool {
	hw, err := net.ParseMAC(mac)
	return err != nil || len(hw) == 0 || hw[0]&1 == 1
}

// portProbeDevice is one enrolled device with a credential that can be probed.
type portProbeDevice struct {
	ID, Name, Role string
}

// probeDevices lists devices with a stored SSH credential. A device without one has no way
// to send the frame or be read, so including it would only produce a false "not probed".
func (a *app) probeDevices(ctx context.Context) ([]portProbeDevice, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text,d.name,d.role FROM devices d
		JOIN device_credentials c ON c.device_id=d.id ORDER BY d.name,d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []portProbeDevice
	for rows.Next() {
		var d portProbeDevice
		if err := rows.Scan(&d.ID, &d.Name, &d.Role); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type portProbeDeviceResult struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Probed   bool   `json:"probed"`
	Reason   string `json:"reason,omitempty"`
	SeenOn   int    `json:"seen_on"`
}

type portProbeResponse struct {
	RanAt        time.Time                `json:"ran_at"`
	Probed       int                      `json:"probed"`
	NotProbed    int                      `json:"not_probed"`
	LinksUpdated int                      `json:"links_updated"`
	Devices      []*portProbeDeviceResult `json:"devices"`

	evidence []linkEvidence
	macByID  map[string]string
}

// runPortProbe is the handler. It refuses while a device is busy, rate limits to one run per
// five minutes, sends one frame per device and reads the other devices' forwarding tables.
func (a *app) runPortProbe(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_network_probe") {
		return
	}
	ctx := r.Context()
	user := ctx.Value(userContextKey).(authUser)
	devices, err := a.probeDevices(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the devices")
		return
	}
	if len(devices) < 2 {
		writeError(w, http.StatusConflict, "there is nothing to check yet. Add at least two devices with a verified SSH key, then try again.")
		return
	}
	if msg := a.probeBusy(ctx, devices); msg != "" {
		writeError(w, http.StatusConflict, "cannot check connections now: "+msg)
		return
	}
	deps := a.portProbeDeps()
	now := deps.now()
	a.probeMu.Lock()
	if !a.probeLast.IsZero() {
		if left := portProbeRateWindow - now.Sub(a.probeLast); left > 0 {
			a.probeMu.Unlock()
			seconds := int(math.Ceil(left.Seconds()))
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeError(w, http.StatusTooManyRequests, "a connection check ran in the last five minutes. Try again in "+strconv.Itoa(seconds)+" seconds.")
			return
		}
	}
	a.probeLast = now
	a.probeMu.Unlock()

	res := a.probeConnections(ctx, devices, deps, now)
	changed, err := a.recordPortProbe(ctx, user.ID, res, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the connection check finished but could not be recorded")
		return
	}
	res.LinksUpdated = changed
	writeJSON(w, http.StatusOK, res)
}

// probeBusy returns the first plain reason a selected device cannot take part, or "".
func (a *app) probeBusy(ctx context.Context, devices []portProbeDevice) string {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "OpenManage could not check the devices"
	}
	defer tx.Rollback(ctx)
	for _, d := range devices {
		msg, err := deviceBusy(ctx, tx, d.ID)
		if err != nil {
			return "OpenManage could not check the devices"
		}
		if msg != "" {
			return d.Name + " is busy: " + msg
		}
	}
	return ""
}

// probeConnections runs the send/read loop and returns the per-device result with the evidence
// rows the run saw. It never returns an error: a device that cannot take part is reported and
// the rest continue.
func (a *app) probeConnections(ctx context.Context, devices []portProbeDevice, deps portProbeDeps, now time.Time) portProbeResponse {
	res := portProbeResponse{RanAt: now, macByID: map[string]string{}}
	resultByID := map[string]*portProbeDeviceResult{}
	for _, d := range devices {
		r := &portProbeDeviceResult{DeviceID: d.ID, Name: d.Name}
		resultByID[d.ID] = r
		res.Devices = append(res.Devices, r)
	}
	readFDB := func(id string) (map[string]string, bool) {
		target, err := deps.load(ctx, id)
		if err != nil {
			return nil, false
		}
		fdb, err := deps.fdb(ctx, target)
		return fdb, err == nil
	}
	for i, sender := range devices {
		target, err := deps.load(ctx, sender.ID)
		if err != nil {
			resultByID[sender.ID].Reason = "this device could not be opened"
			continue
		}
		mac, method, reason := deps.send(ctx, target)
		if mac == "" || method == "" {
			resultByID[sender.ID].Reason = reason
			continue
		}
		resultByID[sender.ID].Probed = true
		res.macByID[sender.ID] = mac
		deps.wait(portProbeSettleWait)
		for _, receiver := range devices {
			if receiver.ID == sender.ID {
				continue
			}
			fdb, ok := readFDB(receiver.ID)
			if !ok {
				continue
			}
			port, seen := fdb[mac]
			if !seen {
				continue
			}
			res.evidence = append(res.evidence, linkEvidence{
				ChildKind: linkDevice, ChildID: sender.ID,
				ParentKind: linkDevice, ParentID: receiver.ID, ParentPort: port,
				Source: connections.SourceProbe, ObservedAt: now,
			})
			resultByID[sender.ID].SeenOn++
		}
		if i < len(devices)-1 {
			deps.wait(portProbeGap)
		}
	}
	for _, d := range devices {
		if resultByID[d.ID].Probed {
			res.Probed++
		} else {
			res.NotProbed++
			if resultByID[d.ID].Reason == "" {
				resultByID[d.ID].Reason = "the device could not send a probe"
			}
		}
	}
	return res
}

// recordPortProbe writes probe evidence, resolves links from the same probe tables and adds
// one audit line. It never writes a confirmed link and passes allowDelete=false, so a probe
// cannot remove a row it did not observe.
func (a *app) recordPortProbe(ctx context.Context, userID string, res portProbeResponse, now time.Time) (int, error) {
	in, _, err := a.linkNetworkInput(ctx)
	if err != nil {
		return 0, err
	}
	in.Now = now
	probeFDB := map[string]map[string]string{}
	for _, e := range res.evidence {
		if probeFDB[e.ParentID] == nil {
			probeFDB[e.ParentID] = map[string]string{}
		}
		probeFDB[e.ParentID][e.ChildID] = e.ParentPort
	}
	for i := range in.Devices {
		d := &in.Devices[i]
		entries := map[string]string{}
		if seen, ok := probeFDB[d.ID]; ok {
			for child, port := range seen {
				if mac := res.macByID[child]; mac != "" {
					entries[mac] = port
				}
			}
			d.FDB = entries
			d.ReadAt = now
			d.MAC = ownMAC(d.MAC, res.macByID[d.ID])
			d.Source = connections.SourceProbe
			continue
		}
		d.FDB = map[string]string{}
		d.ReadAt = time.Time{}
		d.Source = ""
		d.MAC = ownMAC(d.MAC, res.macByID[d.ID])
	}
	out := connections.Resolve(in)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	for _, e := range res.evidence {
		if err := addLinkEvidence(ctx, tx, e); err != nil {
			return 0, err
		}
	}
	changed, err := a.saveResolvedLinksTx(ctx, tx, out, false)
	if err != nil {
		return 0, err
	}
	if err := insertAuditEvent(ctx, tx, userID, "network.probe", "network", "probe", map[string]any{
		"devices": len(res.Devices), "probed": res.Probed, "not_probed": res.NotProbed, "paths": len(res.evidence),
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if changed > 0 {
		a.invalidateNetworkState()
	}
	return changed, nil
}

// ownMAC prefers the bridge MAC the probe itself saw the device send from. The stored device
// MAC comes from an ARP row for the address OpenManage uses: a device managed over its WAN
// address (a router) or one with several bridges gives a MAC that is not the br-lan MAC the
// forwarding tables list, so the resolver would never match the two and write no link.
func ownMAC(stored, probed string) string {
	if probed != "" {
		return probed
	}
	return stored
}
