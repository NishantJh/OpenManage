package main

import (
	"context"
	"regexp"
	"sort"
	"strings"
)

// pkgRevision matches the packaging revision at the end of a version: apk "-r7", opkg "-7".
var pkgRevision = regexp.MustCompile(`-r?\d+$`)

// wpadUpstream drops the packaging revision. Snapshot (-r7) and stable (-r9) builds of the
// same hostapd release differ only there and speak the same 802.11s/SAE protocol; a different
// upstream release or SSL library is what can break the mesh data path.
func wpadUpstream(ver string) string {
	return pkgRevision.ReplaceAllString(strings.TrimSpace(ver), "")
}

// OB6a: every node that joins a mesh must run the same full wpad-mesh-* flavour and upstream hostapd release; the packaging revision may differ.
// Mixed wpad builds broke the SAE data path in the lab (2026-11-21). This is a read-only check
// over the stored package bucket: no device is contacted and nothing is installed.

type nodePackages struct {
	DeviceID string
	Name     string
	Wpad     string
	Version  string
	Known    bool
}

type meshWpadNode struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Package  string `json:"package,omitempty"` // installed wpad package, for the automatic switch
	State    string `json:"state"`             // ok, basic_or_mini, mixed_build, unknown
	Detail   string `json:"detail"`
	// Clients is the number of Wi-Fi devices connected to this access point at the last stored poll
	// (-1 unknown). The switch restarts Wi-Fi, so the page shows it before the user starts.
	Clients int `json:"clients"`
}

type meshWpadResult struct {
	Ready   bool           `json:"ready"`
	Nodes   []meshWpadNode `json:"nodes"`
	Message string         `json:"message"`
	// Target is the single wpad-mesh-* build all nodes should run. It is always chosen by
	// OpenManage (never asked of the user): the SSL library most nodes already run, ties
	// going to the first entry of tlsLibraries. AutoSwap is true when at least one node
	// must be switched to Target before a mesh can start.
	Target      string `json:"target,omitempty"`
	TargetBuild string `json:"target_build,omitempty"`
	AutoSwap    bool   `json:"auto_swap,omitempty"`
}

// meshWpadFull lists the OpenWrt wpad packages built with 802.11s SAE mesh support.
var meshWpadFull = map[string]bool{
	"wpad-mesh-mbedtls": true,
	"wpad-mesh-wolfssl": true,
	"wpad-mesh-openssl": true,
}

func meshTLSLib(pkg string) string {
	for _, lib := range tlsLibraries {
		if strings.HasSuffix(pkg, "-"+lib) {
			return lib
		}
	}
	return ""
}

func meshTargetFor(pkg string) string {
	if meshWpadFull[pkg] {
		return pkg
	}
	if lib := meshTLSLib(pkg); lib != "" {
		return "wpad-mesh-" + lib
	}
	if pkg == "wpad-mini" || pkg == "wpad" {
		return "wpad-mesh-mbedtls"
	}
	return ""
}

