package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

var errBadMeshGroup = errors.New("invalid mesh group")

// Mesh groups for the Add device wizard (docs/one-button-setup.md section 12, MJ1). A group is
// a named set of APs that act as one Wi-Fi network. The wizard records the choice only; it
// never writes a Wi-Fi setting. The plan hands off to the existing AP setup, roaming profile
// and Link by Wi-Fi flows, each with its own preview, ticks and rollback.
//
// The routes are registered only while meshJoinUnlocked is true (wifi_link_gate.go). The read
// derives groups from the store (applied roaming runs and stored mesh backhaul links) and never
// writes; only the commit writes the group rows and one audit event.

const (
	meshGroupDefaultName = "Home Wi-Fi"
	meshGroupMaxNameLen  = 64
	meshGroupBodyLimit   = 16 * 1024
)

type meshGroupMemberView struct {
	DeviceID       string         `json:"device_id"`
	DeviceName     string         `json:"device_name"`
	Backhaul       string         `json:"backhaul"` // wired, wifi
	ParentDeviceID string         `json:"parent_device_id,omitempty"`
	Status         string         `json:"status"` // pending, ready
	LinkHealth     meshLinkHealth `json:"link_health"`
}

type meshGroupView struct {
	ID         string                `json:"id"` // stored:<id> or derived:<hash>
	Name       string                `json:"name"`
	Derived    bool                  `json:"derived"`
	Members    []meshGroupMemberView `json:"members"`
	LinkHealth meshLinkHealth        `json:"link_health"`
}

type meshGroupList struct {
	Groups      []meshGroupView `json:"groups"`
	CanStartNew bool            `json:"can_start_new"`
	DefaultName string          `json:"default_name"`
	// NodeIDs lists every device that can be a mesh node (access point, or router with radios).
	NodeIDs []string `json:"node_ids"`
}

type meshGroupPlanRequest struct {
	DeviceID        string `json:"device_id"`
	Mode            string `json:"mode"` // join, new
	GroupID         string `json:"group_id,omitempty"`
	PartnerDeviceID string `json:"partner_device_id,omitempty"`
	Backhaul        string `json:"backhaul"` // wired, wifi
	Name            string `json:"name,omitempty"`
}

type meshGroupStep struct {
	Step         string `json:"step"` // ap_setup, roaming_profile, link_by_wifi
	Label        string `json:"label"`
	PreviewRoute string `json:"preview_route"`
	Detail       string `json:"detail"`
}

type meshGroupPlan struct {
	DeviceID        string          `json:"device_id"`
	Mode            string          `json:"mode"`
	GroupID         string          `json:"group_id,omitempty"`
	GroupName       string          `json:"group_name"`
	Backhaul        string          `json:"backhaul"`
	PartnerDeviceID string          `json:"partner_device_id,omitempty"`
	Steps           []meshGroupStep `json:"steps"`
	Blockers        []string        `json:"blockers"`
	Warnings        []string        `json:"warnings"`
	Ready           bool            `json:"ready"`
}

type meshGroupCommitRequest struct {
	meshGroupPlan
	Ack bool `json:"ack"`
}

type meshGroupCommitResponse struct {
	GroupID   int64                 `json:"group_id"`
	GroupName string                `json:"group_name"`
	Members   []meshGroupMemberView `json:"members"`
	Steps     []meshGroupStep       `json:"steps"`
	Pending   bool                  `json:"pending"`
}

// meshGroupAP is the stored fact the plan needs about one access point.
type meshGroupAP struct {
	DeviceID  string
	Name      string
	Has5G     bool
	Channel5G string
	Channel2G string
}

// meshGroupPlanInput is everything the pure plan builder needs. The handler fills it from the
// store; tests fill it directly.
type meshGroupPlanInput struct {
	DeviceID          string
	Mode              string
	GroupID           string
	GroupName         string
	Backhaul          string
	PartnerDeviceID   string
	Members           []meshGroupMemberView
	APs               map[string]meshGroupAP
	Wpad              meshWpadResult
	Signal5G          *int
	Signal2G          *int
	HasOtherAP        bool
	PartnerKnown      bool
	DeviceConfigKnown bool
	WifiLinkUnlocked  bool
}

