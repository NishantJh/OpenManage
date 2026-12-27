package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// OB6 / OB6a: WPA3 SAE wireless mesh planning and staged apply (5-minute rollback window,
// wired-cable setup check, non-DFS channel, STP enabled, mesh_fwding=1, and peer/probe readback).

const (
	meshRollbackSeconds = 300
	meshSignalMinDBm    = -75
	meshSignalPrefer2G  = -65
	meshBackhaulSection = "mesh_backhaul"
	// meshSTPRollbackSeconds covers the netifd bridge rebuild (about 30 s on the lab AX23)
	// plus the read-back and confirm. meshSTPHoldOff waits past the first rebuild before the
	// fresh connection; meshSTPOpenRetry keeps retrying until the bridge is back.
	meshSTPRollbackSeconds = 90
	meshSTPHoldOff         = 30 * time.Second
	meshSTPOpenRetry       = 60 * time.Second
	// meshMaxNodes caps one apply so the request budget below stays bounded.
	meshMaxNodes = 3
	// meshUndoTimeout is the own budget for one earlier-node undo (not tied to the request).
	meshUndoTimeout = 2 * time.Minute
)

// meshApplyBudget is the worst-case time of one apply of n nodes: per node the STP step
// (rollback+90 s) and the mesh step (rollback+90 s), a re-probe, and one undo per earlier node.
func meshApplyBudget(n int) time.Duration {
	perNode := time.Duration(meshSTPRollbackSeconds+90+meshRollbackSeconds+90) * time.Second
	stpUndo := time.Duration(meshSTPRollbackSeconds+90) * time.Second
	// n-1 earlier nodes get a wireless undo plus an STP restore; the failed node may need one STP restore.
	return time.Duration(n)*perNode + time.Duration(n-1)*(meshUndoTimeout+stpUndo) + stpUndo + 60*time.Second
}

var validMeshIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{3,32}$`)

type meshNodeView struct {
	DeviceID    string `json:"device_id"`
	Name        string `json:"name"`
	Role        string `json:"role"`
	Radio5G     string `json:"radio_5g,omitempty"`
	Radio2G     string `json:"radio_2g,omitempty"`
	Channel5G   string `json:"channel_5g,omitempty"`
	MeshSection string `json:"mesh_section,omitempty"`
	MeshID      string `json:"mesh_id,omitempty"`
	Encryption  string `json:"encryption,omitempty"`
	MeshFwding  bool   `json:"mesh_fwding"`
	STP         bool   `json:"stp"`
	SignalDBm   *int   `json:"signal_dbm,omitempty"`
	MeshPeers   int    `json:"mesh_peers"`
	WpadPackage string `json:"wpad_package,omitempty"`
	WpadVariant string `json:"wpad_variant"`
}

type meshView struct {
	Ready         bool           `json:"ready"`
	MeshID        string         `json:"mesh_id"`
	SharedChannel string         `json:"shared_channel"`
	SuggestedBand string         `json:"suggested_band"`
	Blockers      []string       `json:"blockers"`
	Warnings      []string       `json:"warnings"`
	Wpad          meshWpadResult `json:"wpad"`
	Nodes         []meshNodeView `json:"nodes"`
	LinkHealth    meshLinkHealth `json:"link_health"`
	// UndoableIDs are the devices whose mesh apply the app can still undo.
	UndoableIDs []string `json:"undoable_ids"`
}

// meshLinkHealth is the one card's data: is the link up, how strong is it, and how many
// peers does it see. It is derived from stored probes, never a live read.
type meshLinkHealth struct {
	Status    string `json:"status"` // ok, weak, down, unknown
	SignalDBm *int   `json:"signal_dbm,omitempty"`
	Peers     int    `json:"peers"`
	Detail    string `json:"detail"`
}

type meshApplyRequest struct {
	DeviceIDs             []string `json:"device_ids"`
	MeshID                string   `json:"mesh_id"`
	Band                  string   `json:"band"`
	Channel               string   `json:"channel"`
	Encryption            string   `json:"encryption"`
	Key                   string   `json:"key,omitempty"`
	CableConnected        bool     `json:"cable_connected"`
	AcknowledgeDisconnect bool     `json:"acknowledge_disconnect"`
	// NoCableIDs are the selected access points with no setup cable (reachable over Wi-Fi
	// only). Non-empty selects the no-cable apply (mesh_nocable.go); ConfirmNoCable must then
	// be the typed mesh ID.
	NoCableIDs     []string `json:"no_cable_ids,omitempty"`
	ConfirmNoCable string   `json:"confirm_no_cable,omitempty"`
}

type meshApplyNodeResult struct {
	DeviceID    string `json:"device_id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Detail      string `json:"detail"`
	MeshPeers   int    `json:"mesh_peers"`
	FramesSeen  int64  `json:"frames_seen"`
	UnplugReady bool   `json:"unplug_ready"`
}

// meshNodeUndo is the old state of one node, kept in memory so an earlier applied node can be
// restored when a later node fails (L12-2). The mesh key is in OldMesh only in memory; it is
// never stored, logged or put in the response.
type meshNodeUndo struct {
	DeviceID   string
	Name       string
	Radio      string
	OldChannel string
	// OldDisabled/HadDisabled are the radio's old disabled option (apply sets disabled=0).
	OldDisabled string
	HadDisabled bool
	MeshSection string
	HadMesh     bool
	OldMesh     map[string]string
	// STP restore: the apply sets the LAN bridge stp=1. STPChanged is set only when the apply
	// changed it (it was not already 1); STPSection is the bridge section, HadSTP/OldSTP the
	// old stp option, so the undo puts back exactly what was there (or removes the option).
	STPChanged bool
	STPSection string
	HadSTP     bool
	OldSTP     string
}

// meshUndoOp is one staged write that restores the old mesh state.
type meshUndoOp struct {
	Kind    string // set, delete_section, delete_option
	Config  string
	Section string
	Option  string
	Values  map[string]string
}

// meshAppliedKeys are the mesh interface options the apply writes.
var meshAppliedKeys = []string{"device", "mode", "mesh_id", "mesh_fwding", "encryption", "network", "disabled", "key"}