// meshWpadCheck classifies every node in two passes and requires at least two nodes running
// the same wpad-mesh-* flavour and upstream hostapd release (the -rN packaging revision may differ). When nodes disagree on SSL library it
// picks one itself (majority, then tlsLibraries order): simple users are never asked.
func meshWpadCheck(nodes []nodePackages) meshWpadResult {
	out := meshWpadResult{Nodes: []meshWpadNode{}}
	if len(nodes) == 0 {
		out.Message = "Add the devices that will join the mesh first."
		return out
	}

	// Pass 1: inspect all nodes to choose a reference full mesh build (majority, tie-broken
	// by first occurrence) and detect SSL library disagreements.
	type buildKey struct{ pkg, ver string }
	fullCounts := map[buildKey]int{}
	var fullOrder []buildKey
	tlsSeen := map[string]int{}
	var nonMeshTargets []string

	for _, n := range nodes {
		pkg := strings.TrimSpace(n.Wpad)
		ver := strings.TrimSpace(n.Version)
		if !n.Known || pkg == "" || ver == "" {
			continue
		}
		if lib := meshTLSLib(pkg); lib != "" {
			tlsSeen[lib]++
		}
		if meshWpadFull[pkg] {
			k := buildKey{pkg: pkg, ver: wpadUpstream(ver)}
			if fullCounts[k] == 0 {
				fullOrder = append(fullOrder, k)
			}
			fullCounts[k]++
		} else if t := meshTargetFor(pkg); t != "" {
			nonMeshTargets = append(nonMeshTargets, t)
		}
	}

	reference, referenceVersion := "", ""
	bestCount := 0
	for _, k := range fullOrder {
		if fullCounts[k] > bestCount {
			bestCount = fullCounts[k]
			reference, referenceVersion = k.pkg, k.ver
		}
	}

	if len(tlsSeen) > 1 {
		bestLib, bestN := "", 0
		for _, lib := range tlsLibraries {
			if tlsSeen[lib] > bestN {
				bestLib, bestN = lib, tlsSeen[lib]
			}
		}
		out.Target = "wpad-mesh-" + bestLib
		reference, referenceVersion = "", ""
		for _, fk := range fullOrder {
			if fk.pkg == out.Target {
				reference, referenceVersion = fk.pkg, fk.ver
				out.TargetBuild = fk.ver
				break
			}
		}
	} else if reference != "" {
		out.Target = reference
		out.TargetBuild = referenceVersion
	} else if len(nonMeshTargets) > 0 {
		out.Target = nonMeshTargets[0]
	}

	// Pass 2: classify every node against the resolved reference.
	allUnknown := true
	for _, n := range nodes {
		pkg := strings.TrimSpace(n.Wpad)
		ver := strings.TrimSpace(n.Version)
		node := meshWpadNode{DeviceID: n.DeviceID, Name: n.Name, Package: pkg, Clients: -1}
		switch {
		case !n.Known || pkg == "":
			node.State = "unknown"
			node.Detail = "the stored packages do not name a Wi-Fi package yet; refresh this device"
		case ver == "":
			node.State = "unknown"
			node.Detail = "the stored package version is missing; refresh this device"
		case !meshWpadFull[pkg]:
			allUnknown = false
			node.State = "basic_or_mini"
			node.Detail = pkg + " " + ver + " is not a full mesh build"
		default:
			allUnknown = false
			if pkg == reference && wpadUpstream(ver) == referenceVersion {
				node.State = "ok"
				node.Detail = pkg + " " + ver
			} else {
				node.State = "mixed_build"
				node.Detail = pkg + " " + ver + ", others run " + reference + " " + referenceVersion + "; update this device's firmware to match"
			}
		}
		out.Nodes = append(out.Nodes, node)
	}

	if len(nodes) < 2 {
		out.Ready = false
		out.Message = "A mesh needs at least two devices with Wi-Fi radios."
		return out
	}

	out.Ready = true
	for _, n := range out.Nodes {
		if n.State != "ok" {
			out.Ready = false
			break
		}
	}
	if out.Ready {
		out.Message = "All mesh nodes run " + reference + " " + referenceVersion + "."
		return out
	}

	lead := "Every mesh access point must run the same full mesh Wi-Fi package."
	if len(nodes) == 2 {
		lead = "Both access points must run the same full mesh Wi-Fi package."
	}
	if allUnknown {
		out.Message = lead + " Refresh each device to read its installed packages first."
		return out
	}

	var parts []string
	for _, n := range nodes {
		pkg := strings.TrimSpace(n.Wpad)
		ver := strings.TrimSpace(n.Version)
		if !n.Known || pkg == "" || ver == "" {
			parts = append(parts, n.Name+" has unknown packages")
		} else {
			parts = append(parts, n.Name+" has "+pkg+" "+ver)
		}
	}
	// Only a different package name is a swap; a version mismatch of the same package is not.
	// A node whose packages are not read yet is never swapped.
	anyUnknown, anyDiffers := false, false
	for i, n := range out.Nodes {
		if n.State == "unknown" {
			anyUnknown = true
		} else if out.Target != "" && strings.TrimSpace(nodes[i].Wpad) != out.Target {
			anyDiffers = true
		}
	}
	out.AutoSwap = anyDiffers && !anyUnknown
	if out.AutoSwap {
		// Inform only: nothing to choose. OpenManage picked the build itself.
		out.Message = "The Wi-Fi software on " + strings.Join(swapNames(out.Nodes, nodes, out.Target), ", ") + " must change to " + out.Target + " before the mesh starts."
		return out
	}
	out.Message = lead + " " + strings.Join(parts, "; ") + "."
	for _, n := range out.Nodes {
		if n.State == "mixed_build" {
			out.Message += " Wi-Fi package builds that differ only in the -rN revision are fine; a different release needs a firmware update on that device first."
			break
		}
	}
	return out
}

