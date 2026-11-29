package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// IGMP snooping (L13 / docs/settings-full.md §5.10): per-bridge opt-in (`igmp_snooping`
// and `multicast_querier`). Off by default. Refuses enabling when an AP has no network
// querier or when mDNS/SSDP devices are detected in the store unless the admin accepts the
// mDNS-break warning. Home recommendation appears only when IPTV/heavy multicast is seen.

const igmpSnoopingBodyLimit = 4 << 10

type igmpBridgeState struct {
	Section          string `json:"section"`
	Name             string `json:"name"`
	IGMPSnooping     bool   `json:"igmp_snooping"`
	MulticastQuerier bool   `json:"multicast_querier"`
	IsManagement     bool   `json:"is_management"`
}

type igmpSnoopingStatus struct {
	DeviceID        string            `json:"device_id"`
	DeviceName      string            `json:"device_name"`
	Role            string            `json:"role"`
	Bridges         []igmpBridgeState `json:"bridges"`
	QuerierName     string            `json:"querier_name,omitempty"`
	HasQuerier      bool              `json:"has_querier"`
	MDNSClients     []string          `json:"mdns_clients"`
	Recommended     bool              `json:"recommended"`
	RecommendReason string            `json:"recommend_reason,omitempty"`
	PreferM2UNote   string            `json:"prefer_m2u_note"`
	KnownIssues     []string          `json:"known_issues"`
	BusyReason      string            `json:"busy_reason,omitempty"`
}

type igmpSnoopingRequest struct {
	Section          string            `json:"section"`
	Enabled          bool              `json:"enabled"`
	MulticastQuerier *bool             `json:"multicast_querier,omitempty"`
	AcknowledgeMDNS  bool              `json:"acknowledge_mdns,omitempty"`
	Guards           map[string]string `json:"guards,omitempty"`
}

type igmpSnoopingPlan struct {
	Section          string            `json:"section"`
	BridgeName       string            `json:"bridge_name"`
	Enabled          bool              `json:"enabled"`
	MulticastQuerier bool              `json:"multicast_querier"`
	Ops              []vlanApplyOp     `json:"ops"`
	UndoOps          []vlanApplyOp     `json:"undo_ops"`
	Changes          []configChange    `json:"changes"`
	Guards           map[string]string `json:"guards"`
	Summary          string            `json:"summary"`
}

type igmpSnoopingResult struct {
	Status  igmpSnoopingStatus `json:"status"`
	Detail  string             `json:"detail"`
	UndoOps []vlanApplyOp      `json:"undo_ops,omitempty"`
}

var igmpMDNSKeywords = []string{
	"airplay", "apple tv", "appletv", "chromecast", "google cast", "homepod",
	"sonos", "printer", "epson", "brother", "canon", "hp-", "roku", "mdns", "dlna",
}

var igmpIPTVKeywords = []string{
	"iptv", "set-top", "settop", "stb", "hdhomerun", "multicast", "tvheadend",
}

func detectMDNSAndIPTVClients(names []string) (mdns []string, iptv []string) {
	seenM := map[string]bool{}
	seenI := map[string]bool{}
	for _, raw := range names {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		lower := strings.ToLower(clean)
		for _, kw := range igmpMDNSKeywords {
			if strings.Contains(lower, kw) && !seenM[clean] {
				seenM[clean] = true
				mdns = append(mdns, clean)
				break
			}
		}
		for _, kw := range igmpIPTVKeywords {
			if strings.Contains(lower, kw) && !seenI[clean] {
				seenI[clean] = true
				iptv = append(iptv, clean)
				break
			}
		}
	}
	sort.Strings(mdns)
	sort.Strings(iptv)
	return mdns, iptv
}