func validMeshGroupName(name string) bool {
	if len(name) < 1 || len(name) > meshGroupMaxNameLen {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func meshGroupSteps(backhaul string) []meshGroupStep {
	steps := []meshGroupStep{
		{Step: "ap_setup", Label: "Set up this access point",
			PreviewRoute: "POST /api/devices/{id}/setup-plan",
			Detail:       "Copy the network, address and Wi-Fi settings from the other access points."},
		{Step: "roaming_profile", Label: "Turn on fast roaming",
			PreviewRoute: "POST /api/wifi/roaming-profile/preview",
			Detail:       "One shared Wi-Fi profile with 802.11r, 802.11k and 802.11v where the device supports it."},
	}
	if backhaul == "wifi" {
		steps = append(steps, meshGroupStep{Step: "link_by_wifi", Label: "Link by Wi-Fi",
			PreviewRoute: "POST /api/network/mesh/preview",
			Detail:       "Add the 802.11s link with WPA3 SAE, then unplug the cable after the link is tested."})
	}
	return steps
}

// buildMeshGroupPlan is the pure plan builder. It never reads a device and never writes.
func buildMeshGroupPlan(in meshGroupPlanInput) meshGroupPlan {
	out := meshGroupPlan{
		DeviceID: in.DeviceID, Mode: in.Mode, GroupID: in.GroupID, GroupName: in.GroupName,
		Backhaul: in.Backhaul, PartnerDeviceID: in.PartnerDeviceID,
		Steps: []meshGroupStep{}, Blockers: []string{}, Warnings: []string{},
	}
	if out.GroupName == "" {
		out.GroupName = meshGroupDefaultName
	}
	if !validMeshGroupName(out.GroupName) {
		out.Blockers = append(out.Blockers, "The mesh group name must be 1 to 64 characters without control characters.")
	}
	switch in.Mode {
	case "join":
		if in.GroupID == "" {
			out.Blockers = append(out.Blockers, "Pick the mesh group to join.")
		}
	case "new":
		switch {
		case !in.HasOtherAP:
			out.Blockers = append(out.Blockers, "A mesh needs two access points. Add another access point first.")
		case in.PartnerDeviceID == "":
			out.Blockers = append(out.Blockers, "Pick the first access point for the new mesh.")
		case in.PartnerDeviceID == in.DeviceID:
			out.Blockers = append(out.Blockers, "Pick a different access point as the first member.")
		case !in.PartnerKnown:
			out.Blockers = append(out.Blockers, "Pick an access point that OpenManage already manages.")
		}
	default:
		out.Blockers = append(out.Blockers, "Choose join or new.")
	}
	switch in.Backhaul {
	case "wired":
		out.Steps = meshGroupSteps("wired")
	case "wifi":
		out.Steps = meshGroupSteps("wifi")
		if !in.DeviceConfigKnown {
			out.Blockers = append(out.Blockers, "Refresh this access point so OpenManage has its stored configuration.")
		}
		if !in.Wpad.Ready {
			msg := strings.TrimSpace(in.Wpad.Message)
			if msg == "" {
				msg = "Every member needs the same full wpad-mesh package before a Wi-Fi link can be set up."
			}
			out.Blockers = append(out.Blockers, msg)
		}
		if !in.WifiLinkUnlocked {
			out.Warnings = append(out.Warnings, "Link by Wi-Fi is not available yet; the group is saved and the Wi-Fi step waits for the lab.")
		}
		ap := in.APs[in.DeviceID]
		if ap.Has5G {
			if in.Signal5G != nil && *in.Signal5G < meshSignalMinDBm {
				out.Blockers = append(out.Blockers, "The 5 GHz signal to the other access point is too weak ("+
					strconv.Itoa(*in.Signal5G)+" dBm; need at least -75 dBm). Use a cable or move it closer.")
			}
		} else {
			if in.Signal2G != nil && *in.Signal2G < meshSignalMinDBm {
				out.Blockers = append(out.Blockers, "This access point has no 5 GHz radio and the 2.4 GHz signal is too weak ("+
					strconv.Itoa(*in.Signal2G)+" dBm; need at least -75 dBm). Use a cable or move it closer.")
			} else {
				out.Warnings = append(out.Warnings, "This access point has no 5 GHz radio; the link will use 2.4 GHz, which is slower.")
			}
		}
		if meshGroupHopDepth(in.Members, in.PartnerDeviceID) >= 1 {
			out.Warnings = append(out.Warnings, "This adds a second Wi-Fi hop; speed behind this access point is halved again. Use a cable if you can.")
		}
		if meshGroupChannelSpread(in.Members, in.APs, in.DeviceID, in.PartnerDeviceID) {
			out.Warnings = append(out.Warnings, "A Wi-Fi mesh uses one shared 5 GHz channel; the current channel spread will be undone.")
		}
	default:
		out.Blockers = append(out.Blockers, "Choose wired or Wi-Fi backhaul.")
	}
	out.Ready = len(out.Blockers) == 0
	return out
}

// meshGroupHopDepth counts the wireless links above parentID. One means the parent is itself a
// wireless member, so the new link is the second hop.
func meshGroupHopDepth(members []meshGroupMemberView, parentID string) int {
	byID := map[string]meshGroupMemberView{}
	for _, m := range members {
		byID[m.DeviceID] = m
	}
	depth := 0
	cur := parentID
	seen := map[string]bool{}
	for cur != "" && !seen[cur] {
		seen[cur] = true
		m, ok := byID[cur]
		if !ok || m.Backhaul != "wifi" {
			break
		}
		depth++
		cur = m.ParentDeviceID
	}
	return depth
}

// meshGroupChannelSpread reports whether the members use more than one 5 GHz channel.
func meshGroupChannelSpread(members []meshGroupMemberView, aps map[string]meshGroupAP, deviceID, partnerID string) bool {
	channels := map[string]bool{}
	add := func(id string) {
		if ap, ok := aps[id]; ok && ap.Has5G && ap.Channel5G != "" {
			channels[ap.Channel5G] = true
		}
	}
	for _, m := range members {
		add(m.DeviceID)
	}
	add(deviceID)
	add(partnerID)
	return len(channels) > 1
}

// derivedMeshGroupID is a stable id for a group derived from the store. It is not a secret and
// is never written.
func derivedMeshGroupID(ids []string) string {
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, ",")))
	return "derived:" + hex.EncodeToString(sum[:8])
}

