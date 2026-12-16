package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// First contact (OB0b, docs/one-button-setup.md 6.1 path A): a brand-new OpenWrt device sits at
// 192.168.1.1 with its own DHCP server. Before it joins the live network it needs its own
// address. OpenManage cannot reach it yet, so the person runs one line (or pastes lines in the
// device web page) that we generate here. The server only builds text and probes one TCP port;
// it never logs in to or writes to any device. Every value placed in a command is parsed as an
// IPv4 address first, so nothing typed by a person can reach a shell.

const freshDeviceAddress = "192.168.1.1"

// firstContactVersions is the support list for the device web page click path. A test fails when
// a version here has no entry in luciClickPaths; adding a version means checking the path on a
// real device of that version.
var firstContactVersions = []string{"23.05", "24.10", "25.12"}

type luciPath struct {
	Version  string   `json:"version"`
	Steps    []string `json:"steps"`
	Verified bool     `json:"verified"` // checked on a real device of this version (lab)
}

func luciSteps(menu string) []string {
	return []string{
		"On the PC cabled to the new device, open http://" + freshDeviceAddress + " in a browser. If it asks you to log in, use the name root and leave the password empty.",
		"Click " + menu + ".",
		"Paste the lines you copied into the big box, above the line that says exit 0.",
		"Click Submit (or Save).",
		"Click System, then Reboot, then Perform reboot. Wait about two minutes.",
	}
}

var luciClickPaths = []luciPath{
	{Version: "23.05", Steps: luciSteps("System, then Startup, then the Local Startup tab"), Verified: false},
	{Version: "24.10", Steps: luciSteps("System, then Startup, then the Local Startup tab"), Verified: false},
	{Version: "25.12", Steps: luciSteps("System, then Startup, then the Local Startup tab"), Verified: false},
}

type firstContactRequest struct {
	Role    string `json:"role"`    // "ap" or "router"
	Subnet  string `json:"subnet"`  // CIDR of a stored router subnet; empty = first one
	Address string `json:"address"` // wanted address; empty = first free one from the address plan
	Gateway string `json:"gateway"` // only with no stored subnet
	Prefix  int    `json:"prefix"`  // only with no stored subnet; default 24
	// AE1: "follow" (default when apOnlyUnlocked) leaves the AP a DHCP client; "static" keeps
	// today's planned address. Ignored while the gate is off.
	AddressMode string `json:"address_mode,omitempty"`
}

type firstContactPlan struct {
	Role         string     `json:"role"`
	Address      string     `json:"address"`
	Netmask      string     `json:"netmask"`
	Gateway      string     `json:"gateway,omitempty"`
	Subnet       string     `json:"subnet"`
	Subnets      []string   `json:"subnets"` // choices, so the form can offer them
	NeedsCommand bool       `json:"needs_command"`
	SSHCommand   string     `json:"ssh_command,omitempty"`
	Block        string     `json:"block,omitempty"` // the lines for the device web page
	UndoCommand  string     `json:"undo_command"`
	LuciPaths    []luciPath `json:"luci_paths"`
	PCWarning    bool       `json:"pc_warning"` // home network overlaps the fresh device's range
	Notes        []string   `json:"notes"`
	// AE1 follow mode. All are omitted while the gate is off, so the locked response is
	// byte-identical to today.
	AddressMode       string `json:"address_mode,omitempty"`
	SetupRunID        string `json:"setup_run_id,omitempty"`
	ExpiresAt         string `json:"expires_at,omitempty"`
	PCNeedsDisconnect string `json:"pc_needs_disconnect,omitempty"` // "yes", "no" or "unknown"
}

func prefixNetmask(bits int) string {
	return net.IP(net.CIDRMask(bits, 32)).String()
}

// firstContactLines returns the uci lines that give a fresh device its address. Order keeps the
// device reachable on the PC cable to the end: DHCP server first, address last.
// firstContactGuardLine passes only when lan still has the default address. OpenWrt 25.12 stores
// it as 192.168.1.1/24, older releases as 192.168.1.1 plus a netmask, so both are accepted.
var firstContactGuardLine = "case $(uci -q get network.lan.ipaddr) in " + freshDeviceAddress + "|" + freshDeviceAddress +
	"/*) ;; *) echo not-a-fresh-device-nothing-changed; exit 1;; esac"

