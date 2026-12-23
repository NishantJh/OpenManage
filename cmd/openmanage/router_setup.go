package main

import (
	"context"
	"crypto/rand"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// OB3 "Set up this router" (docs/one-button-setup.md section 6), dark behind
// routerSetupUnlocked. The probe is read-only: it reads the stored configuration and makes
// one bounded TCP connect to the device's SSH port, never a login. The apply reuses the
// access-point setup engine (setup_apply.go) with the router plan, the sealed PPPoE login
// and a generated device password that is shown once and never stored.

type routerSetupProbe struct {
	Role               string   `json:"role"`
	Mode               string   `json:"mode"` // fresh or adopt
	WANType            string   `json:"wan_type"`
	WANUsername        string   `json:"wan_username,omitempty"`
	LANAddress         string   `json:"lan_address"`
	LANNetmask         string   `json:"lan_netmask"`
	DHCPStart          string   `json:"dhcp_start,omitempty"`
	DHCPLimit          string   `json:"dhcp_limit,omitempty"`
	SuggestedAddress   string   `json:"suggested_address,omitempty"`
	SuggestedNetmask   string   `json:"suggested_netmask,omitempty"`
	SuggestedDHCPStart string   `json:"suggested_dhcp_start,omitempty"`
	SuggestedDHCPLimit string   `json:"suggested_dhcp_limit,omitempty"`
	BackupVerified     bool     `json:"backup_verified"`
	FirstContact       bool     `json:"first_contact"`
	FirstContactDetail string   `json:"first_contact_detail,omitempty"`
	Blocked            []string `json:"blocked"`
	Notes              []string `json:"notes"`
}

// detectWANType reads the WAN protocol from a stored configuration. A missing WAN section
// is not guessed: it returns "" so the caller can say the device has no WAN interface.
func detectWANType(cfg uciConfig) string {
	if _, ok := cfg["network.wan"]; !ok {
		return ""
	}
	switch cfg["network.wan.proto"] {
	case "pppoe":
		return "pppoe"
	case "static":
		return "static"
	case "dhcp", "":
		return "dhcp"
	}
	return ""
}

// routerSetupBlockers lists the reasons a router apply must not start. Replacing a router
// that is already in use is never automatic: it needs a typed device name and a verified
// backup. A fresh router needs the typed name too, so a mis-click cannot write a device.
func routerSetupBlockers(role string, fresh, backupVerified bool, confirmName, deviceName string) []string {
	var out []string
	if role != setupRoleRouter {
		out = append(out, "This device is not a router.")
		return out
	}
	if !fresh && !backupVerified {
		out = append(out, "Replacing a router that is already in use needs a verified backup first. Take a backup, then try again.")
	}
	if confirmName != deviceName {
		out = append(out, "Type the device name exactly to confirm setting up this router.")
	}
	return out
}

// routerSetupIPAMSuggestion turns the first stored router subnet into the LAN and DHCP
// values the plan offers. It never invents a subnet: no stored subnet means no suggestion.
func routerSetupIPAMSuggestion(v ipamView) (address, netmask, dhcpStart, dhcpLimit string) {
	for _, s := range v.Subnets {
		if s.Router == "" || s.CIDR == "" {
			continue
		}
		// Only the home network (the router's lan interface). A WAN or other interface
		// address must never become the LAN suggestion.
		if s.Interface != "" && s.Interface != "lan" {
			continue
		}
		address = s.Router
		if _, pfx, err := net.ParseCIDR(s.CIDR); err == nil {
			ones, _ := pfx.Mask.Size()
			netmask = prefixNetmask(ones)
			if s.PoolStart != "" && s.PoolEnd != "" {
				startIP, endIP := net.ParseIP(s.PoolStart), net.ParseIP(s.PoolEnd)
				start, ok1 := ip4Uint(startIP)
				end, ok2 := ip4Uint(endIP)
				network, ok3 := ip4Uint(pfx.IP)
				if ok1 && ok2 && ok3 && pfx.Contains(startIP) && pfx.Contains(endIP) && end >= start && start >= network {
					// OpenWrt's dhcp.lan.start is an offset from the subnet's network
					// address, not the final octet. This matters for pools in /23, /22,
					// and larger networks.
					dhcpStart = strconv.FormatUint(uint64(start-network), 10)
					dhcpLimit = strconv.FormatUint(uint64(end-start+1), 10)
				}
			}
		}
		return
	}
	return
}

// hasVerifiedBackup reports whether the device has a stored configuration backup. Every
// stored backup is verified when it is captured (last_verified_at is set), so the row is
// the proof the replace flow requires.
func (a *app) hasVerifiedBackup(ctx context.Context, deviceID string) bool {
	var exists bool
	err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM device_backups WHERE device_id=$1 AND last_verified_at IS NOT NULL)`, deviceID).Scan(&exists)
	return err == nil && exists
}

// POST /api/devices/{id}/router-setup-probe (admin, unlocked only): read-only.
func (a *app) routerSetupProbeHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "router_setup_probe") {
		return
	}
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var role, name, address string
	if err := a.db.QueryRow(r.Context(), `SELECT role,name,address FROM devices WHERE id=$1`, id).Scan(&role, &name, &address); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if setupRoleOf(role) != setupRoleRouter {
		writeError(w, http.StatusConflict, "this device is not a router")
		return
	}
	sc, found, err := a.stateConfigOf(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the stored configuration")
		return
	}
	if !found {
		writeError(w, http.StatusConflict, "read this device first: the router probe uses what OpenManage has stored")
		return
	}
	users, _, err := a.storedPackageFacts(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the stored packages")
		return
	}
	out := routerSetupProbe{
		Role: setupRoleRouter, Mode: setupAdopt,
		WANType: detectWANType(sc.Cfg), WANUsername: sc.Cfg["network.wan.username"],
		LANAddress: sc.Cfg["network.lan.ipaddr"], LANNetmask: sc.Cfg["network.lan.netmask"],
		DHCPStart: sc.Cfg["dhcp.lan.start"], DHCPLimit: sc.Cfg["dhcp.lan.limit"],
		Blocked: []string{}, Notes: []string{},
	}
	out.LANAddress, out.LANNetmask = lanAddress(sc.Cfg)
	if isFreshDevice(sc.Cfg, users) {
		out.Mode = setupFresh
	}
	out.BackupVerified = a.hasVerifiedBackup(r.Context(), id)
	if in, status, msg := a.loadIPAMInputs(r.Context()); status == 0 {
		out.SuggestedAddress, out.SuggestedNetmask, out.SuggestedDHCPStart, out.SuggestedDHCPLimit = routerSetupIPAMSuggestion(buildIPAMView(in))
	} else {
		out.Notes = append(out.Notes, msg)
	}
	if out.WANType == "" {
		out.Blocked = append(out.Blocked, "This device has no WAN interface, so it cannot be set up as a router.")
	}
	// First contact: one bounded TCP connect to the device's SSH port. No login, no write.
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	if err := probeTCP(ctx, address, firstContactPort, 4*time.Second); err != nil {
		out.FirstContactDetail = "The device did not answer at " + address + ". Check that it is plugged in and reachable."
	} else {
		out.FirstContact = true
	}
	if out.Mode == setupAdopt && !out.BackupVerified {
		out.Blocked = append(out.Blocked, "Take a verified backup before replacing a router that is already in use.")
	}
	writeJSON(w, http.StatusOK, out)
}

// setupRouterField is the one management-class field the guided router setup may write
// although the settings editor keeps it read-only: the WAN protocol. The address fields
// travel through the existing management-address path instead.
func setupRouterField(f settingField) bool {
	return f.Config == "network" && f.Section == "wan" && f.Option == "proto"
}

// devicePasswordAlphabet avoids characters that are hard to type on a phone keyboard.
const devicePasswordAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// generateDevicePassword makes a 20-character root password for a fresh router. It is
// returned once in the apply response and never written to a row, audit event or log.
func generateDevicePassword() (string, error) {
	out := make([]byte, 20)
	buf := make([]byte, len(out))
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i, b := range buf {
		out[i] = devicePasswordAlphabet[int(b)%len(devicePasswordAlphabet)]
	}
	return string(out), nil
}

// opSetRootPassword sets the root password from raw stdin. The value never travels in
// argv: the fixed command reads it from the SSH channel and pipes it to passwd twice.
// The password arrives without a newline, so read reports end of input: test the value,
// not the exit code. BusyBox passwd writes the hash to /etc/passwd when /etc/shadow has no root line, and the
// device web page (rpcd) then rejects it. So the line is added first, keeping any old hash
// so a failed passwd changes nothing for the user.
var opSetRootPassword = ubusWriteOperation("set_root_password", "Set device password",
	`IFS= read -r pw; [ -n "$pw" ] && { grep -q '^root:' /etc/shadow 2>/dev/null || { `+
		`h=$(awk -F: '$1=="root"{print $2}' /etc/passwd); case "$h" in ''|x) h='!';; esac; `+
		`[ ! -s /etc/shadow ] || [ -z "$(tail -c1 /etc/shadow)" ] || echo >>/etc/shadow; `+
		`(umask 077; printf 'root:%s:0:0:99999:7:::\n' "$h" >>/etc/shadow); }; } && `+
		`printf '%s\n%s\n' "$pw" "$pw" | passwd root`)

// opRootPasswordState reports whether root has a password, without printing the hash.
// root_password_file=damaged means the hash is in /etc/passwd and /etc/shadow has no root
// line: SSH may accept the password, the device web page does not.
var opRootPasswordState = readOperation("root_password_state", "Root password state",
	`s=$(grep '^root:' /etc/shadow 2>/dev/null | head -n1); if [ -n "$s" ]; then `+
		`case "$(printf '%s' "$s" | cut -d: -f2)" in ''|'!'|'*') echo root_password_set=no;; *) echo root_password_set=yes;; esac; `+
		`else echo root_password_set=no; `+
		`case "$(awk -F: '$1=="root"{print $2}' /etc/passwd 2>/dev/null)" in ''|x|'!'*|'*'*) ;; *) echo root_password_file=damaged;; esac; fi; true`)

// passwordFileDamaged reads the opRootPasswordState output.
func passwordFileDamaged(output string) bool {
	return strings.Contains(output, "root_password_file=damaged")
}

// setRouterDevicePassword writes the generated password and reads back that root now has
// one. The password stays in memory for this call only.
func (a *app) setRouterDevicePassword(ctx context.Context, deviceID, password string) (string, error) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return "", err
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return "", err
	}
	defer session.Close()
	if res := session.runWriteRaw(opSetRootPassword, []byte(password)); res.Status != "ok" {
		return "", errDevicePassword
	}
	res := session.run(opRootPasswordState)
	if res.Status != "ok" || !strings.Contains(res.Output, "root_password_set=yes") {
		return "", errDevicePassword
	}
	return "The device password is set. It is shown once and never stored.", nil
}

type devicePasswordError struct{}

func (devicePasswordError) Error() string { return "could not set the device password" }

var errDevicePassword = devicePasswordError{}