// meshUndoOps is the inverse of the mesh apply: restore the old channel and either restore the
// old mesh interface or remove the new one. STP is left on (it is the safe state and undoing it
// would rebuild the bridge again).
func meshUndoOps(u meshNodeUndo) []meshUndoOp {
	var ops []meshUndoOp
	if u.OldChannel == "" {
		ops = append(ops, meshUndoOp{Kind: "delete_option", Config: "wireless", Section: u.Radio, Option: "channel"})
	} else {
		ops = append(ops, meshUndoOp{Kind: "set", Config: "wireless", Section: u.Radio, Values: map[string]string{"channel": u.OldChannel}})
	}
	if u.HadDisabled {
		ops = append(ops, meshUndoOp{Kind: "set", Config: "wireless", Section: u.Radio, Values: map[string]string{"disabled": u.OldDisabled}})
	} else {
		ops = append(ops, meshUndoOp{Kind: "delete_option", Config: "wireless", Section: u.Radio, Option: "disabled"})
	}
	if u.HadMesh {
		if len(u.OldMesh) > 0 {
			ops = append(ops, meshUndoOp{Kind: "set", Config: "wireless", Section: u.MeshSection, Values: u.OldMesh})
		}
		// Options the apply writes that did not exist before are removed again, so the new
		// passphrase (key) and the other new values do not stay behind.
		for _, k := range meshAppliedKeys {
			if _, ok := u.OldMesh[k]; !ok {
				ops = append(ops, meshUndoOp{Kind: "delete_option", Config: "wireless", Section: u.MeshSection, Option: k})
			}
		}
	} else {
		ops = append(ops, meshUndoOp{Kind: "delete_section", Config: "wireless", Section: u.MeshSection})
	}
	return ops
}

// meshRollbackOrder lists the applied nodes in reverse order, so the last one is undone first.
func meshRollbackOrder(applied []meshNodeUndo) []string {
	out := make([]string, 0, len(applied))
	for i := len(applied) - 1; i >= 0; i-- {
		out = append(out, applied[i].DeviceID)
	}
	return out
}

// markMeshNodesRolledBack updates the earlier nodes' results after the undo ran.
func markMeshNodesRolledBack(results []meshApplyNodeResult, ids []string, undoStatus, detail string) {
	for _, id := range ids {
		for i := range results {
			if results[i].DeviceID != id {
				continue
			}
			if undoStatus == "applied" {
				results[i].Status = "rolled_back"
				results[i].Detail = "The earlier node was rolled back because a later node failed."
			} else {
				results[i].Status = "failed"
				results[i].Detail = "The earlier node could not be rolled back: " + detail
			}
			results[i].UnplugReady = false
		}
	}
}

type meshApplyResponse struct {
	Status      string                `json:"status"`
	MeshID      string                `json:"mesh_id"`
	Channel     string                `json:"channel"`
	Band        string                `json:"band"`
	UnplugReady bool                  `json:"unplug_ready"`
	NoCable     bool                  `json:"no_cable,omitempty"`
	Passphrase  string                `json:"passphrase,omitempty"`
	Nodes       []meshApplyNodeResult `json:"nodes"`
}

func firstRadioOfBand(cfg uciConfig, band string) (radioName, channel string) {
	for _, r := range wirelessRadios(cfg) {
		if radioBand(cfg, "wireless."+r) == band {
			return r, cfg["wireless."+r+".channel"]
		}
	}
	return "", ""
}

func existingMeshSection(cfg uciConfig) (section, id, enc string, fwding bool) {
	for _, s := range sectionsOfType(cfg, "wireless", "wifi-iface") {
		p := "wireless." + s
		if cfg[p+".mode"] == "mesh" {
			return s, cfg[p+".mesh_id"], cfg[p+".encryption"], cfg[p+".mesh_fwding"] == "1"
		}
	}
	return "", "", "", false
}

func bridgeSTPSection(cfg uciConfig) (pkgSection, key string, enabled bool) {
	if _, ok := cfg["network.br-lan"]; ok {
		return "br-lan", "network.br-lan.stp", cfg["network.br-lan.stp"] == "1"
	}
	for _, s := range sectionsOfType(cfg, "network", "device") {
		// Only the LAN bridge: another bridge (guest, IoT) must not get STP by mistake.
		if cfg["network."+s+".name"] == "br-lan" {
			return s, "network." + s + ".stp", cfg["network."+s+".stp"] == "1"
		}
	}
	if _, ok := cfg["network.lan"]; ok {
		return "lan", "network.lan.stp", cfg["network.lan.stp"] == "1"
	}
	return "lan", "network.lan.stp", false
}

// meshBridgeHealthOperation reads the LAN bridge after STP is enabled. netifd rebuilds the
// bridge for about 30 s; the fresh connection is only accepted once a port is forwarding.
var meshBridgeHealthOperation = operation{
	Name: "mesh_bridge_health", Label: "LAN bridge health", Class: operationRead, Roles: rolesAdmin,
	Timeout: changeStepTimeout, OutputLimit: 16 * 1024, Audit: auditBestEffort,
	command: `echo "@@bridge"; if command -v bridge >/dev/null 2>&1; then bridge link show 2>/dev/null; fi; ` +
		`echo "@@brctl"; if command -v brctl >/dev/null 2>&1; then brctl show br-lan 2>/dev/null; fi; ` +
		// sysfs always exists, so the check works on stock images without bridge or brctl.
		// Port state 3 = forwarding.
		`echo "@@sys"; if [ -d /sys/class/net/br-lan/brif ]; then echo present; ` +
		`for f in /sys/class/net/br-lan/brif/*/state; do [ -r "$f" ] && cat "$f"; done; fi; true`,
}

// parseMeshBridgeHealth reports whether the bridge state was readable and whether at least one
// port is forwarding. `bridge link show` wins; `brctl show br-lan` is the stock fallback.
func parseMeshBridgeHealth(out string) (known, up bool) {
	sections := splitInventorySections(out)
	for _, line := range sections["bridge"] {
		if !strings.Contains(line, "master br-lan") {
			continue
		}
		known = true
		if strings.Contains(line, "state forwarding") || strings.Contains(line, "state up") {
			up = true
		}
	}
	if known {
		return known, up
	}
	lines := sections["brctl"]
	if len(lines) == 0 {
		return parseMeshBridgeSys(sections["sys"])
	}
	known = true
	for i, line := range lines {
		if i == 0 {
			continue // header
		}
		f := strings.Fields(line)
		// A bridge line with an interface has four fields; extra ports continue on their own
		// line with one field. A bridge with no ports has three fields and no port line.
		if len(f) >= 4 || (len(f) == 1 && f[0] != "") {
			up = true
		}
	}
	return known, up
}