func meshGroupMemberIDs(members []meshGroupMemberView) []string {
	out := make([]string, 0, len(members))
	for _, m := range members {
		out = append(out, m.DeviceID)
	}
	return out
}

func meshGroupContains(ids []string, id string) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// meshGroupSubset reports whether ids is a subset of one of the groups.
func meshGroupSubset(ids []string, groups []meshGroupView) bool {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	for _, g := range groups {
		if len(g.Members) < len(ids) {
			continue
		}
		all := true
		for _, m := range g.Members {
			if !set[m.DeviceID] {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// loadStoredMeshGroups reads the typed rows. It never writes.
func (a *app) loadStoredMeshGroups(ctx context.Context) ([]meshGroupView, error) {
	rows, err := a.db.Query(ctx, `SELECT g.id, g.name, m.device_id::text, d.name, m.backhaul,
		COALESCE(m.parent_device_id::text, ''), m.status
		FROM mesh_groups g
		JOIN mesh_group_members m ON m.group_id = g.id
		JOIN devices d ON d.id = m.device_id
		ORDER BY g.id, d.name, m.device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[int64]*meshGroupView{}
	var order []int64
	for rows.Next() {
		var gid int64
		var gname, deviceID, deviceName, backhaul, parent, status string
		if err := rows.Scan(&gid, &gname, &deviceID, &deviceName, &backhaul, &parent, &status); err != nil {
			return nil, err
		}
		g := byID[gid]
		if g == nil {
			g = &meshGroupView{ID: "stored:" + strconv.FormatInt(gid, 10), Name: gname, Members: []meshGroupMemberView{}}
			byID[gid] = g
			order = append(order, gid)
		}
		g.Members = append(g.Members, meshGroupMemberView{DeviceID: deviceID, DeviceName: deviceName,
			Backhaul: backhaul, ParentDeviceID: parent, Status: status})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]meshGroupView, 0, len(order))
	for _, gid := range order {
		g := byID[gid]
		g.LinkHealth = a.meshGroupLinkHealth(ctx, g.Members)
		out = append(out, *g)
	}
	return out, nil
}

// meshGroupLinkHealth reads the stored mesh peer count and signal for the members. It is the
// same link_health the existing mesh card uses; nothing is read from a device.
func (a *app) meshGroupLinkHealth(ctx context.Context, members []meshGroupMemberView) meshLinkHealth {
	if len(members) == 0 {
		return meshLinkHealthFor(nil, nil)
	}
	ids := meshGroupMemberIDs(members)
	peers := map[string]int{}
	rows, err := a.db.Query(ctx, `SELECT device_id::text, COALESCE((fields->>'mesh_peers')::int, 0)
		FROM device_records WHERE device_id = ANY($1::uuid[]) AND category='wifi' AND entity=$2`, ids, entityMeshUplink)
	if err == nil {
		for rows.Next() {
			var id string
			var n int
			if rows.Scan(&id, &n) == nil {
				peers[id] = n
			}
		}
		if rows.Err() != nil {
			clear(peers)
		}
		rows.Close()
	}
	nodes := make([]meshNodeView, 0, len(members))
	for _, m := range members {
		nodes = append(nodes, meshNodeView{MeshPeers: peers[m.DeviceID]})
	}
	var sig int
	var minSignal *int
	if err := a.db.QueryRow(ctx, `SELECT MIN((fields->>'signal')::int) FROM device_records
		WHERE device_id = ANY($1::uuid[]) AND category='wifi' AND entity IN ($2,$3)
		  AND (fields->>'signal') ~ '^-[0-9]+$'`, ids, entityNeighbourAP, entityChanSurvey).Scan(&sig); err == nil && sig < 0 {
		minSignal = &sig
	}
	return meshLinkHealthFor(nodes, minSignal)
}

// loadMeshBackhaulLinks reads the stored wireless backhaul rows (network_links medium
// wifi_backhaul). The handoff calls this the mesh evidence; the store uses the medium word.
func (a *app) loadMeshBackhaulLinks(ctx context.Context) (map[string]string, error) {
	rows, err := a.db.Query(ctx, `SELECT child_id, parent_id FROM network_links
		WHERE child_kind='device' AND parent_kind='device' AND medium='wifi_backhaul'
		  AND state IN ('confirmed','inferred')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var child, parent string
		if err := rows.Scan(&child, &parent); err == nil && child != "" && parent != "" {
			out[child] = parent
		}
	}
	return out, rows.Err()
}

// meshLinkComponents turns the parent map into connected device sets.
func meshLinkComponents(links map[string]string) [][]string {
	adj := map[string][]string{}
	for child, parent := range links {
		adj[child] = append(adj[child], parent)
		adj[parent] = append(adj[parent], child)
	}
	seen := map[string]bool{}
	var out [][]string
	for id := range adj {
		if seen[id] {
			continue
		}
		var comp []string
		queue := []string{id}
		seen[id] = true
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			comp = append(comp, cur)
			for _, next := range adj[cur] {
				if !seen[next] {
					seen[next] = true
					queue = append(queue, next)
				}
			}
		}
		sort.Strings(comp)
		out = append(out, comp)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return strings.Join(out[i], ",") < strings.Join(out[j], ",")
	})
	return out
}

// meshGroupDeviceNames reads the display names for a set of device ids.
func (a *app) meshGroupDeviceNames(ctx context.Context, ids []string) map[string]string {
	out := map[string]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if rows.Scan(&id, &name) == nil {
			out[id] = name
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

// meshCapableSQL matches devices that can be a mesh node: an access point, or a router that
// reports at least one Wi-Fi radio. A router with no radio cannot take part. Table alias d.
const meshCapableSQL = `(d.role IN ('ap','access_point') OR (d.role = 'router' AND EXISTS (
	SELECT 1 FROM device_records r WHERE r.device_id = d.id AND r.category = 'wifi' AND r.entity = 'radio')))`

// withoutRouters drops routers that report no Wi-Fi radio. A router with radios is a valid
// mesh node; one without radios must not be listed as a member.
func (a *app) withoutRouters(ctx context.Context, ids []string) []string {
	if len(ids) == 0 {
		return ids
	}
	rows, err := a.db.Query(ctx, `SELECT d.id::text FROM devices d WHERE d.id = ANY($1::uuid[]) AND d.role = 'router' AND NOT EXISTS (
		SELECT 1 FROM device_records r WHERE r.device_id = d.id AND r.category = 'wifi' AND r.entity = 'radio')`, ids)
	if err != nil {
		return ids
	}
	defer rows.Close()
	routers := map[string]bool{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			routers[id] = true
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return filterMeshIDs(ids, routers)
}

func filterMeshIDs(ids []string, drop map[string]bool) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !drop[id] {
			out = append(out, id)
		}
	}
	return out
}

// meshGroupMembersFromLinks builds member rows for a derived group. A member with a stored
// wireless backhaul is wifi with its parent; every other member is wired.
func (a *app) meshGroupMembersFromLinks(ctx context.Context, ids []string, names map[string]string) []meshGroupMemberView {
	links, _ := a.loadMeshBackhaulLinks(ctx)
	out := make([]meshGroupMemberView, 0, len(ids))
	for _, id := range ids {
		m := meshGroupMemberView{DeviceID: id, DeviceName: names[id], Backhaul: "wired", Status: "ready"}
		if parent := links[id]; parent != "" {
			m.Backhaul = "wifi"
			m.ParentDeviceID = parent
		}
		out = append(out, m)
	}
	return out
}

// deriveMeshGroups reads applied roaming runs and stored wireless backhaul links. It never
// writes: the first run shows the groups the store already implies.
func (a *app) deriveMeshGroups(ctx context.Context) ([]meshGroupView, error) {
	var out []meshGroupView
	seenSSID := map[string]bool{}
	rows, err := a.db.Query(ctx, `SELECT ssid, entries FROM roaming_profile_runs
		WHERE kind='apply' AND status IN ('applied','partial') ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ssid string
		var raw []byte
		if err := rows.Scan(&ssid, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		if seenSSID[ssid] {
			continue
		}
		seenSSID[ssid] = true
		var entries []roamingEntry
		if json.Unmarshal(raw, &entries) != nil {
			continue
		}
		names := map[string]string{}
		var ids []string
		for _, e := range entries {
			if e.DeviceID != "" && !meshGroupContains(ids, e.DeviceID) {
				ids = append(ids, e.DeviceID)
				names[e.DeviceID] = e.DeviceName
			}
		}
		ids = a.withoutRouters(ctx, ids)
		if len(ids) < 2 {
			continue
		}
		for id, name := range a.meshGroupDeviceNames(ctx, ids) {
			if names[id] == "" {
				names[id] = name
			}
		}
		out = append(out, meshGroupView{ID: derivedMeshGroupID(ids), Name: ssid, Derived: true,
			Members: a.meshGroupMembersFromLinks(ctx, ids, names)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	links, err := a.loadMeshBackhaulLinks(ctx)
	if err != nil {
		return nil, err
	}
	for _, comp := range meshLinkComponents(links) {
		comp = a.withoutRouters(ctx, comp)
		if len(comp) < 2 || meshGroupSubset(comp, out) {
			continue
		}
		names := a.meshGroupDeviceNames(ctx, comp)
		out = append(out, meshGroupView{ID: derivedMeshGroupID(comp), Name: "Wi-Fi link", Derived: true,
			Members: a.meshGroupMembersFromLinks(ctx, comp, names)})
	}
	for i := range out {
		out[i].LinkHealth = a.meshGroupLinkHealth(ctx, out[i].Members)
	}
	return out, nil
}

// loadMeshGroups returns stored groups first, then derived groups that are not already covered.
func (a *app) loadMeshGroups(ctx context.Context) (meshGroupList, error) {
	stored, err := a.loadStoredMeshGroups(ctx)
	if err != nil {
		return meshGroupList{}, err
	}
	derived, err := a.deriveMeshGroups(ctx)
	if err != nil {
		return meshGroupList{}, err
	}
	groups := append([]meshGroupView{}, stored...)
	for _, d := range derived {
		if meshGroupSubset(meshGroupMemberIDs(d.Members), stored) {
			continue
		}
		groups = append(groups, d)
	}
	nodes, err := a.meshNodes(ctx)
	if err != nil {
		return meshGroupList{}, err
	}
	nodeIDs := make([]string, 0, len(nodes))
	for _, n := range nodes {
		nodeIDs = append(nodeIDs, n.DeviceID)
	}
	return meshGroupList{Groups: groups, CanStartNew: len(nodes) >= 2, DefaultName: meshGroupDefaultName, NodeIDs: nodeIDs}, nil
}

// meshGroupSignal reads the stored signal to neighbours on one band. nil means unreadable.
func (a *app) meshGroupSignal(ctx context.Context, deviceID, band string) *int {
	q := `SELECT MIN((fields->>'signal')::int) FROM device_records
		WHERE device_id=$1 AND category='wifi' AND entity=$2
		  AND (fields->>'signal') ~ '^-[0-9]+$'`
	switch band {
	case "5g":
		q += ` AND (fields->>'channel') ~ '^[0-9]+$' AND (fields->>'channel')::int BETWEEN 36 AND 165`
	case "2g":
		q += ` AND (fields->>'channel') ~ '^[0-9]+$' AND (fields->>'channel')::int BETWEEN 1 AND 14`
	}
	var sig int
	if err := a.db.QueryRow(ctx, q, deviceID, entityNeighbourAP).Scan(&sig); err == nil && sig < 0 {
		return &sig
	}
	return nil
}

// meshGroupPlanFor loads the store facts and builds the plan. It writes nothing.
func (a *app) meshGroupPlanFor(ctx context.Context, req meshGroupPlanRequest) (meshGroupPlan, error) {
	deviceID := strings.ToLower(strings.TrimSpace(req.DeviceID))
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	backhaul := strings.ToLower(strings.TrimSpace(req.Backhaul))
	if !validUUID(deviceID) {
		return meshGroupPlan{}, errBadMeshGroup
	}
	var role string
	var capable bool
	if err := a.db.QueryRow(ctx, `SELECT d.role, `+meshCapableSQL+` FROM devices d WHERE d.id=$1`, deviceID).Scan(&role, &capable); err != nil {
		if err == pgx.ErrNoRows {
			return meshGroupPlan{}, errBadMeshGroup
		}
		return meshGroupPlan{}, err
	}
	if !capable {
		return meshGroupPlan{DeviceID: deviceID, Mode: mode, Backhaul: backhaul,
			Steps: []meshGroupStep{}, Blockers: []string{"Only access points, or routers with Wi-Fi radios, can join a mesh."}, Warnings: []string{}}, nil
	}
	nodes, err := a.meshNodes(ctx)
	if err != nil {
		return meshGroupPlan{}, err
	}
	aps := map[string]meshGroupAP{}
	deviceConfigKnown := false
	for _, n := range nodes {
		ap := meshGroupAP{DeviceID: n.DeviceID, Name: n.Name}
		if sc, ok, err := a.stateConfigOf(ctx, n.DeviceID); err == nil && ok {
			if n.DeviceID == deviceID {
				deviceConfigKnown = true
			}
			if radio, ch := firstRadioOfBand(sc.Cfg, "5g"); radio != "" {
				ap.Has5G = true
				ap.Channel5G = ch
			}
			if _, ch := firstRadioOfBand(sc.Cfg, "2g"); ch != "" {
				ap.Channel2G = ch
			}
		}
		aps[n.DeviceID] = ap
	}
	var members []meshGroupMemberView
	groupID := strings.TrimSpace(req.GroupID)
	groupName := strings.TrimSpace(req.Name)
	if mode == "join" {
		list, err := a.loadMeshGroups(ctx)
		if err != nil {
			return meshGroupPlan{}, err
		}
		for _, g := range list.Groups {
			if g.ID == groupID {
				members = g.Members
				if groupName == "" {
					groupName = g.Name
				}
				break
			}
		}
		if members == nil {
			groupID = ""
		}
	}
	partnerID := strings.ToLower(strings.TrimSpace(req.PartnerDeviceID))
	if mode == "join" && backhaul != "wifi" {
		partnerID = ""
	}
	if mode == "join" && backhaul == "wifi" {
		memberIDs := meshGroupMemberIDs(members)
		if partnerID != "" && !meshGroupContains(memberIDs, partnerID) {
			partnerID = ""
		}
		if partnerID == "" {
			for _, m := range members {
				if m.Backhaul == "wired" {
					partnerID = m.DeviceID
					break
				}
			}
		}
		if partnerID == "" && len(members) > 0 {
			partnerID = members[0].DeviceID
		}
	}
	if mode == "new" && partnerID != "" {
		members = []meshGroupMemberView{{DeviceID: partnerID, DeviceName: aps[partnerID].Name, Backhaul: "wired", Status: "ready"}}
	}
	memberIDs := []string{deviceID}
	for _, m := range members {
		if !meshGroupContains(memberIDs, m.DeviceID) {
			memberIDs = append(memberIDs, m.DeviceID)
		}
	}
	if partnerID != "" && !meshGroupContains(memberIDs, partnerID) {
		memberIDs = append(memberIDs, partnerID)
	}
	nodeSet := make([]nodePackages, 0, len(memberIDs))
	for _, n := range nodes {
		if meshGroupContains(memberIDs, n.DeviceID) {
			nodeSet = append(nodeSet, n)
		}
	}
	in := meshGroupPlanInput{
		DeviceID: deviceID, Mode: mode, GroupID: groupID, GroupName: groupName,
		Backhaul: backhaul, PartnerDeviceID: partnerID, Members: members, APs: aps,
		Wpad: a.wpadWithClients(ctx, nodeSet), Signal5G: a.meshGroupSignal(ctx, deviceID, "5g"),
		Signal2G: a.meshGroupSignal(ctx, deviceID, "2g"), HasOtherAP: len(nodes) >= 2,
		PartnerKnown: aps[partnerID].DeviceID != "", DeviceConfigKnown: deviceConfigKnown,
		WifiLinkUnlocked: wifiLinkUnlocked,
	}
	return buildMeshGroupPlan(in), nil
}

func (a *app) listMeshGroups(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_mesh_groups") {
		return
	}
	list, err := a.loadMeshGroups(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read mesh groups")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *app) planMeshGroup(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "plan_mesh_group") {
		return
	}
	var req meshGroupPlanRequest
	if err := decodeJSONBody(w, r, meshGroupBodyLimit, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid mesh group plan request")
		return
	}
	plan, err := a.meshGroupPlanFor(r.Context(), req)
	if err != nil {
		if err == errBadMeshGroup {
			writeError(w, http.StatusBadRequest, "invalid device or mesh group")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not build the mesh group plan")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (a *app) commitMeshGroup(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "commit_mesh_group") {
		return
	}
	var req meshGroupCommitRequest
	if err := decodeJSONBody(w, r, meshGroupBodyLimit, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid mesh group commit request")
		return
	}
	if !req.Ack {
		writeError(w, http.StatusBadRequest, "acknowledge the plan before saving the mesh group")
		return
	}
	planReq := meshGroupPlanRequest{DeviceID: req.DeviceID, Mode: req.Mode, GroupID: req.GroupID,
		PartnerDeviceID: req.PartnerDeviceID, Backhaul: req.Backhaul, Name: req.GroupName}
	plan, err := a.meshGroupPlanFor(r.Context(), planReq)
	if err != nil {
		if err == errBadMeshGroup {
			writeError(w, http.StatusBadRequest, "invalid device or mesh group")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not build the mesh group plan")
		return
	}
	if !plan.Ready {
		writeError(w, http.StatusConflict, plan.Blockers[0])
		return
	}
	userID := r.Context().Value(userContextKey).(authUser).ID
	out, err := a.saveMeshGroup(r.Context(), userID, plan)
	if err != nil {
		if err == errBadMeshGroup {
			writeError(w, http.StatusConflict, "the mesh group changed; refresh and try again")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not save the mesh group")
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// saveMeshGroup writes the group rows and one audit event. It never writes a Wi-Fi setting.
func (a *app) saveMeshGroup(ctx context.Context, userID string, plan meshGroupPlan) (meshGroupCommitResponse, error) {
	var derivedMembers []meshGroupMemberView
	if strings.HasPrefix(plan.GroupID, "derived:") {
		list, err := a.loadMeshGroups(ctx)
		if err != nil {
			return meshGroupCommitResponse{}, err
		}
		for _, g := range list.Groups {
			if g.ID == plan.GroupID {
				derivedMembers = g.Members
				break
			}
		}
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return meshGroupCommitResponse{}, err
	}
	defer tx.Rollback(ctx)
	var groupID int64
	var groupName string
	if strings.HasPrefix(plan.GroupID, "stored:") {
		id, err := strconv.ParseInt(strings.TrimPrefix(plan.GroupID, "stored:"), 10, 64)
		if err != nil {
			return meshGroupCommitResponse{}, errBadMeshGroup
		}
		if err := tx.QueryRow(ctx, `SELECT id, name FROM mesh_groups WHERE id=$1`, id).Scan(&groupID, &groupName); err != nil {
			return meshGroupCommitResponse{}, errBadMeshGroup
		}
	} else {
		groupName = strings.TrimSpace(plan.GroupName)
		if groupName == "" {
			groupName = meshGroupDefaultName
		}
		if !validMeshGroupName(groupName) {
			return meshGroupCommitResponse{}, errBadMeshGroup
		}
		if err := tx.QueryRow(ctx, `INSERT INTO mesh_groups(name) VALUES($1) RETURNING id`, groupName).Scan(&groupID); err != nil {
			return meshGroupCommitResponse{}, err
		}
		for _, m := range derivedMembers {
			if _, err := tx.Exec(ctx, `INSERT INTO mesh_group_members(group_id,device_id,backhaul,parent_device_id,status)
				VALUES($1,$2,$3,NULLIF($4,'')::uuid,'ready')
				ON CONFLICT (group_id,device_id) DO NOTHING`, groupID, m.DeviceID, m.Backhaul, m.ParentDeviceID); err != nil {
				return meshGroupCommitResponse{}, err
			}
		}
	}
	if plan.Mode == "new" && plan.PartnerDeviceID != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO mesh_group_members(group_id,device_id,backhaul,parent_device_id,status)
			VALUES($1,$2,'wired',NULL,'ready')
			ON CONFLICT (group_id,device_id) DO NOTHING`, groupID, plan.PartnerDeviceID); err != nil {
			return meshGroupCommitResponse{}, err
		}
	}
	parent := plan.PartnerDeviceID
	if plan.Backhaul == "wired" {
		parent = ""
	}
	if _, err := tx.Exec(ctx, `INSERT INTO mesh_group_members(group_id,device_id,backhaul,parent_device_id,status)
		VALUES($1,$2,$3,NULLIF($4,'')::uuid,'pending')
		ON CONFLICT (group_id,device_id) DO UPDATE SET backhaul=$3,parent_device_id=NULLIF($4,'')::uuid`,
		groupID, plan.DeviceID, plan.Backhaul, parent); err != nil {
		return meshGroupCommitResponse{}, err
	}
	if err := insertAuditEvent(ctx, tx, userID, "mesh_group.change", "network", strconv.FormatInt(groupID, 10),
		map[string]any{"group_name": groupName, "mode": plan.Mode, "backhaul": plan.Backhaul,
			"device_id": plan.DeviceID, "partner_device_id": plan.PartnerDeviceID}); err != nil {
		return meshGroupCommitResponse{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return meshGroupCommitResponse{}, err
	}
	members, err := a.loadMeshGroupMembers(ctx, groupID)
	if err != nil {
		return meshGroupCommitResponse{}, err
	}
	pending := false
	for _, m := range members {
		if m.Status == "pending" {
			pending = true
		}
	}
	return meshGroupCommitResponse{GroupID: groupID, GroupName: groupName, Members: members, Steps: plan.Steps, Pending: pending}, nil
}

func (a *app) loadMeshGroupMembers(ctx context.Context, groupID int64) ([]meshGroupMemberView, error) {
	rows, err := a.db.Query(ctx, `SELECT m.device_id::text, d.name, m.backhaul, COALESCE(m.parent_device_id::text,''), m.status
		FROM mesh_group_members m JOIN devices d ON d.id=m.device_id
		WHERE m.group_id=$1 ORDER BY d.name, m.device_id`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []meshGroupMemberView
	for rows.Next() {
		var m meshGroupMemberView
		if err := rows.Scan(&m.DeviceID, &m.DeviceName, &m.Backhaul, &m.ParentDeviceID, &m.Status); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// leaveMeshGroup serves DELETE /api/network/mesh-groups/{group}/members/{device} (MJ3, Expert
// "Leave this mesh"). It removes one recorded member row, and the group row once it is empty.
// It changes nothing on any device. Derived groups have no row and answer 405.
func (a *app) leaveMeshGroup(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "leave_mesh_group") {
		return
	}
	groupRef := r.PathValue("group")
	deviceID := strings.ToLower(r.PathValue("device"))
	if !strings.HasPrefix(groupRef, "stored:") {
		writeError(w, http.StatusMethodNotAllowed, "this group is read from the network and cannot be removed here")
		return
	}
	groupID, err := strconv.ParseInt(strings.TrimPrefix(groupRef, "stored:"), 10, 64)
	if err != nil || !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid mesh group or device")
		return
	}
	userID := r.Context().Value(userContextKey).(authUser).ID
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the mesh member")
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `DELETE FROM mesh_group_members WHERE group_id=$1 AND device_id=$2`, groupID, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the mesh member")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "that device is not in this mesh group")
		return
	}
	if _, err := tx.Exec(r.Context(), `DELETE FROM mesh_groups g WHERE g.id=$1 AND NOT EXISTS (SELECT 1 FROM mesh_group_members m WHERE m.group_id=g.id)`, groupID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the mesh member")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, userID, "mesh_group.leave", "network", strconv.FormatInt(groupID, 10),
		map[string]any{"device_id": deviceID}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the mesh member")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the mesh member")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteMeshGroup serves DELETE /api/network/mesh-groups/{group}: it removes one recorded group
// and all its member rows. It changes nothing on any device. Derived groups have no row and
// answer 405; they disappear when the devices stop linking.
func (a *app) deleteMeshGroup(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "delete_mesh_group") {
		return
	}
	groupRef := r.PathValue("group")
	if !strings.HasPrefix(groupRef, "stored:") {
		writeError(w, http.StatusMethodNotAllowed, "this group is read from the network and cannot be removed here")
		return
	}
	groupID, err := strconv.ParseInt(strings.TrimPrefix(groupRef, "stored:"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid mesh group")
		return
	}
	userID := r.Context().Value(userContextKey).(authUser).ID
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the mesh group")
		return
	}
	defer tx.Rollback(r.Context())
	var name string
	if err := tx.QueryRow(r.Context(), `DELETE FROM mesh_groups WHERE id=$1 RETURNING name`, groupID).Scan(&name); err != nil {
		writeError(w, http.StatusNotFound, "that mesh group does not exist")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, userID, "mesh_group.delete", "network", strconv.FormatInt(groupID, 10),
		map[string]any{"group_name": name}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the mesh group")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the mesh group")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
