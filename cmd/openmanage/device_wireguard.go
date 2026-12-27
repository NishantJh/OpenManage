package main

// L21 WireGuard: a server-made key and a read-only tunnel and peer status.
//
// The key route makes an X25519 pair, seals the private half through the same preview as
// every other secret (secret_change.go) and returns only the public half. The status read
// runs a fixed command whose awk filter drops the private and preshared key columns on the
// device, so no key ever reaches this server through it.

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
)

const (
	entityWGTool       = "wireguard tool"
	entityWGTunnel     = "wireguard tunnel"
	entityWGPeerStatus = "wireguard peer status"
	maxWGTunnels       = 8
	maxWGPeerRows      = 64
)

// statusWireGuardOperation prints "NOWG" when the tools are missing, else one I line per
// tunnel (name, public key, port) and one P line per peer (tunnel, public key, endpoint,
// allowed addresses, handshake time, received, sent, keep-alive). `wg show dump` also holds
// each private and preshared key; the awk program does not print those fields.
var statusWireGuardOperation = operation{
	Name: "status_wireguard", Label: "Read WireGuard", Class: operationRead, Roles: rolesOperate,
	Timeout: statusReadTimeout, OutputLimit: 32 * 1024, Audit: auditBestEffort,
	command: `command -v wg >/dev/null 2>&1 || { echo NOWG; exit 0; }; ` +
		`wg show all dump 2>/dev/null | awk -F'\t' 'NF==5{print "I\t"$1"\t"$3"\t"$4; next} NF>=8{print "P\t"$1"\t"$2"\t"$4"\t"$5"\t"$6"\t"$7"\t"$8"\t"$9}'`,
}

type wgTunnelStatus struct {
	Name       string `json:"name"`
	PublicKey  string `json:"public_key"`
	ListenPort int    `json:"listen_port"`
}

type wgPeerStatus struct {
	Tunnel     string `json:"tunnel"`
	PublicKey  string `json:"public_key"`
	Endpoint   string `json:"endpoint"`
	AllowedIPs string `json:"allowed_ips"`
	Handshake  int64  `json:"last_handshake"` // Unix seconds, 0 = never
	Received   int64  `json:"received"`
	Sent       int64  `json:"sent"`
	Keepalive  int    `json:"keepalive"`
}

type statusWireGuard struct {
	Checked   bool             `json:"checked"`
	Installed bool             `json:"installed"`
	Tunnels   []wgTunnelStatus `json:"tunnels"`
	Peers     []wgPeerStatus   `json:"peers"`
}

var (
	wgTunnelNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)
	wgEndpointPattern   = regexp.MustCompile(`^(\(none\)|[A-Za-z0-9.:\[\]-]{1,255})$`)
	wgAllowedPattern    = regexp.MustCompile(`^(\(none\)|[0-9A-Fa-f:./,]{1,1000})$`)
)

func emptyWireGuard() statusWireGuard {
	return statusWireGuard{Tunnels: []wgTunnelStatus{}, Peers: []wgPeerStatus{}}
}