// parseMeshBridgeSys reads the sysfs fallback: a "present" line, then one state number per
// bridge port (3 = forwarding).
func parseMeshBridgeSys(lines []string) (known, up bool) {
	for _, line := range lines {
		switch strings.TrimSpace(line) {
		case "present":
			known = true
		case "3":
			up = true
		}
	}
	return known, up
}

// meshApplySteps lists the staged steps for one node. STP comes first when it is off, so the
// bridge rebuild finishes before the mesh apply starts (L12-1).
func meshApplySteps(stpOn bool) []string {
	if stpOn {
		return []string{"mesh"}
	}
	return []string{"stp", "mesh"}
}

func allowedMeshChannel(band, ch string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(ch))
	if err != nil {
		return false
	}
	switch band {
	case "2g":
		return n == 1 || n == 6 || n == 11
	case "5g":
		if advisorDFSChannel("5g", n) {
			return false
		}
		switch n {
		case 36, 40, 44, 48, 149, 153, 157, 161, 165:
			return true
		}
	}
	return false
}

func defaultMeshBandAndChannel(cfgs map[string]uciConfig, minSignal *int) (band, channel string) {
	if minSignal != nil && *minSignal < meshSignalPrefer2G {
		return "2g", "1"
	}
	counts := map[string]int{}
	for _, cfg := range cfgs {
		_, ch := firstRadioOfBand(cfg, "5g")
		if allowedMeshChannel("5g", ch) {
			counts[ch]++
		}
	}
	bestCh, bestN := "36", 0
	for ch, n := range counts {
		if n > bestN || (n == bestN && ch < bestCh) {
			bestCh, bestN = ch, n
		}
	}
	return "5g", bestCh
}

// validateMeshApply enforces every safety invariant for OB6 / OB6a mesh creation:
// matching full wpad-mesh-*, WPA3 SAE only, non-DFS channel, signal >= -75 dBm,
// Ethernet setup cable present, and explicit reconnect acknowledgement.
func validateMeshApply(req meshApplyRequest, wpad meshWpadResult, cfgs map[string]uciConfig, minSignal *int) (band, ch, meshID, msg string) {
	if len(req.DeviceIDs) < 2 {
		return "", "", "", "pick at least two access points to link over Wi-Fi"
	}
	if len(req.DeviceIDs) > meshMaxNodes {
		return "", "", "", "link at most 3 access points over Wi-Fi in one go"
	}
	if reason := meshBlockReason(wpad); reason != "" {
		return "", "", "", reason
	}
	if enc := strings.ToLower(strings.TrimSpace(req.Encryption)); enc != "" && enc != "sae" {
		return "", "", "", "wireless mesh must use WPA3 SAE encryption; open or WPA2 mesh is refused"
	}
	meshID = strings.TrimSpace(req.MeshID)
	if !validMeshIDPattern.MatchString(meshID) {
		return "", "", "", "mesh ID must be 3 to 32 letters, numbers, hyphens, or underscores"
	}
	band = strings.ToLower(strings.TrimSpace(req.Band))
	if band == "" {
		band = "5g"
	}
	if band != "5g" && band != "2g" {
		return "", "", "", "band must be 5g or 2g"
	}
	ch = strings.TrimSpace(req.Channel)
	if ch == "" {
		if band == "2g" {
			ch = "1"
		} else {
			ch = "36"
		}
	}
	if n, err := strconv.Atoi(ch); err == nil && band == "5g" && advisorDFSChannel("5g", n) {
		return "", "", "", "channel " + ch + " uses radar detection (DFS), which is refused; pick a non-DFS channel (36-48 or 149-165)"
	}
	if !allowedMeshChannel(band, ch) {
		return "", "", "", "pick a standard non-DFS channel (36-48 or 149-165 on 5 GHz; 1, 6, or 11 on 2.4 GHz)"
	}
	if minSignal != nil && *minSignal < meshSignalMinDBm {
		return "", "", "", "stored signal between nodes is too weak (" + strconv.Itoa(*minSignal) + " dBm; minimum -75 dBm)"
	}
	noCable, msg := meshNoCableCheck(req, meshID, minSignal, cfgs)
	if msg != "" {
		return "", "", "", msg
	}
	if !noCable && !req.CableConnected {
		return "", "", "", "confirm that each access point is still plugged in by Ethernet cable during setup so failed links roll back cleanly"
	}
	if !req.AcknowledgeDisconnect {
		return "", "", "", "acknowledge that changing the shared Wi-Fi channel and adding a mesh link briefly reconnects clients"
	}
	for _, id := range req.DeviceIDs {
		cfg, ok := cfgs[id]
		if !ok {
			return "", "", "", "refresh every selected access point before setting up the mesh"
		}
		if radio, _ := firstRadioOfBand(cfg, band); radio == "" {
			return "", "", "", "a selected access point does not have a " + band + " radio"
		}
	}
	return band, ch, meshID, ""
}

// meshPeerProbeOperation reads live 802.11s station dump to prove a wireless mesh peer exists
// and carries frames (not an Ethernet-only loop). Word-list clean.
var meshPeerProbeOperation = operation{
	Name: "mesh_peer_probe", Label: "Mesh peer read-back", Class: operationRead,
	Roles: rolesAdmin, Timeout: healthCheckTimeout, OutputLimit: 8192, Audit: auditBestEffort,
	command: `exec 2>/dev/null
echo @@mesh
for i in $(iw dev | awk '$1=="Interface"{print $2}'); do
  if iw dev "$i" info | grep -q 'type mesh point'; then
    echo "iface $i"
    iw dev "$i" station dump | awk '/^Station /{print "peer " $2} /rx packets:/{print "rx " $3} /tx packets:/{print "tx " $3}'
  fi
done
true`,
}

type meshPeerProbe struct {
	Iface      string
	Peers      int
	FramesSeen int64
}

func parseMeshPeerProbe(out string) meshPeerProbe {
	var p meshPeerProbe
	sec := splitInventorySections(out)["mesh"]
	for _, line := range sec {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		switch f[0] {
		case "iface":
			p.Iface = f[1]
		case "peer":
			p.Peers++
		case "rx", "tx":
			if n, err := strconv.ParseInt(f[1], 10, 64); err == nil && n > 0 {
				p.FramesSeen += n
			}
		}
	}
	return p
}