func firstContactLines(role, address string, bits int, gateway string) []string {
	// Only a factory-fresh device still answers on the default address. A configured device
	// would lose its settings, so stop before changing anything (audit n8). No quotes: the
	// line is wrapped in single quotes for ssh.
	l := []string{firstContactGuardLine}
	if role == setupRoleAP {
		l = append(l,
			"uci set dhcp.lan.ignore='1'",
			"uci set dhcp.lan.dhcpv6='disabled'",
			"uci set dhcp.lan.ra='disabled'",
			"uci set network.lan.gateway='"+gateway+"'",
			"uci set network.lan.dns='"+gateway+"'",
		)
	}
	l = append(l,
		"uci set network.lan.netmask='"+prefixNetmask(bits)+"'",
		"uci set network.lan.ipaddr='"+address+"'",
		"uci commit dhcp",
		"uci commit network",
		"(sleep 2; /etc/init.d/odhcpd restart; /etc/init.d/network restart) >/dev/null 2>&1 &",
	)
	return l
}

func firstContactUndoLines() []string {
	return []string{
		"uci -q delete dhcp.lan.ignore",
		"uci -q delete dhcp.lan.dhcpv6",
		"uci -q delete dhcp.lan.ra",
		"uci -q delete network.lan.gateway",
		"uci -q delete network.lan.dns",
		"uci set network.lan.netmask='255.255.255.0'",
		"uci set network.lan.ipaddr='" + freshDeviceAddress + "'",
		"uci commit dhcp",
		"uci commit network",
		"(sleep 2; /etc/init.d/odhcpd restart; /etc/init.d/network restart) >/dev/null 2>&1 &",
	}
}

func sshWrap(host string, lines []string) string {
	return "ssh -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile=/dev/null root@" + host + " '" + strings.Join(lines, "; ") + "'"
}

func v4(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || !a.Is4() {
		return netip.Addr{}, false
	}
	return a, true
}

// buildFirstContactPlan is pure: it turns checked inputs into the two ways of running the lines.
func buildFirstContactPlan(role string, address, gateway netip.Addr, bits int, subnet string) firstContactPlan {
	p := firstContactPlan{
		Role: role, Address: address.String(), Netmask: prefixNetmask(bits), Subnet: subnet,
		Subnets: []string{}, LuciPaths: luciClickPaths, Notes: []string{},
	}
	if role == setupRoleAP {
		p.Gateway = gateway.String()
	}
	if address.String() == freshDeviceAddress && role == setupRoleRouter {
		p.Notes = append(p.Notes, "This device can stay at "+freshDeviceAddress+". No command is needed; add it as it is.")
	} else {
		lines := firstContactLines(role, p.Address, bits, p.Gateway)
		p.NeedsCommand = true
		p.SSHCommand = sshWrap(freshDeviceAddress, lines)
		p.Block = strings.Join(lines, "\n")
	}
	p.UndoCommand = sshWrap(freshDeviceAddress, firstContactUndoLines())
	// The fresh device answers at 192.168.1.1, so a PC still on a 192.168.1.x home network must
	// leave it while cabled to the device (one address, two networks).
	if pfx, err := netip.ParsePrefix(subnet); err == nil && pfx.Contains(netip.MustParseAddr(freshDeviceAddress)) {
		p.PCWarning = true
	}
	return p
}

var freshDevicePrefix = netip.MustParsePrefix("192.168.1.0/24")

func subnetOverlapsFreshDevice(cidr string) bool {
	p, err := netip.ParsePrefix(cidr)
	return err == nil && p.Overlaps(freshDevicePrefix)
}

func subnetsOverlapFreshDevice(subnets []string) string {
	for _, s := range subnets {
		if subnetOverlapsFreshDevice(s) {
			return "yes"
		}
	}
	return "no"
}

// pcNeedsDisconnectHint says "yes" when a stored AP subnet or a managed device address sits in
// the fresh device's 192.168.1.x range, and "unknown" otherwise. It never says "no": the
// server cannot see which networks the PC is on (Wi-Fi, a second cable, a VPN), and the
// OpenManage host may be on another network than the PC. The UI turns "unknown" into one
// question about the PC. It never inspects r.RemoteAddr (proxy/Docker addresses are untrusted).
func pcNeedsDisconnectHint(apSubnets, deviceAddresses []string) string {
	if subnetsOverlapFreshDevice(apSubnets) == "yes" {
		return "yes"
	}
	for _, addr := range deviceAddresses {
		if sub := firstContactSubnetOf(addr); sub != "" && subnetOverlapsFreshDevice(sub) {
			return "yes"
		}
	}
	return "unknown"
}