// parseStatusWireGuard reads the filtered output. Lines that do not parse are dropped.
func parseStatusWireGuard(out string) statusWireGuard {
	res := emptyWireGuard()
	res.Checked = true
	if strings.TrimSpace(out) == "NOWG" {
		return res
	}
	res.Installed = true
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		switch {
		case len(f) == 4 && f[0] == "I":
			port, err := strconv.Atoi(f[3])
			if !wgTunnelNamePattern.MatchString(f[1]) || err != nil || port < 0 || port > 65535 || len(res.Tunnels) >= maxWGTunnels {
				continue
			}
			pub := f[2]
			if !settingscatalog.ValidWireGuardKey(pub) {
				pub = ""
			}
			res.Tunnels = append(res.Tunnels, wgTunnelStatus{Name: f[1], PublicKey: pub, ListenPort: port})
		case len(f) >= 8 && f[0] == "P":
			if len(f) < 9 {
				f = append(f, "0")
			}
			hs, e1 := strconv.ParseInt(f[5], 10, 64)
			rx, e2 := strconv.ParseInt(f[6], 10, 64)
			tx, e3 := strconv.ParseInt(f[7], 10, 64)
			ka, _ := strconv.Atoi(f[8]) // "off" counts as 0
			if !wgTunnelNamePattern.MatchString(f[1]) || !settingscatalog.ValidWireGuardKey(f[2]) ||
				!wgEndpointPattern.MatchString(f[3]) || !wgAllowedPattern.MatchString(f[4]) ||
				e1 != nil || e2 != nil || e3 != nil || hs < 0 || rx < 0 || tx < 0 || len(res.Peers) >= maxWGPeerRows {
				continue
			}
			res.Peers = append(res.Peers, wgPeerStatus{Tunnel: f[1], PublicKey: f[2], Endpoint: f[3], AllowedIPs: f[4], Handshake: hs, Received: rx, Sent: tx, Keepalive: ka})
		}
	}
	return res
}

// wireGuardRecords stores one read as volatile facts.
func wireGuardRecords(w statusWireGuard) []deviceRecord {
	recs := []deviceRecord{{Category: "network", Entity: entityWGTool, Key: "wg", Fields: map[string]string{"installed": strconv.FormatBool(w.Installed)}}}
	for _, t := range w.Tunnels {
		recs = append(recs, deviceRecord{Category: "network", Entity: entityWGTunnel, Key: t.Name,
			Fields: map[string]string{"public_key": t.PublicKey, "listen_port": strconv.Itoa(t.ListenPort)}})
	}
	for _, p := range w.Peers {
		recs = append(recs, deviceRecord{Category: "network", Entity: entityWGPeerStatus, Key: p.Tunnel + " " + p.PublicKey,
			Fields: map[string]string{"tunnel": p.Tunnel, "public_key": p.PublicKey, "endpoint": p.Endpoint, "allowed_ips": p.AllowedIPs,
				"handshake": strconv.FormatInt(p.Handshake, 10), "received": strconv.FormatInt(p.Received, 10), "sent": strconv.FormatInt(p.Sent, 10), "keepalive": strconv.Itoa(p.Keepalive)}})
	}
	return recs
}

// wireGuardFromRecords is the reverse, for loadStatusSnapshot.
func (w *statusWireGuard) addRecord(entity, key string, f map[string]string) {
	switch entity {
	case entityWGTool:
		w.Checked = true
		w.Installed = f["installed"] == "true"
	case entityWGTunnel:
		port, _ := strconv.Atoi(f["listen_port"])
		w.Tunnels = append(w.Tunnels, wgTunnelStatus{Name: key, PublicKey: f["public_key"], ListenPort: port})
	case entityWGPeerStatus:
		hs, _ := strconv.ParseInt(f["handshake"], 10, 64)
		rx, _ := strconv.ParseInt(f["received"], 10, 64)
		tx, _ := strconv.ParseInt(f["sent"], 10, 64)
		ka, _ := strconv.Atoi(f["keepalive"])
		w.Peers = append(w.Peers, wgPeerStatus{Tunnel: f["tunnel"], PublicKey: f["public_key"], Endpoint: f["endpoint"], AllowedIPs: f["allowed_ips"], Handshake: hs, Received: rx, Sent: tx, Keepalive: ka})
	}
}

// generateWireGuardKey makes an X25519 pair, both halves in WireGuard's base64 form.
func generateWireGuardKey() (private, public string, err error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(k.Bytes()), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes()), nil
}

type wireGuardKeyRequest struct {
	Section string `json:"section"`
}