func (a *app) buildMeshView(ctx context.Context) (meshView, error) {
	nodes, err := a.meshNodes(ctx)
	if err != nil {
		return meshView{}, err
	}
	wpad := meshWpadCheck(nodes)
	out := meshView{
		Wpad:        wpad,
		Nodes:       []meshNodeView{},
		Blockers:    []string{},
		Warnings:    []string{},
		UndoableIDs: []string{},
	}
	if reason := meshBlockReason(wpad); reason != "" {
		out.Blockers = append(out.Blockers, reason)
	}
	cfgs := map[string]uciConfig{}
	var minSignal *int
	meshIDSeen := ""
	for _, n := range nodes {
		nv := meshNodeView{
			DeviceID:    n.DeviceID,
			Name:        n.Name,
			Role:        "ap",
			WpadPackage: n.Wpad,
			WpadVariant: string(classifyHostapd([]string{n.Wpad}).Variant),
		}
		if sc, ok, err := a.stateConfigOf(ctx, n.DeviceID); err == nil && ok {
			cfgs[n.DeviceID] = sc.Cfg
			nv.Radio5G, nv.Channel5G = firstRadioOfBand(sc.Cfg, "5g")
			nv.Radio2G, _ = firstRadioOfBand(sc.Cfg, "2g")
			nv.MeshSection, nv.MeshID, nv.Encryption, nv.MeshFwding = existingMeshSection(sc.Cfg)
			_, _, nv.STP = bridgeSTPSection(sc.Cfg)
			if nv.MeshID != "" && meshIDSeen == "" {
				meshIDSeen = nv.MeshID
			}
			if nch, err := strconv.Atoi(nv.Channel5G); err == nil && advisorDFSChannel("5g", nch) {
				out.Blockers = append(out.Blockers, n.Name+" uses DFS channel "+nv.Channel5G+"; pick a non-DFS channel (36-48 or 149-165) for mesh.")
			}
		} else {
			out.Blockers = append(out.Blockers, "Refresh "+n.Name+" so OpenManage has its stored configuration.")
		}
		var rawFields []byte
		if err := a.db.QueryRow(ctx, `SELECT fields FROM device_records WHERE device_id=$1 AND category='wifi' AND entity=$2 LIMIT 1`, n.DeviceID, entityMeshUplink).Scan(&rawFields); err == nil {
			var f map[string]string
			if json.Unmarshal(rawFields, &f) == nil {
				if mp, err := strconv.Atoi(f["mesh_peers"]); err == nil {
					nv.MeshPeers = mp
				}
			}
		}
		var sig int
		if err := a.db.QueryRow(ctx, `SELECT MIN((fields->>'signal')::int) FROM device_records WHERE device_id=$1 AND category='wifi' AND entity IN ($2,$3) AND (fields->>'signal') ~ '^-[0-9]+$'`, n.DeviceID, entityNeighbourAP, entityChanSurvey).Scan(&sig); err == nil && sig < 0 {
			s := sig
			nv.SignalDBm = &s
			if minSignal == nil || s < *minSignal {
				minSignal = &s
			}
		}
		out.Nodes = append(out.Nodes, nv)
	}
	if minSignal != nil {
		if *minSignal < meshSignalMinDBm {
			out.Blockers = append(out.Blockers, "Signal between nodes is too weak ("+strconv.Itoa(*minSignal)+" dBm; need at least -75 dBm).")
		} else if *minSignal < meshSignalPrefer2G {
			out.Warnings = append(out.Warnings, "5 GHz signal is weak ("+strconv.Itoa(*minSignal)+" dBm); 2.4 GHz mesh backhaul is recommended for reliability.")
		}
	}
	band, ch := defaultMeshBandAndChannel(cfgs, minSignal)
	out.SuggestedBand = band
	out.SharedChannel = ch
	if meshIDSeen == "" {
		meshIDSeen = "om-mesh"
	}
	out.MeshID = meshIDSeen
	out.Ready = len(out.Blockers) == 0 && len(out.Nodes) >= 2 && wpad.Ready
	out.LinkHealth = meshLinkHealthFor(out.Nodes, minSignal)
	out.UndoableIDs, err = a.undoableMeshDevices(ctx)
	if err != nil {
		return meshView{}, err
	}
	return out, nil
}

// meshLinkHealthFor turns the stored peer count and signal into the one link-health card.
func meshLinkHealthFor(nodes []meshNodeView, minSignal *int) meshLinkHealth {
	h := meshLinkHealth{Status: "unknown", Detail: "No Wi-Fi link has been set up yet."}
	peers := 0
	for _, n := range nodes {
		if n.MeshPeers > peers {
			peers = n.MeshPeers
		}
	}
	h.Peers = peers
	if minSignal != nil {
		s := *minSignal
		h.SignalDBm = &s
	}
	switch {
	case peers == 0 && minSignal == nil:
		return h
	case peers == 0:
		h.Status, h.Detail = "down", "The link is not up; the wired configuration is still in place."
	case minSignal != nil && *minSignal < meshSignalMinDBm:
		h.Status, h.Detail = "weak", "The link is up but the signal is weak; move the access point closer or add a cable."
	default:
		h.Status, h.Detail = "ok", "The link is up and stable."
	}
	return h
}