func listBridgeStates(cfg uciConfig) []igmpBridgeState {
	netInfo := parseNetworkConfig(cfg)
	mgmtBridge := netInfo.Bridge
	var out []igmpBridgeState
	for _, sec := range uciSections(cfg, "network", "device") {
		base := "network." + sec + "."
		if cfg[base+"type"] != "bridge" {
			continue
		}
		name := cfg[base+"name"]
		if name == "" {
			name = sec
		}
		out = append(out, igmpBridgeState{
			Section:          sec,
			Name:             name,
			IGMPSnooping:     cfg[base+"igmp_snooping"] == "1",
			MulticastQuerier: cfg[base+"multicast_querier"] == "1",
			IsManagement:     name == mgmtBridge || mgmtBridge == "",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func configHasIPTVInterface(cfg uciConfig) bool {
	for _, sec := range uciSections(cfg, "network", "interface") {
		lower := strings.ToLower(sec)
		if strings.Contains(lower, "iptv") || strings.Contains(lower, "tv") && cfg["network."+sec+".proto"] == "igmp" {
			return true
		}
		if strings.Contains(strings.ToLower(cfg["network."+sec+".proto"]), "igmp") {
			return true
		}
	}
	return false
}

// planIGMPSnooping builds reversible bridge UCI changes with L13 querier and mDNS guards.
func planIGMPSnooping(cfg uciConfig, role string, mdnsClients []string, hasRouterQuerier bool, req igmpSnoopingRequest) (igmpSnoopingPlan, string) {
	sec := strings.TrimSpace(req.Section)
	if !uciSectionPattern.MatchString(sec) || cfg["network."+sec] != "device" || cfg["network."+sec+".type"] != "bridge" {
		return igmpSnoopingPlan{}, "choose a bridge device section in network configuration"
	}
	bridgeName := cfg["network."+sec+".name"]
	if bridgeName == "" {
		bridgeName = sec
	}

	querier := role == "router" && cfg["network."+sec+".multicast_querier"] != "0"
	if req.MulticastQuerier != nil {
		querier = *req.MulticastQuerier
	}

	if req.Enabled {
		if role != "router" && !hasRouterQuerier && !querier {
			return igmpSnoopingPlan{}, "no IGMP querier is active on the router; enable multicast querier on the router first"
		}
		if len(mdnsClients) > 0 && !req.AcknowledgeMDNS {
			return igmpSnoopingPlan{}, fmt.Sprintf("mDNS/AirPlay/Chromecast devices (%d found) may stop discovering if snooping drops joins; tick the acknowledgement to continue", len(mdnsClients))
		}
	}

	desired := map[string]string{
		"igmp_snooping": "0",
	}
	if req.Enabled {
		desired["igmp_snooping"] = "1"
		if querier {
			desired["multicast_querier"] = "1"
		} else {
			desired["multicast_querier"] = "0"
		}
	} else if _, had := cfg["network."+sec+".multicast_querier"]; had {
		desired["multicast_querier"] = "0"
	}

	after := cloneUCI(cfg)
	var ops, undo []vlanApplyOp
	for _, opt := range []string{"igmp_snooping", "multicast_querier"} {
		newVal, want := desired[opt]
		if !want {
			continue
		}
		oldVal, hadOld := cfg["network."+sec+"."+opt]
		if oldVal == newVal && (hadOld || newVal == "0") {
			continue
		}
		after["network."+sec+"."+opt] = newVal
		ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "network", Section: sec, Option: opt, Value: newVal})
		if hadOld {
			undo = append(undo, vlanApplyOp{Kind: "set_option", Config: "network", Section: sec, Option: opt, Value: oldVal})
		} else {
			undo = append(undo, vlanApplyOp{Kind: "delete_option", Config: "network", Section: sec, Option: opt})
		}
	}
	changes := diffUCI(cfg, after)
	if len(changes) == 0 || len(ops) == 0 {
		return igmpSnoopingPlan{}, "bridge IGMP snooping already matches this setting"
	}
	summary := fmt.Sprintf("Disable IGMP snooping on bridge %s.", bridgeName)
	if req.Enabled {
		summary = fmt.Sprintf("Enable IGMP snooping on bridge %s (querier=%v).", bridgeName, querier)
	}
	return igmpSnoopingPlan{
		Section: sec, BridgeName: bridgeName, Enabled: req.Enabled, MulticastQuerier: querier,
		Ops: ops, UndoOps: undo, Changes: changes,
		Guards:  vlanApplyGuards(cfg, ops),
		Summary: summary,
	}, ""
}

func (a *app) loadIGMPContextFromStore(ctx context.Context) (mdns []string, iptv []string, querierName string, hasQuerier bool) {
	if a == nil || a.db == nil {
		return nil, nil, "", false
	}
	var names []string
	if rows, err := a.db.Query(ctx, `SELECT COALESCE(NULLIF(label,''),dhcp_name) FROM wifi_clients WHERE NOT hidden`); err == nil {
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil && n != "" {
				names = append(names, n)
			}
		}
		rows.Close()
	}
	mdns, iptv = detectMDNSAndIPTVClients(names)

	var routerIDs []string
	routerNames := map[string]string{}
	if rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices WHERE role='router' ORDER BY name`); err == nil {
		for rows.Next() {
			var id, name string
			if rows.Scan(&id, &name) == nil {
				routerIDs = append(routerIDs, id)
				routerNames[id] = name
			}
		}
		rows.Close()
	}
	if len(routerIDs) > 0 {
		if cfgs, err := a.stateConfigs(ctx, routerIDs); err == nil {
			for _, id := range routerIDs {
				sc, ok := cfgs[id]
				if !ok {
					continue
				}
				if configHasIPTVInterface(sc.Cfg) {
					iptv = append(iptv, routerNames[id]+" IPTV interface")
				}
				for _, b := range listBridgeStates(sc.Cfg) {
					if b.MulticastQuerier {
						hasQuerier = true
						querierName = routerNames[id]
						break
					}
				}
			}
		}
	}
	return mdns, iptv, querierName, hasQuerier
}

func (a *app) loadIGMPSnoopingStatusFromStore(ctx context.Context, deviceID string) (igmpSnoopingStatus, int, string) {
	var st igmpSnoopingStatus
	err := a.db.QueryRow(ctx, `SELECT id::text, name, role FROM devices WHERE id=$1`, deviceID).
		Scan(&st.DeviceID, &st.DeviceName, &st.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, http.StatusNotFound, "device not found"
	}
	if err != nil {
		return st, http.StatusInternalServerError, "could not load device"
	}
	mdns, iptv, qName, hasQ := a.loadIGMPContextFromStore(ctx)
	st.MDNSClients = mdns
	if st.MDNSClients == nil {
		st.MDNSClients = []string{}
	}
	st.QuerierName = qName
	st.HasQuerier = hasQ
	st.PreferM2UNote = "If only Wi-Fi air congestion is the issue, turn on Wi-Fi multicast-to-unicast first before enabling bridge IGMP snooping."
	st.KnownIssues = []string{
		"One device per network must act as IGMP querier (normally the router) or multicast groups expire after a few minutes.",
		"AirPlay, Chromecast, printers and mDNS/SSDP devices that skip IGMP joins can stop discovering unless excluded or acknowledged.",
		"Some Wi-Fi drivers and older switch ASICs ignore or flood multicast regardless of bridge settings.",
	}
	if len(iptv) > 0 {
		st.Recommended = true
		st.RecommendReason = fmt.Sprintf("Multicast/IPTV activity seen (%s).", strings.Join(iptv, ", "))
	}

	configs, err := a.stateConfigs(ctx, []string{deviceID})
	if err != nil && !errors.Is(err, errEncryptionKeyMissing) {
		return st, http.StatusInternalServerError, "could not load device configuration"
	}
	if sc, ok := configs[deviceID]; ok {
		st.Bridges = listBridgeStates(sc.Cfg)
		if !st.Recommended && configHasIPTVInterface(sc.Cfg) {
			st.Recommended = true
			st.RecommendReason = "IPTV interface detected in stored configuration."
		}
	} else {
		st.Bridges = []igmpBridgeState{}
	}

	if tx, bErr := a.db.Begin(ctx); bErr == nil {
		if msg, _ := deviceBusy(ctx, tx, deviceID); msg != "" {
			st.BusyReason = msg
		}
		_ = tx.Rollback(ctx)
	}
	return st, 0, ""
}

func (a *app) getDeviceIGMPSnooping(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_igmp_snooping") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	st, code, msg := a.loadIGMPSnoopingStatusFromStore(r.Context(), id)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *app) previewDeviceIGMPSnooping(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_device_igmp_snooping") || !requireOperationRoles(w, r, []operation{settingsExportOperation}) {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	var req igmpSnoopingRequest
	if err := decodeJSONBody(w, r, igmpSnoopingBodyLimit, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid IGMP snooping request")
		return
	}
	st, code, msg := a.loadIGMPSnoopingStatusFromStore(r.Context(), id)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	cfg, rMsg := a.readVLANApplyConfig(r.Context(), id)
	if rMsg != "" {
		writeError(w, http.StatusConflict, rMsg)
		return
	}
	plan, pMsg := planIGMPSnooping(cfg, st.Role, st.MDNSClients, st.HasQuerier, req)
	if pMsg != "" {
		writeError(w, http.StatusBadRequest, pMsg)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (a *app) applyDeviceIGMPSnooping(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_device_igmp_snooping") || !requireOperationRoles(w, r, []operation{settingsExportOperation}) {
		return
	}
	a.executeDeviceIGMPSnooping(w, r, false)
}

func (a *app) undoDeviceIGMPSnooping(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "undo_device_igmp_snooping") || !requireOperationRoles(w, r, []operation{settingsExportOperation}) {
		return
	}
	a.executeDeviceIGMPSnooping(w, r, true)
}

func (a *app) executeDeviceIGMPSnooping(w http.ResponseWriter, r *http.Request, undo bool) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	var req igmpSnoopingRequest
	if err := decodeJSONBody(w, r, igmpSnoopingBodyLimit, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid IGMP snooping request")
		return
	}
	if undo {
		req.Enabled = false
	}
	st, code, msg := a.loadIGMPSnoopingStatusFromStore(r.Context(), id)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check device lock")
		return
	}
	if busyMsg, bErr := claimDevice(r.Context(), tx, id, nil); bErr != nil {
		_ = tx.Rollback(r.Context())
		writeError(w, http.StatusInternalServerError, "could not check device lock")
		return
	} else if busyMsg != "" {
		_ = tx.Rollback(r.Context())
		writeError(w, http.StatusConflict, busyMsg)
		return
	}
	_ = tx.Rollback(r.Context())

	cfg, rMsg := a.readVLANApplyConfig(r.Context(), id)
	if rMsg != "" {
		writeError(w, http.StatusConflict, rMsg)
		return
	}
	plan, pMsg := planIGMPSnooping(cfg, st.Role, st.MDNSClients, st.HasQuerier, req)
	if pMsg != "" {
		writeError(w, http.StatusBadRequest, pMsg)
		return
	}
	if len(req.Guards) > 0 && !vlanApplyGuardsMatch(cfg, req.Guards) {
		writeError(w, http.StatusConflict, "bridge settings changed since preview; preview again")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	detail, digests := a.applyVLANOps(r.Context(), id, plan.Ops, user.ID, "")
	if digests == nil {
		writeError(w, http.StatusConflict, detail)
		return
	}
	if atx, aerr := a.db.Begin(r.Context()); aerr == nil {
		if err := insertAuditEvent(r.Context(), atx, user.ID, "device.igmp_snooping", "device", id,
			map[string]any{"section": plan.Section, "enabled": req.Enabled, "undo": undo}); err == nil {
			_ = atx.Commit(r.Context())
		} else {
			_ = atx.Rollback(r.Context())
		}
	}
	updated, _, _ := a.loadIGMPSnoopingStatusFromStore(r.Context(), id)
	writeJSON(w, http.StatusOK, igmpSnoopingResult{Status: updated, Detail: detail, UndoOps: plan.UndoOps})
}

func igmpAttentionItem(deviceID, deviceName, reason string, now time.Time) attentionItem {
	return attentionItem{
		Key:         "igmp_snooping:" + deviceID,
		Severity:    "note",
		Source:      "igmp",
		Devices:     []attentionDevice{{ID: deviceID, Name: deviceName}},
		Title:       fmt.Sprintf("Consider IGMP snooping on %s", deviceName),
		Detail:      reason + " Bridge IGMP snooping keeps heavy multicast streams off unrelated ports; review known mDNS caveats before turning it on.",
		Action:      attentionAction{Kind: "navigate", Path: "/settings/" + deviceID + "?page=interfaces", Label: "Open interfaces"},
		Since:       now,
		Dismissible: true,
	}
}