// makeWireGuardKey serves POST /api/devices/{id}/wireguard/key. It previews a new private key
// for a tunnel through the sealed secret path and returns the public key; the change is applied
// with the usual secret apply route, which asks for the administrator's password. Admin only.
func (a *app) makeWireGuardKey(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_secret_change") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in wireGuardKeyRequest
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || !wgInterfaceNamePattern.MatchString(in.Section) {
		writeError(w, http.StatusBadRequest, "name a tunnel: wg0 to wg3")
		return
	}
	priv, pub, err := generateWireGuardKey()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not make a key")
		return
	}
	a.createSecretPreview(w, r, deviceID, secretChangePreviewRequest{Config: "network", Section: in.Section, Option: "private_key", Value: priv},
		map[string]any{"public_key": pub})
}

const wireGuardPackage = "wireguard-tools"

// wireGuardBringUp runs after the install. A tunnel made before the tools were there stays
// down because netifd had no protocol handler for it. Reload the network config (it only
// touches changed interfaces), then bring up each wireguard interface that is enabled and not
// up. The list comes from the device's own config, never from the browser.
const wireGuardBringUp = ` ; ubus call network reload >/dev/null 2>&1; sleep 2; ` +
	`for i in $(uci -q show network | sed -n "s/^network\.\([A-Za-z0-9_]*\)\.proto='wireguard'$/\1/p"); do ` +
	`[ "$(uci -q get network.$i.disabled)" = 1 ] && continue; [ "$(uci -q get network.$i.auto)" = 0 ] && continue; ` +
	`ifstatus "$i" 2>/dev/null | grep -q '"up": true' || ifup "$i" >/dev/null 2>&1; done; true`

// opWireGuardInstall installs only wireguard-tools from the device's own feeds. The name is a
// constant, never from the browser.
var opWireGuardInstall = packageOperation("wireguard_install", "Install wireguard-tools",
	feedInstallScript(wireGuardPackage)+" && {"+strings.TrimPrefix(wireGuardBringUp, " ;")+" }",
	packageInstallTTL)

// installWireGuard serves POST /api/devices/{id}/wireguard/install. Installing a package is an
// extra change, so the admin types the device name first (the page asks in a confirm box) and
// the install is audited. It reads the tunnel status afterwards to prove the tool is there.
func (a *app) installWireGuard(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "install_wireguard") || !requireOperationRoles(w, r, []operation{opWireGuardInstall}) {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		ConfirmName string `json:"confirm_name"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid install request")
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if strings.TrimSpace(in.ConfirmName) != target.Name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm the install")
		return
	}
	w, r, end, tracked := a.trackDevice(w, r, "wireguard_install", deviceID, target.Name, "Installing WireGuard")
	if !tracked {
		return
	}
	defer end()
	releaseOp, why, err := claimDirectOp(r.Context(), a.db, deviceID, "wireguard_install")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the device")
		return
	}
	if why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	defer releaseOp()
	ctx, cancel := context.WithTimeout(r.Context(), packageJobTimeout)
	defer cancel()
	session, err := openDeviceSession(ctx, target, packageInstallTTL)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	user := currentUser(r)
	if tx, err := a.db.Begin(ctx); err == nil {
		_ = insertAuditEvent(ctx, tx, user.ID, "device.wireguard.install", "device", deviceID, map[string]any{"package": wireGuardPackage})
		_ = tx.Commit(ctx)
	}
	if res := session.runWriteFixed(opWireGuardInstall); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, wireGuardPackage+" could not be installed: "+res.Error)
		return
	}
	res := session.run(statusWireGuardOperation)
	if res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "the install finished but the device could not be checked")
		return
	}
	wg := parseStatusWireGuard(res.Output)
	_ = a.ingestStatusSnapshot(ctx, ingestSourceManual, deviceID, statusSnapshot{ReadAt: time.Now().UTC(), WireGuard: wg}, statusSections{WireGuard: true})
	if !wg.Installed {
		writeError(w, http.StatusBadGateway, "the install finished but "+wireGuardPackage+" was not found on the device")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"installed": true})
}