func (a *app) getNetworkMesh(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_network_mesh") {
		return
	}
	view, err := a.buildMeshView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read stored mesh readiness")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *app) applyNetworkMesh(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_network_mesh") {
		return
	}
	var req meshApplyRequest
	if err := decodeJSONBody(w, r, 16*1024, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid mesh apply request")
		return
	}
	if _, err := encryptionKey(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "mesh apply is disabled: server encryption key is not configured")
		return
	}
	seenIDs := map[string]bool{}
	cleanIDs := make([]string, 0, len(req.DeviceIDs))
	for _, raw := range req.DeviceIDs {
		id := strings.ToLower(strings.TrimSpace(raw))
		if !validUUID(id) {
			writeError(w, http.StatusBadRequest, "invalid device ID")
			return
		}
		if !seenIDs[id] {
			seenIDs[id] = true
			cleanIDs = append(cleanIDs, id)
		}
	}
	req.DeviceIDs = cleanIDs
	noCableIDs := make([]string, 0, len(req.NoCableIDs))
	for _, raw := range req.NoCableIDs {
		id := strings.ToLower(strings.TrimSpace(raw))
		if !validUUID(id) {
			writeError(w, http.StatusBadRequest, "invalid device ID")
			return
		}
		noCableIDs = append(noCableIDs, id)
	}
	req.NoCableIDs = noCableIDs

	nodes, err := a.meshNodes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read stored mesh packages")
		return
	}
	nodeSet := make([]nodePackages, 0, len(req.DeviceIDs))
	for _, n := range nodes {
		if seenIDs[n.DeviceID] {
			nodeSet = append(nodeSet, n)
		}
	}
	wpad := meshWpadCheck(nodeSet)

	cfgs := map[string]uciConfig{}
	names := map[string]string{}
	var minSignal *int
	for _, n := range nodeSet {
		names[n.DeviceID] = n.Name
		if sc, ok, err := a.stateConfigOf(r.Context(), n.DeviceID); err == nil && ok {
			cfgs[n.DeviceID] = sc.Cfg
		}
		var sig int
		if err := a.db.QueryRow(r.Context(), `SELECT MIN((fields->>'signal')::int) FROM device_records WHERE device_id=$1 AND category='wifi' AND entity IN ($2,$3) AND (fields->>'signal') ~ '^-[0-9]+$'`, n.DeviceID, entityNeighbourAP, entityChanSurvey).Scan(&sig); err == nil && sig < 0 {
			if minSignal == nil || sig < *minSignal {
				s := sig
				minSignal = &s
			}
		}
	}
	band, ch, meshID, errMsg := validateMeshApply(req, wpad, cfgs, minSignal)
	if errMsg != "" {
		writeError(w, http.StatusConflict, errMsg)
		return
	}

	passphrase := req.Key
	generatedPassphrase := ""
	if passphrase == "" {
		passphrase, err = generateWifiPassphrase()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not generate a mesh passphrase")
			return
		}
		generatedPassphrase = passphrase
	} else if !validWifiPassphrase(passphrase) {
		writeError(w, http.StatusBadRequest, "mesh passphrase must be 8 to 63 printable ASCII characters")
		return
	}

	releaseOps, claimed := a.claimOpsOrReply(w, r, "mesh", req.DeviceIDs...)
	if !claimed {
		return
	}
	defer releaseOps()
	user := r.Context().Value(userContextKey).(authUser)
	if len(req.NoCableIDs) > 0 {
		a.applyNetworkMeshNoCable(w, r, req, names, user.ID, band, ch, meshID, passphrase, generatedPassphrase)
		return
	}
	progress := make([]jobDevice, len(req.DeviceIDs))
	for i, id := range req.DeviceIDs {
		progress[i] = jobDevice{ID: id, Name: names[id]}
	}
	job, err := a.startLongJob(r.Context(), "mesh_apply", "", progress)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	defer job.finish()
	results := make([]meshApplyNodeResult, 0, len(req.DeviceIDs))
	var applied []meshNodeUndo
	allOK := true
	allUnplugReady := true
	for _, id := range req.DeviceIDs {
		job.step(id, "Setting up the mesh link")
		nodeRes, undo := a.applyMeshSAEOneDevice(r.Context(), id, names[id], user.ID, band, ch, meshID, passphrase)
		results = append(results, nodeRes)
		if nodeRes.Status == "applied" {
			job.done(id, "ok", "")
		} else {
			job.done(id, "failed", nodeRes.Detail)
		}
		if nodeRes.Status != "applied" {
			allOK = false
			allUnplugReady = false
			if undo.STPChanged {
				// The node's own mesh step was rolled back by the device; put its bridge STP back too.
				if st, d := a.restoreMeshSTP(context.WithoutCancel(r.Context()), undo, user.ID); st != "applied" {
					results[len(results)-1].Detail += "; bridge spanning-tree setting not restored: " + d
				}
			}
			break
		}
		applied = append(applied, undo)
		if err := a.storeMeshUndo(context.WithoutCancel(r.Context()), user.ID, undo); err != nil {
			nodeRes.Detail += " (the old state could not be saved, so the app cannot undo this node)"
			results[len(results)-1] = nodeRes
		}
		if !nodeRes.UnplugReady {
			allUnplugReady = false
		}
	}
	if !allOK && len(applied) > 0 {
		// A later node failed: restore the earlier nodes in reverse order (L12-2).
		for _, id := range meshRollbackOrder(applied) {
			var undo meshNodeUndo
			for _, u := range applied {
				if u.DeviceID == id {
					undo = u
					break
				}
			}
			job.step(id, "Putting the old setting back")
			undoStatus, detail := a.undoMeshSAEOneDevice(context.WithoutCancel(r.Context()), undo, user.ID)
			markMeshNodesRolledBack(results, []string{id}, undoStatus, detail)
			job.done(id, "skipped", "Rolled back: "+detail)
			if undoStatus == "applied" {
				a.markMeshUndone(context.WithoutCancel(r.Context()), id)
			}
		}
	}
	if allOK && len(results) == len(req.DeviceIDs) {
		// L12-3: node 1 is verified before its peer exists, so its own result is not ready.
		// Re-probe every node once now that all are up and compute the unplug prompt from that.
		probes := a.reprobeMeshNodes(r.Context(), req.DeviceIDs)
		allUnplugReady = applyMeshReprobe(results, probes, req.DeviceIDs)
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Name < results[j].Name })
	status := "applied"
	if !allOK {
		status = "failed"
	}
	if tx, err := a.db.Begin(r.Context()); err == nil {
		_ = insertAuditEvent(r.Context(), tx, user.ID, "network.mesh.apply", "network_mesh", meshID, map[string]any{
			"devices": len(req.DeviceIDs), "band": band, "channel": ch, "status": status,
		})
		_ = tx.Commit(r.Context())
	}

	resp := meshApplyResponse{
		Status:      status,
		MeshID:      meshID,
		Channel:     ch,
		Band:        band,
		UnplugReady: allUnplugReady && len(results) == len(req.DeviceIDs),
		Passphrase:  generatedPassphrase,
		Nodes:       results,
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

// meshApplyOutcome maps the staged apply result to the unplug prompt. A failed or rolled
// back change leaves the wired configuration in place; an applied change is only safe to
// unplug when the peer is up and frames crossed the link.
func meshApplyOutcome(status string, probe meshPeerProbe) (bool, string) {
	switch status {
	case "applied":
		if probe.Peers > 0 && probe.FramesSeen > 0 {
			return true, "The link is up and stable. Unplug the cable now."
		}
		return false, "The link did not come up; the wired configuration is still in place."
	case "rolled_back":
		return false, "The change was rolled back; the wired configuration is in place."
	default:
		return false, "The change did not apply; the wired configuration is in place."
	}
}

// applyMeshSTP enables bridge spanning-tree protection as its own staged step. netifd rebuilds
// br-lan for about 30 s, so the fresh connection is held off and retried until a port is
// forwarding; the mesh apply then starts on a device that is already back. The rollback uses a
// plain connection so a still rebuilding bridge does not block the undo.
func (a *app) applyMeshSTP(ctx context.Context, target deviceTarget, deviceID, name, userID, stpSec string) (string, string) {
	return a.setMeshSTP(ctx, target, deviceID, name, userID, stpSec, true, "1")
}

// restoreMeshSTP puts the bridge stp option back to its recorded old value (or removes it when
// it was not set before), as the same hold-off and retry step so the rebuild is waited out.
func meshSTPRestorePlan(u meshNodeUndo) (need, set bool, val string) {
	if !u.STPChanged {
		return false, false, ""
	}
	return true, u.HadSTP, u.OldSTP
}

func (a *app) restoreMeshSTP(ctx context.Context, u meshNodeUndo, userID string) (string, string) {
	need, set, val := meshSTPRestorePlan(u)
	if !need {
		return "applied", ""
	}
	target, _, err := readDeviceUCIExport(ctx, a, u.DeviceID)
	if err != nil {
		return "failed", "could not read live settings from " + u.Name
	}
	return a.setMeshSTP(ctx, target, u.DeviceID, u.Name, userID, u.STPSection, set, val)
}

// setMeshSTP stages the bridge stp option: set it to val, or delete it when set is false.
func (a *app) setMeshSTP(ctx context.Context, target deviceTarget, deviceID, name, userID, stpSec string, set bool, val string) (string, string) {
	dctx, cancel := context.WithTimeout(ctx, time.Duration(meshSTPRollbackSeconds+90)*time.Second)
	defer cancel()
	if _, fail := a.captureSnapshot(dctx, deviceID, userID, false); fail != nil {
		return "failed", "could not take a baseline configuration snapshot"
	}
	session, err := openDeviceSession(dctx, target, changeStepTimeout)
	if err != nil {
		return "failed", "could not open a verified SSH session to " + name
	}
	defer session.Close()
	openPlain := func() (*deviceSession, error) {
		return openDeviceSession(dctx, target, changeStepTimeout)
	}
	spec := stagedApplySpec{
		Target:         target,
		Session:        session,
		Grants:         [][]string{{"network", "read"}, {"network", "write"}},
		Touched:        []string{"network"},
		Rollback:       meshSTPRollbackSeconds,
		SessionTimeout: meshSTPRollbackSeconds * 2,
		HoldOff:        meshSTPHoldOff,
		OpenRetryFor:   meshSTPOpenRetry,
		AppliedDetail:  "Bridge spanning-tree protection applied and the LAN bridge came back.",
		Stage: func(rpcID string) string {
			if !set {
				if res := session.runWrite(opUCIDelete, map[string]any{
					"ubus_rpc_session": rpcID, "config": "network", "section": stpSec, "option": "stp",
				}); res.Status != "ok" {
					return "could not stage the old bridge spanning-tree setting"
				}
				return ""
			}
			if res := session.runWrite(opUCISet, map[string]any{
				"ubus_rpc_session": rpcID,
				"config":           "network",
				"section":          stpSec,
				"values":           map[string]string{"stp": val},
			}); res.Status != "ok" {
				return "could not stage bridge spanning-tree protection (stp=" + val + ")"
			}
			return ""
		},
		Verify: func(verify *deviceSession, _ time.Time) string {
			vcfg, err := readInsideRollbackWindow(verify)
			if err != nil {
				return "could not read configuration after enabling STP"
			}
			got, has := vcfg["network."+stpSec+".stp"]
			if (set && got != val) || (!set && has) {
				return "bridge spanning-tree setting did not read back"
			}
			return ""
		},
		Open: func() (*deviceSession, error) {
			sess, err := openPlain()
			if err != nil {
				return nil, err
			}
			res := sess.run(meshBridgeHealthOperation)
			if res.Status != "ok" {
				sess.Close()
				return nil, errMeshBridgeNotReady
			}
			known, up := parseMeshBridgeHealth(res.Output)
			if !known || !up {
				sess.Close()
				return nil, errMeshBridgeNotReady
			}
			return sess, nil
		},
		RollbackOpen: openPlain,
	}
	status, detail := runStagedApply(spec)
	if status == "applied" {
		if exp := session.run(withTimeout(10*time.Second, settingsExportOperation)); exp.Status == "ok" {
			a.ingestLiveExport(dctx, ingestSourceApply, deviceID, userID, true, exp.Output)
		}
		_, _ = a.captureSnapshot(dctx, deviceID, userID, true)
	}
	return status, detail
}

var errMeshBridgeNotReady = errors.New("LAN bridge is not back yet")

// meshNodePlan is one node's live state read before the mesh apply.
type meshNodePlan struct {
	target          deviceTarget
	radio           string
	meshSec         string
	hasExistingMesh bool
	stpOn           bool
	// foldSTP stages bridge stp=1 inside the mesh apply itself (no-cable nodes), so the one
	// device-side rollback timer reverts radio, mesh and bridge together.
	foldSTP bool
	undo    meshNodeUndo
}

// readMeshNodePlan reads the live settings and records the old state for the undo.
func readMeshNodePlan(ctx context.Context, a *app, deviceID, name, band string) (meshNodePlan, string) {
	p := meshNodePlan{undo: meshNodeUndo{DeviceID: deviceID, Name: name}}
	target, liveCfg, err := readDeviceUCIExport(ctx, a, deviceID)
	if err != nil {
		return p, "could not read live settings from " + name
	}
	p.target = target
	radio, _ := firstRadioOfBand(liveCfg, band)
	if radio == "" {
		return p, name + " has no " + band + " radio"
	}
	p.radio = radio
	p.undo.Radio = radio
	p.undo.OldChannel = liveCfg["wireless."+radio+".channel"]
	p.undo.OldDisabled, p.undo.HadDisabled = liveCfg["wireless."+radio+".disabled"]
	meshSec, _, _, _ := existingMeshSection(liveCfg)
	p.hasExistingMesh = meshSec != ""
	if !p.hasExistingMesh {
		meshSec = meshBackhaulSection
	}
	p.meshSec = meshSec
	p.undo.MeshSection = meshSec
	p.undo.HadMesh = p.hasExistingMesh
	if p.hasExistingMesh {
		p.undo.OldMesh = map[string]string{}
		for _, k := range meshAppliedKeys {
			if v, ok := liveCfg["wireless."+meshSec+"."+k]; ok {
				p.undo.OldMesh[k] = v
			}
		}
	}
	stpSec, _, stpOn := bridgeSTPSection(liveCfg)
	p.stpOn = stpOn
	p.undo.STPSection = stpSec
	p.undo.OldSTP, p.undo.HadSTP = liveCfg["network."+stpSec+".stp"]
	return p, ""
}

// meshSTPStep runs the separate STP step when the bridge has it off (L12-1).
func (a *app) meshSTPStep(ctx context.Context, p *meshNodePlan, userID string) (string, string) {
	for _, step := range meshApplySteps(p.stpOn) {
		if step != "stp" {
			continue
		}
		status, detail := a.applyMeshSTP(ctx, p.target, p.undo.DeviceID, p.undo.Name, userID, p.undo.STPSection)
		if status != "applied" {
			return status, "could not enable bridge spanning-tree protection: " + detail
		}
		p.undo.STPChanged = true
	}
	return "applied", ""
}

// meshApplySpec is the staged mesh write for one node. The peer probe read inside the
// rollback window is written to probe.
func (a *app) meshApplySpec(ctx context.Context, p meshNodePlan, session *deviceSession, channel, meshID, passphrase string, probe *meshPeerProbe) stagedApplySpec {
	radio, meshSec, hasExistingMesh, deviceID := p.radio, p.meshSec, p.hasExistingMesh, p.undo.DeviceID
	return stagedApplySpec{
		Target:         p.target,
		Session:        session,
		Grants:         [][]string{{"wireless", "read"}, {"wireless", "write"}, {"network", "read"}, {"network", "write"}},
		Touched:        []string{"wireless", "network"},
		Rollback:       meshRollbackSeconds,
		SessionTimeout: meshRollbackSeconds * 2,
		AppliedDetail:  "WPA3 SAE mesh applied with 5-minute rollback protection and read back.",
		Stage: func(rpcID string) string {
			if res := session.runWrite(opUCISet, map[string]any{
				"ubus_rpc_session": rpcID,
				"config":           "wireless",
				"section":          radio,
				"values":           map[string]string{"channel": channel, "disabled": "0"},
			}); res.Status != "ok" {
				return "could not stage the shared mesh radio channel"
			}
			meshVals := map[string]string{
				"device":      radio,
				"mode":        "mesh",
				"mesh_id":     meshID,
				"mesh_fwding": "1",
				"encryption":  "sae",
				"network":     "lan",
				"disabled":    "0",
				"key":         passphrase,
			}
			if hasExistingMesh {
				if res := session.runWrite(opUCISet, map[string]any{
					"ubus_rpc_session": rpcID,
					"config":           "wireless",
					"section":          meshSec,
					"values":           meshVals,
				}); res.Status != "ok" {
					return "could not stage the SAE mesh interface"
				}
			} else {
				if res := session.runWrite(opUCIAdd, map[string]any{
					"ubus_rpc_session": rpcID,
					"config":           "wireless",
					"type":             "wifi-iface",
					"name":             meshSec,
					"values":           meshVals,
				}); res.Status != "ok" {
					return "could not stage the new SAE mesh interface"
				}
			}
			if p.foldSTP && p.undo.STPSection != "" {
				if res := session.runWrite(opUCISet, map[string]any{
					"ubus_rpc_session": rpcID,
					"config":           "network",
					"section":          p.undo.STPSection,
					"values":           map[string]string{"stp": "1"},
				}); res.Status != "ok" {
					return "could not stage bridge spanning-tree protection"
				}
			}
			return ""
		},
		Verify: func(verify *deviceSession, _ time.Time) string {
			vcfg, err := readInsideRollbackWindow(verify)
			if err != nil {
				return "could not read configuration after applying mesh settings"
			}
			if p.foldSTP && p.undo.STPSection != "" && vcfg["network."+p.undo.STPSection+".stp"] != "1" {
				return "bridge spanning-tree setting did not read back"
			}
			p := "wireless." + meshSec
			if vcfg[p+".mode"] != "mesh" || vcfg[p+".encryption"] != "sae" || vcfg[p+".mesh_fwding"] != "1" || vcfg[p+".mesh_id"] != meshID {
				return "SAE mesh configuration did not read back as expected"
			}
			if vcfg["wireless."+radio+".channel"] != channel {
				return "shared mesh channel did not read back"
			}
			if res := verify.run(meshPeerProbeOperation); res.Status == "ok" {
				*probe = parseMeshPeerProbe(res.Output)
				a.ingestMeshPeerProbe(ctx, ingestSourceApply, deviceID, *probe)
			}
			return ""
		},
	}
}

func (a *app) applyMeshSAEOneDevice(ctx context.Context, deviceID, name, userID, band, channel, meshID, passphrase string) (meshApplyNodeResult, meshNodeUndo) {
	out := meshApplyNodeResult{DeviceID: deviceID, Name: name, Status: "failed"}
	dctx, cancel := context.WithTimeout(ctx, time.Duration(meshRollbackSeconds+90)*time.Second)
	defer cancel()

	plan, msg := readMeshNodePlan(dctx, a, deviceID, name, band)
	if msg != "" {
		out.Detail = msg
		return out, plan.undo
	}
	if status, detail := a.meshSTPStep(dctx, &plan, userID); status != "applied" {
		out.Status, out.Detail = status, detail
		return out, plan.undo
	}
	undo := plan.undo

	if _, fail := a.captureSnapshot(dctx, deviceID, userID, false); fail != nil {
		out.Detail = "could not take a baseline configuration snapshot"
		return out, undo
	}
	session, err := openDeviceSession(dctx, plan.target, changeStepTimeout)
	if err != nil {
		out.Detail = "could not open a verified SSH session to " + name
		return out, undo
	}
	defer session.Close()

	var probe meshPeerProbe
	spec := a.meshApplySpec(dctx, plan, session, channel, meshID, passphrase, &probe)

	status, detail := runStagedApply(spec)
	out.Status = status
	out.Detail = detail
	out.MeshPeers = probe.Peers
	out.FramesSeen = probe.FramesSeen
	out.UnplugReady, detail = meshApplyOutcome(status, probe)
	if status == "applied" && !out.UnplugReady {
		out.Detail = detail
	}
	if status == "applied" {
		if exp := session.run(withTimeout(10*time.Second, settingsExportOperation)); exp.Status == "ok" {
			a.ingestLiveExport(dctx, ingestSourceApply, deviceID, userID, true, exp.Output)
		}
		_, _ = a.captureSnapshot(dctx, deviceID, userID, true)
	}
	return out, undo
}

// applyMeshReprobe copies the re-probe into each node result and returns whether every node is
// ready. A node that was applied before its peer existed carries the "did not come up" text from
// its own probe; once the re-probe sees a peer and frames that text is replaced, so a node never
// reports a failed link while its peer count shows one.
func applyMeshReprobe(results []meshApplyNodeResult, probes map[string]meshPeerProbe, ids []string) bool {
	for i := range results {
		p := probes[results[i].DeviceID]
		results[i].MeshPeers = p.Peers
		results[i].FramesSeen = p.FramesSeen
		ready, detail := meshApplyOutcome("applied", p)
		results[i].UnplugReady = ready
		results[i].Detail = detail
		if ready {
			results[i].Detail = ""
		}
	}
	return meshUnplugReady(probes, ids)
}

const (
	meshReprobeAttempts = 4
	meshReprobeGap      = 5 * time.Second
)

// meshUnplugReady reports whether every node's re-probe saw a peer and frames. A missing probe
// (unreadable node) keeps the unplug prompt off.
func meshUnplugReady(probes map[string]meshPeerProbe, ids []string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		p, ok := probes[id]
		if !ok || p.Peers == 0 || p.FramesSeen == 0 {
			return false
		}
	}
	return true
}