// buildFirstContactFollowPlan is the AE1 follow mode: no address, gateway or subnet, so it
// works with zero managed devices. The run's public key is the only credential in the text.
func buildFirstContactFollowPlan(run firstContactRun, pcNeedsDisconnect string) firstContactPlan {
	hostname := firstContactRunHostname(run.ID)
	lines := firstContactFollowLines(run.PublicKey, hostname)
	return firstContactPlan{
		Role: "ap", AddressMode: "follow", SetupRunID: run.ID,
		ExpiresAt:         run.ExpiresAt.UTC().Format(time.RFC3339),
		PCNeedsDisconnect: pcNeedsDisconnect,
		NeedsCommand:      true,
		SSHCommand:        sshWrap(freshDeviceAddress, lines),
		Block:             strings.Join(lines, "\n"),
		UndoCommand:       sshWrap(freshDeviceAddress, firstContactFollowUndoLines(run.PublicKey)),
		LuciPaths:         luciClickPaths,
		Subnets:           []string{},
		Notes: []string{
			"The new device will get its address from your router. No reservation is needed.",
			"Plug it into a LAN port, not the Internet (WAN) port.",
		},
	}
}

// POST /api/first-contact/plan (admin): reads the address plan, writes nothing.
func (a *app) firstContactPlanHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "first_contact_plan") {
		return
	}
	var in firstContactRequest
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if in.Role != setupRoleAP && in.Role != setupRoleRouter {
		writeError(w, http.StatusBadRequest, "role must be ap or router")
		return
	}
	// AE1: while the gate is off this block is skipped and the response is exactly today's.
	if apOnlyUnlocked && in.Role == setupRoleAP {
		mode := in.AddressMode
		if mode == "" {
			mode = "follow"
		}
		if mode != "follow" && mode != "static" {
			writeError(w, http.StatusBadRequest, "address_mode must be follow or static")
			return
		}
		if mode == "follow" {
			user, _ := r.Context().Value(userContextKey).(authUser)
			apSubnets, deviceAddrs := a.fcNetworkHints(r.Context())
			run, err := a.fcGetOrCreateRun(r.Context(), user.ID, in.Role, "follow")
			if err != nil {
				writeError(w, http.StatusInternalServerError, "could not prepare the setup key")
				return
			}
			writeJSON(w, http.StatusOK, buildFirstContactFollowPlan(run, pcNeedsDisconnectHint(apSubnets, deviceAddrs)))
			return
		}
		in.AddressMode = "static"
	}
	var v ipamView
	if in.Role == setupRoleAP || in.Subnet != "" {
		in2, status, msg := a.loadIPAMInputs(r.Context())
		if status == 0 {
			v = buildIPAMView(in2)
		} else if in.Gateway == "" {
			writeError(w, status, msg)
			return
		}
	}
	plan, status, msg := firstContactFromView(v, in)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	if apOnlyUnlocked && in.Role == setupRoleAP {
		plan.AddressMode = "static"
	}
	writeJSON(w, http.StatusOK, plan)
}