// meshNodes reads every access point's stored wpad package in one query. A node with zero or
// multiple stored wpad packages is marked unknown, never assumed fine.
func (a *app) meshNodes(ctx context.Context) ([]nodePackages, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name FROM devices d
		WHERE `+meshCapableSQL+` ORDER BY d.name, d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var nodes []nodePackages
	var ids []string
	for rows.Next() {
		var n nodePackages
		if err := rows.Scan(&n.DeviceID, &n.Name); err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
		ids = append(ids, n.DeviceID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nodes, nil
	}

	pkgRows, err := a.db.Query(ctx, `SELECT device_id::text, key, COALESCE(fields->>'version', '')
		FROM device_records
		WHERE device_id = ANY($1::uuid[]) AND category = 'device' AND entity = 'package'
			AND (key = 'wpad' OR key LIKE 'wpad-%')
		ORDER BY device_id, key`, ids)
	if err != nil {
		return nil, err
	}
	defer pkgRows.Close()

	type pkgHit struct{ key, ver string }
	byDevice := map[string][]pkgHit{}
	for pkgRows.Next() {
		var devID, key, ver string
		if err := pkgRows.Scan(&devID, &key, &ver); err != nil {
			return nil, err
		}
		byDevice[devID] = append(byDevice[devID], pkgHit{key: key, ver: strings.TrimSpace(ver)})
	}
	if err := pkgRows.Err(); err != nil {
		return nil, err
	}

	for i := range nodes {
		hits := byDevice[nodes[i].DeviceID]
		if len(hits) == 1 && hits[0].ver != "" {
			nodes[i].Wpad = hits[0].key
			nodes[i].Version = hits[0].ver
			nodes[i].Known = true
		}
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Name == nodes[j].Name {
			return nodes[i].DeviceID < nodes[j].DeviceID
		}
		return nodes[i].Name < nodes[j].Name
	})
	return nodes, nil
}

// meshBlockReason returns the plain reason a mesh apply must wait, or "" when ready.
func meshBlockReason(r meshWpadResult) string {
	if r.Ready {
		return ""
	}
	msg := strings.TrimSpace(r.Message)
	if msg == "" {
		msg = "mesh nodes do not all run the same full mesh Wi-Fi package"
	}
	return msg
}

// swapNames lists the nodes whose package differs from target, for plain messages.
func swapNames(classified []meshWpadNode, nodes []nodePackages, target string) []string {
	var names []string
	for i, n := range classified {
		if n.State != "unknown" && strings.TrimSpace(nodes[i].Wpad) != target {
			names = append(names, n.Name)
		}
	}
	return names
}

// fillWpadClients adds the stored connected-client count to each node. Read only; a failed read
// leaves -1 (unknown).
func (a *app) fillWpadClients(ctx context.Context, w *meshWpadResult) {
	for i := range w.Nodes {
		var n int
		if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM wifi_client_state WHERE device_id=$1 AND connected`, w.Nodes[i].DeviceID).Scan(&n); err == nil {
			w.Nodes[i].Clients = n
		}
	}
}

func (a *app) wpadWithClients(ctx context.Context, nodes []nodePackages) meshWpadResult {
	w := meshWpadCheck(nodes)
	a.fillWpadClients(ctx, &w)
	return w
}