// reprobeMeshNodes reads the mesh peer count on every node once, after all nodes applied. It
// stores the peer count (merged, so the uplink fields are kept) and returns the probes. A node
// that cannot be read is absent, which keeps the unplug prompt off.
func (a *app) reprobeMeshNodes(ctx context.Context, ids []string) map[string]meshPeerProbe {
	out := map[string]meshPeerProbe{}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	// Peering takes a few seconds after the last node applies: read again for a node that
	// has no peer or no frames yet, a few times, before calling the link down.
	for attempt := 0; attempt < meshReprobeAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(meshReprobeGap)
		}
		pending := false
		for _, id := range ids {
			if p, ok := out[id]; ok && p.Peers > 0 && p.FramesSeen > 0 {
				continue
			}
			if probe, ok := a.reprobeMeshNode(rctx, id); ok {
				out[id] = probe
			}
			if p, ok := out[id]; !ok || p.Peers == 0 || p.FramesSeen == 0 {
				pending = true
			}
		}
		if !pending {
			break
		}
	}
	return out
}

func (a *app) reprobeMeshNode(rctx context.Context, id string) (meshPeerProbe, bool) {
	target, err := a.loadDeviceTarget(rctx, id)
	if err != nil {
		return meshPeerProbe{}, false
	}
	session, err := openDeviceSession(rctx, target, changeStepTimeout)
	if err != nil {
		return meshPeerProbe{}, false
	}
	res := session.run(meshPeerProbeOperation)
	session.Close()
	if res.Status != "ok" {
		return meshPeerProbe{}, false
	}
	probe := parseMeshPeerProbe(res.Output)
	a.ingestMeshPeerProbe(rctx, ingestSourceApply, id, probe)
	return probe, true
}