// firstContactFromView picks subnet, gateway and address. An access point's address comes from
// the address plan (first free address outside the DHCP pool); a router keeps 192.168.1.1
// unless told otherwise. Returns a non-zero status with a message that is safe to show.
func firstContactFromView(v ipamView, in firstContactRequest) (firstContactPlan, int, string) {
	var choices []string
	var chosen *ipamSubnet
	for i := range v.Subnets {
		s := &v.Subnets[i]
		choices = append(choices, s.CIDR)
		if (in.Subnet == "" && chosen == nil) || s.CIDR == in.Subnet {
			if chosen == nil {
				chosen = s
			}
		}
	}
	var gateway, address netip.Addr
	bits := in.Prefix
	subnet := ""
	switch {
	case chosen != nil && in.Role == setupRoleAP:
		subnet = chosen.CIDR
		pfx, err := netip.ParsePrefix(subnet)
		if err != nil {
			return firstContactPlan{}, http.StatusInternalServerError, "stored subnet is not valid"
		}
		bits = pfx.Bits()
		gw, ok := v4(chosen.Router)
		if !ok {
			return firstContactPlan{}, http.StatusConflict, "the router's address is not known yet; type the gateway"
		}
		gateway = gw
		if in.Address != "" {
			ad, ok := v4(in.Address)
			if !ok || !pfx.Contains(ad) || ad == gw {
				return firstContactPlan{}, http.StatusBadRequest, "the address must be a free address inside " + subnet
			}
			for _, row := range v.Addresses {
				if row.IP == ad.String() && !noteOnly(row.Sources) {
					return firstContactPlan{}, http.StatusBadRequest, ad.String() + " is already used on your network"
				}
			}
			address = ad
		} else {
			ip, reason, errMsg := ipamFreeAddress(v, subnet, "", "")
			if errMsg != "" {
				return firstContactPlan{}, http.StatusBadRequest, errMsg
			}
			if ip == "" {
				return firstContactPlan{}, http.StatusConflict, "no free address is left in " + subnet + " (" + reason + ")"
			}
			address, _ = v4(ip)
		}
	case in.Role == setupRoleAP:
		gw, okG := v4(in.Gateway)
		ad, okA := v4(in.Address)
		if !okG || !okA {
			return firstContactPlan{}, http.StatusConflict, "OpenManage does not know your network yet: type the address for the new device and the address of your router"
		}
		if bits == 0 {
			bits = 24
		}
		pfx, err := ad.Prefix(bits)
		if err != nil || bits < 8 || bits > 30 || !pfx.Contains(gw) || ad == gw {
			return firstContactPlan{}, http.StatusBadRequest, "the new device and the router must be in the same network"
		}
		address, gateway, subnet = ad, gw, pfx.String()
	default: // router
		address = netip.MustParseAddr(freshDeviceAddress)
		if in.Address != "" {
			ad, ok := v4(in.Address)
			if !ok {
				return firstContactPlan{}, http.StatusBadRequest, "the address is not valid"
			}
			address = ad
		}
		if bits == 0 {
			bits = 24
		}
		if bits < 8 || bits > 30 {
			return firstContactPlan{}, http.StatusBadRequest, "the network size is not valid"
		}
		pfx, _ := address.Prefix(bits)
		subnet = pfx.String()
	}
	plan := buildFirstContactPlan(in.Role, address, gateway, bits, subnet)
	if choices == nil {
		choices = []string{}
	}
	plan.Subnets = choices
	return plan, 0, ""
}

// firstContactPort is the port the result check asks. A var so a test can aim at a local socket.
var firstContactPort = "22"

type firstContactStep struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

// firstContactTarget accepts only a private IPv4 address, so the check cannot be pointed at the
// internet or at the server itself.
func firstContactTarget(s string) (netip.Addr, error) {
	a, ok := v4(s)
	if !ok {
		return netip.Addr{}, fmt.Errorf("type an IPv4 address like 192.168.1.20")
	}
	if !a.IsPrivate() {
		return netip.Addr{}, fmt.Errorf("only addresses on your own network (192.168.x.x, 10.x.x.x, 172.16-31.x.x) can be checked")
	}
	return a, nil
}

func probeTCP(ctx context.Context, addr, port string, timeout time.Duration) error {
	return probeTCPAddr(ctx, net.JoinHostPort(addr, port), timeout)
}

func probeTCPAddr(ctx context.Context, hostPort string, timeout time.Duration) error {
	d := net.Dialer{Timeout: timeout}
	c, err := d.DialContext(ctx, "tcp", hostPort)
	if err != nil {
		return err
	}
	return c.Close()
}

func firstContactCheck(ctx context.Context, addr netip.Addr) []firstContactStep {
	steps := []firstContactStep{{Key: "ssh", Label: "The device answers at " + addr.String() + " (SSH)"}}
	if err := probeTCP(ctx, addr.String(), firstContactPort, 4*time.Second); err != nil {
		steps[0].Reason = "Nothing answered. Check that the device is plugged into your network, has had two minutes to restart, and that you ran the command or saved the lines."
	} else {
		steps[0].OK = true
	}
	return steps
}

// POST /api/first-contact/check (admin): one read-only TCP connect, no login.
func (a *app) firstContactCheckHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "first_contact_check") {
		return
	}
	var in struct {
		Address string `json:"address"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	addr, err := firstContactTarget(in.Address)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	steps := firstContactCheck(r.Context(), addr)
	all := true
	for _, s := range steps {
		all = all && s.OK
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": all, "steps": steps})
}