// undoMeshSAEOneDevice restores one earlier node after a later node failed (L12-2). It stages
// the inverse of the mesh apply (old channel, old mesh interface or remove the new one) with
// the normal 60 s rollback, read-back and confirm. The bridge stp option is then restored by
// restoreMeshSTP (a second step, as it rebuilds br-lan).
func (a *app) undoMeshSAEOneDevice(ctx context.Context, u meshNodeUndo, userID string) (string, string) {
	dctx, cancel := context.WithTimeout(ctx, meshUndoTimeout)
	defer cancel()
	target, _, err := readDeviceUCIExport(dctx, a, u.DeviceID)
	if err != nil {
		return "failed", "could not read live settings from " + u.Name
	}
	if _, fail := a.captureSnapshot(dctx, u.DeviceID, userID, false); fail != nil {
		return "failed", "could not take a baseline configuration snapshot"
	}
	session, err := openDeviceSession(dctx, target, changeStepTimeout)
	if err != nil {
		return "failed", "could not open a verified SSH session to " + u.Name
	}
	defer session.Close()
	ops := meshUndoOps(u)
	spec := stagedApplySpec{
		Target:         target,
		Session:        session,
		Grants:         [][]string{{"wireless", "read"}, {"wireless", "write"}},
		Touched:        []string{"wireless"},
		Rollback:       changeRollbackSeconds,
		SessionTimeout: changeRollbackSeconds * 2,
		AppliedDetail:  "The earlier mesh node was restored to its previous configuration.",
		Stage: func(rpcID string) string {
			for _, op := range ops {
				params := map[string]any{"ubus_rpc_session": rpcID, "config": op.Config, "section": op.Section}
				switch op.Kind {
				case "set":
					params["values"] = op.Values
					if res := session.runWrite(opUCISet, params); res.Status != "ok" {
						return "could not restore the old mesh settings"
					}
				case "delete_section":
					if res := session.runWrite(opUCIDelete, params); res.Status != "ok" {
						return "could not remove the new mesh interface"
					}
				case "delete_option":
					params["option"] = op.Option
					if res := session.runWrite(opUCIDelete, params); res.Status != "ok" {
						return "could not restore the old radio channel"
					}
				}
			}
			return ""
		},
		Verify: func(verify *deviceSession, _ time.Time) string {
			vcfg, err := readInsideRollbackWindow(verify)
			if err != nil {
				return "could not read configuration after restoring the mesh"
			}
			for _, op := range ops {
				switch op.Kind {
				case "set":
					for k, v := range op.Values {
						if vcfg[op.Config+"."+op.Section+"."+k] != v {
							return "the old mesh setting did not read back"
						}
					}
				case "delete_section":
					if vcfg[op.Config+"."+op.Section] != "" {
						return "the new mesh interface is still present"
					}
				case "delete_option":
					if vcfg[op.Config+"."+op.Section+"."+op.Option] != "" {
						return "the old radio channel did not read back"
					}
				}
			}
			return ""
		},
	}
	status, detail := runStagedApply(spec)
	if status == "applied" {
		if exp := session.run(withTimeout(10*time.Second, settingsExportOperation)); exp.Status == "ok" {
			a.ingestLiveExport(dctx, ingestSourceApply, u.DeviceID, userID, true, exp.Output)
		}
		_, _ = a.captureSnapshot(dctx, u.DeviceID, userID, true)
	}
	if status == "applied" && u.STPChanged {
		sctx := context.WithoutCancel(ctx)
		if st, d := a.restoreMeshSTP(sctx, u, userID); st != "applied" {
			return st, "the mesh was removed but the bridge spanning-tree setting was not restored: " + d
		}
	}
	return status, detail
}
