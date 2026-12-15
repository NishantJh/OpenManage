package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Watchcat (L19 / docs/settings-full.md §5.9): opt-in "Restart if the internet is gone"
// configuration on OpenWrt routers (or APs targeting their router). Off by default, minimum
// 10-minute outage wait, bounded values, paused/blocked during flash/restore/rollout locks,
// and stopped after 3 restarts in 24 hours.

const (
	watchcatBodyLimit         = 4 << 10
	watchcatSectionName       = "om_watchcat"
	watchcatMinPeriodMinutes  = 10
	watchcatMaxPeriodMinutes  = 1440
	watchcatMinPingMinutes    = 1
	watchcatMaxPingMinutes    = 15
	watchcatMinForceSeconds   = 10
	watchcatMaxForceSeconds   = 300
	watchcatDefaultPeriod     = 30
	watchcatDefaultPingPeriod = 1
	watchcatDefaultForceDelay = 60
	watchcatDefaultPublicHost = "1.1.1.1"
	// A second, different public host. A reboot needs every host silent, so one ICMP-filtered
	// or down host never causes it (watchcat resets its timer when any host answers).
	watchcatSecondPublicHost = "9.9.9.9"
	// watchcatIfaceSectionName restarts the WAN interface first (half the reboot wait): a
	// stuck PPPoE or DHCP session heals without dropping the LAN. A reboot is the last step.
	watchcatIfaceSectionName = "om_watchcat_wan"
)

type watchcatStatus struct {
	DeviceID          string `json:"device_id"`
	DeviceName        string `json:"device_name"`
	Role              string `json:"role"`
	Installed         bool   `json:"installed"`
	HasWAN            bool   `json:"has_wan"`
	DefaultPingHost   string `json:"default_ping_host,omitempty"`
	Enabled           bool   `json:"enabled"`
	Section           string `json:"section,omitempty"`
	PingHost          string `json:"ping_host"`
	PeriodMinutes     int    `json:"period_minutes"`
	PingPeriodMinutes int    `json:"ping_period_minutes"`
	ForceDelaySeconds int    `json:"force_delay_seconds"`
	Restarts24h       int    `json:"restarts_24h"`
	Tripped           bool   `json:"tripped"`
	BusyReason        string `json:"busy_reason,omitempty"`
	BlockReason       string `json:"block_reason,omitempty"`
}

type watchcatRequest struct {
	Enabled           bool              `json:"enabled"`
	PingHost          string            `json:"ping_host,omitempty"`
	PeriodMinutes     int               `json:"period_minutes,omitempty"`
	PingPeriodMinutes int               `json:"ping_period_minutes,omitempty"`
	ForceDelaySeconds int               `json:"force_delay_seconds,omitempty"`
	Guards            map[string]string `json:"guards,omitempty"`
}

type watchcatPlan struct {
	Ops     []vlanApplyOp     `json:"ops"`
	UndoOps []vlanApplyOp     `json:"undo_ops"`
	Changes []configChange    `json:"changes"`
	Guards  map[string]string `json:"guards"`
	Summary string            `json:"summary"`
}

type watchcatResult struct {
	Status  watchcatStatus `json:"status"`
	Detail  string         `json:"detail"`
	UndoOps []vlanApplyOp  `json:"undo_ops,omitempty"`
}

func validWatchcatHost(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 253 {
		return false
	}
	if ip := net.ParseIP(s); ip != nil {
		ip4 := ip.To4()
		return ip4 != nil && !ip4.IsLoopback() && !ip4.IsUnspecified() && !ip4.IsMulticast()
	}
	if !strings.Contains(s, ".") {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if !hostnamePattern.MatchString(label) {
			return false
		}
	}
	return true
}

func parseWatchcatDurationMinutes(raw string, fallback int) int {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return fallback
	}
	switch {
	case strings.HasSuffix(s, "h"):
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "h")); err == nil && n > 0 {
			return n * 60
		}
	case strings.HasSuffix(s, "m"):
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "m")); err == nil && n > 0 {
			return n
		}
	case strings.HasSuffix(s, "s"):
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "s")); err == nil && n > 0 {
			if n < 60 {
				return 1
			}
			return n / 60
		}
	default:
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			if n < 60 {
				return 1
			}
			return n / 60
		}
	}
	return fallback
}

func detectDeviceWANAndPing(cfg uciConfig, role string) (bool, string) {
	if _, ok := findInterface(cfg, "wan"); ok {
		if gw := strings.TrimSpace(cfg["network.wan.gateway"]); validWatchcatHost(gw) {
			return true, gw
		}
		return true, watchcatDefaultPublicHost
	}
	for _, sec := range uciSections(cfg, "network", "interface") {
		if sec == "loopback" || sec == "lan" {
			continue
		}
		proto := strings.TrimSpace(cfg["network."+sec+".proto"])
		if proto == "dhcp" || proto == "pppoe" {
			if gw := strings.TrimSpace(cfg["network."+sec+".gateway"]); validWatchcatHost(gw) {
				return true, gw
			}
			return true, watchcatDefaultPublicHost
		}
	}
	if gw := strings.TrimSpace(cfg["network.lan.gateway"]); validWatchcatHost(gw) {
		return false, gw
	}
	if role != "access_point" {
		return false, ""
	}
	return false, ""
}

// watchcatHostList is the host set watchcat pings: the chosen host plus two different public
// hosts (deduplicated). Watchcat reboots only when all of them stay silent.
func watchcatHostList(primary string) string {
	out := []string{primary}
	for _, h := range []string{watchcatDefaultPublicHost, watchcatSecondPublicHost} {
		dup := false
		for _, o := range out {
			if o == h {
				dup = true
			}
		}
		if !dup {
			out = append(out, h)
		}
	}
	return strings.Join(out, " ")
}

// detectWatchcatWANIface names the logical WAN interface to restart: "wan" when present, else
// the first dhcp or pppoe interface.
func detectWatchcatWANIface(cfg uciConfig) string {
	if _, ok := findInterface(cfg, "wan"); ok {
		return "wan"
	}
	for _, sec := range uciSections(cfg, "network", "interface") {
		if sec == "loopback" || sec == "lan" {
			continue
		}
		if p := strings.TrimSpace(cfg["network."+sec+".proto"]); p == "dhcp" || p == "pppoe" {
			return sec
		}
	}
	return ""
}

func currentWatchcatSection(cfg uciConfig) (section, host string, periodMin, pingMin, forceSec int, enabled bool) {
	periodMin = watchcatDefaultPeriod
	pingMin = watchcatDefaultPingPeriod
	forceSec = watchcatDefaultForceDelay
	secs := uciSections(cfg, "watchcat", "watchcat")
	if len(secs) == 0 {
		return "", "", periodMin, pingMin, forceSec, false
	}
	section = secs[0]
	for _, s := range secs {
		if s == watchcatSectionName {
			section = s
			break
		}
	}
	base := "watchcat." + section + "."
	if fields := strings.Fields(cfg[base+"pinghosts"]); len(fields) > 0 {
		host = fields[0]
	}
	periodMin = parseWatchcatDurationMinutes(cfg[base+"period"], watchcatDefaultPeriod)
	pingMin = parseWatchcatDurationMinutes(cfg[base+"pingperiod"], watchcatDefaultPingPeriod)
	if n, err := strconv.Atoi(strings.TrimSpace(cfg[base+"forcedelay"])); err == nil && n > 0 {
		forceSec = n
	}
	mode := strings.TrimSpace(cfg[base+"mode"])
	return section, host, periodMin, pingMin, forceSec, mode == "" || mode == "ping_reboot"
}

// planWatchcat builds reversible UCI operations and change previews for L19 watchcat.
func planWatchcat(cfg uciConfig, role string, installed bool, restarts24h int, req watchcatRequest) (watchcatPlan, string) {
	existingSec, oldHost, oldPeriod, oldPing, oldForce, _ := currentWatchcatSection(cfg)
	hasWAN, defaultPing := detectDeviceWANAndPing(cfg, role)

	if !req.Enabled {
		if existingSec == "" {
			return watchcatPlan{}, "watchcat is already turned off"
		}
		ops := []vlanApplyOp{{Kind: "delete_section", Config: "watchcat", Section: existingSec}}
		undo := []vlanApplyOp{{Kind: "add_section", Config: "watchcat", Section: existingSec, Type: "watchcat"}}
		changes := []configChange{{Path: "watchcat." + existingSec, Kind: "removed", Old: "watchcat"}}
		for _, opt := range []struct{ k, v string }{
			{"mode", cfg["watchcat."+existingSec+".mode"]},
			{"period", cfg["watchcat."+existingSec+".period"]},
			{"pinghosts", cfg["watchcat."+existingSec+".pinghosts"]},
			{"pingperiod", cfg["watchcat."+existingSec+".pingperiod"]},
			{"forcedelay", cfg["watchcat."+existingSec+".forcedelay"]},
		} {
			if opt.v == "" {
				continue
			}
			undo = append(undo, vlanApplyOp{Kind: "set_option", Config: "watchcat", Section: existingSec, Option: opt.k, Value: opt.v})
			changes = append(changes, configChange{Path: "watchcat." + existingSec + "." + opt.k, Kind: "removed", Old: opt.v})
		}
		if oldHost != "" {
			_ = fmt.Sprintf("%s %d %d %d", oldHost, oldPeriod, oldPing, oldForce)
		}
		if _, ok := cfg["watchcat."+watchcatIfaceSectionName]; ok && existingSec != watchcatIfaceSectionName {
			ops = append(ops, vlanApplyOp{Kind: "delete_section", Config: "watchcat", Section: watchcatIfaceSectionName})
			undo = append(undo, vlanApplyOp{Kind: "add_section", Config: "watchcat", Section: watchcatIfaceSectionName, Type: "watchcat"})
			changes = append(changes, configChange{Path: "watchcat." + watchcatIfaceSectionName, Kind: "removed", Old: "watchcat"})
			for _, k := range []string{"mode", "period", "pinghosts", "pingperiod", "interface"} {
				if v := cfg["watchcat."+watchcatIfaceSectionName+"."+k]; v != "" {
					undo = append(undo, vlanApplyOp{Kind: "set_option", Config: "watchcat", Section: watchcatIfaceSectionName, Option: k, Value: v})
				}
			}
		}
		return watchcatPlan{
			Ops: ops, UndoOps: undo, Changes: changes,
			Guards:  vlanApplyGuards(cfg, ops),
			Summary: "Turn off automatic restart on outage.",
		}, ""
	}

	if !installed {
		return watchcatPlan{}, "install the watchcat package on this device's Updates page before turning it on"
	}
	if restarts24h >= watchcatRestartBreakerLimit {
		return watchcatPlan{}, "watchcat already triggered 3 restarts in the last 24 hours; investigate the connection before turning it back on"
	}
	if !hasWAN && role != "access_point" {
		return watchcatPlan{}, "watchcat needs a WAN connection on the router"
	}

	period := req.PeriodMinutes
	if period == 0 {
		period = watchcatDefaultPeriod
	}
	if period < watchcatMinPeriodMinutes || period > watchcatMaxPeriodMinutes {
		return watchcatPlan{}, fmt.Sprintf("wait before restart must be between %d and %d minutes", watchcatMinPeriodMinutes, watchcatMaxPeriodMinutes)
	}
	pingPeriod := req.PingPeriodMinutes
	if pingPeriod == 0 {
		pingPeriod = watchcatDefaultPingPeriod
	}
	if pingPeriod < watchcatMinPingMinutes || pingPeriod > watchcatMaxPingMinutes {
		return watchcatPlan{}, fmt.Sprintf("check interval must be between %d and %d minutes", watchcatMinPingMinutes, watchcatMaxPingMinutes)
	}
	if pingPeriod >= period {
		return watchcatPlan{}, "check interval must be shorter than the wait before restart"
	}
	forceDelay := req.ForceDelaySeconds
	if forceDelay == 0 {
		forceDelay = watchcatDefaultForceDelay
	}
	if forceDelay < watchcatMinForceSeconds || forceDelay > watchcatMaxForceSeconds {
		return watchcatPlan{}, fmt.Sprintf("reboot delay must be between %d and %d seconds", watchcatMinForceSeconds, watchcatMaxForceSeconds)
	}

	pingHost := strings.TrimSpace(req.PingHost)
	if pingHost == "" {
		pingHost = defaultPing
	}
	hosts := pingHost
	if !validWatchcatHost(pingHost) {
		return watchcatPlan{}, "ping address must be a valid public/private IPv4 address or hostname"
	}
	if role == "access_point" && !hasWAN {
		ip := net.ParseIP(pingHost)
		if ip == nil || !ip.IsPrivate() {
			return watchcatPlan{}, "an access point with no WAN port must ping its local router address instead of an internet host"
		}
	}

	if hasWAN {
		hosts = watchcatHostList(pingHost)
	}
	sec := existingSec
	if sec == "" {
		sec = watchcatSectionName
	}
	after := cloneUCI(cfg)
	if existingSec == "" {
		after["watchcat."+sec] = "watchcat"
	}
	desired := map[string]string{
		"mode":       "ping_reboot",
		"period":     fmt.Sprintf("%dm", period),
		"pinghosts":  hosts,
		"pingperiod": fmt.Sprintf("%dm", pingPeriod),
		"forcedelay": strconv.Itoa(forceDelay),
	}
	var ops, undo []vlanApplyOp
	if existingSec == "" {
		ops = append(ops, vlanApplyOp{Kind: "add_section", Config: "watchcat", Section: sec, Type: "watchcat"})
		undo = append(undo, vlanApplyOp{Kind: "delete_section", Config: "watchcat", Section: sec})
	}
	for _, k := range []string{"mode", "period", "pinghosts", "pingperiod", "forcedelay"} {
		v := desired[k]
		after["watchcat."+sec+"."+k] = v
		ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "watchcat", Section: sec, Option: k, Value: v})
		if existingSec != "" {
			if prev, had := cfg["watchcat."+sec+"."+k]; had && prev != "" {
				undo = append(undo, vlanApplyOp{Kind: "set_option", Config: "watchcat", Section: sec, Option: k, Value: prev})
			} else {
				undo = append(undo, vlanApplyOp{Kind: "delete_option", Config: "watchcat", Section: sec, Option: k})
			}
		}
	}
	if wanIf := detectWatchcatWANIface(cfg); hasWAN && wanIf != "" && sec == watchcatSectionName {
		isec := watchcatIfaceSectionName
		_, had := cfg["watchcat."+isec]
		if !had {
			after["watchcat."+isec] = "watchcat"
			ops = append(ops, vlanApplyOp{Kind: "add_section", Config: "watchcat", Section: isec, Type: "watchcat"})
			undo = append(undo, vlanApplyOp{Kind: "delete_section", Config: "watchcat", Section: isec})
		}
		ifacePeriod := period / 2
		if ifacePeriod < 5 {
			ifacePeriod = 5
		}
		idesired := map[string]string{
			"mode":       "restart_iface",
			"period":     fmt.Sprintf("%dm", ifacePeriod),
			"pinghosts":  hosts,
			"pingperiod": fmt.Sprintf("%dm", pingPeriod),
			"interface":  wanIf,
		}
		for _, k := range []string{"mode", "period", "pinghosts", "pingperiod", "interface"} {
			v := idesired[k]
			after["watchcat."+isec+"."+k] = v
			ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "watchcat", Section: isec, Option: k, Value: v})
			if had {
				if prev := cfg["watchcat."+isec+"."+k]; prev != "" {
					undo = append(undo, vlanApplyOp{Kind: "set_option", Config: "watchcat", Section: isec, Option: k, Value: prev})
					continue
				}
			}
			if had {
				undo = append(undo, vlanApplyOp{Kind: "delete_option", Config: "watchcat", Section: isec, Option: k})
			}
		}
	}
	changes := diffUCI(cfg, after)
	if len(changes) == 0 {
		return watchcatPlan{}, "no watchcat settings changed"
	}
	return watchcatPlan{
		Ops: ops, UndoOps: undo, Changes: changes,
		Guards:  vlanApplyGuards(cfg, ops),
		Summary: fmt.Sprintf("Restart if none of %s answer for %d minutes (check every %d min).", strings.ReplaceAll(hosts, " ", ", "), period, pingPeriod),
	}, ""
}

func (a *app) loadWatchcatStatusFromStore(ctx context.Context, deviceID string) (watchcatStatus, int, string) {
	var st watchcatStatus
	err := a.db.QueryRow(ctx, `SELECT id::text, name, role FROM devices WHERE id=$1`, deviceID).
		Scan(&st.DeviceID, &st.DeviceName, &st.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, http.StatusNotFound, "device not found"
	}
	if err != nil {
		return st, http.StatusInternalServerError, "could not load device"
	}

	st.Installed = a.deviceHasPackage(ctx, deviceID, "watchcat")

	st.Restarts24h = a.deviceRestarts24h(ctx, deviceID)
	st.Tripped = st.Restarts24h >= watchcatRestartBreakerLimit

	configs, err := a.stateConfigs(ctx, []string{deviceID})
	if err != nil && !errors.Is(err, errEncryptionKeyMissing) {
		return st, http.StatusInternalServerError, "could not load device configuration"
	}
	if sc, ok := configs[deviceID]; ok {
		st.HasWAN, st.DefaultPingHost = detectDeviceWANAndPing(sc.Cfg, st.Role)
		st.Section, st.PingHost, st.PeriodMinutes, st.PingPeriodMinutes, st.ForceDelaySeconds, st.Enabled = currentWatchcatSection(sc.Cfg)
	} else {
		st.PeriodMinutes = watchcatDefaultPeriod
		st.PingPeriodMinutes = watchcatDefaultPingPeriod
		st.ForceDelaySeconds = watchcatDefaultForceDelay
	}
	if st.PingHost == "" {
		st.PingHost = st.DefaultPingHost
	}

	tx, txErr := a.db.Begin(ctx)
	if txErr == nil {
		if msg, bErr := deviceBusy(ctx, tx, deviceID); bErr == nil && msg != "" {
			st.BusyReason = msg
		}
		_ = tx.Rollback(ctx)
	}
	if !st.Installed {
		st.BlockReason = "Install the watchcat package on this device's Updates page first."
	} else if !st.HasWAN && st.Role != "access_point" {
		st.BlockReason = "No WAN link was found on this router."
	} else if st.Tripped {
		st.BlockReason = "Paused after 3 restarts in 24 hours; investigate the connection first."
	}
	return st, 0, ""
}

// getDeviceWatchcat serves GET /api/devices/{id}/watchcat (store-backed, Admin only, zero SSH).
func (a *app) getDeviceWatchcat(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_watchcat") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	st, code, msg := a.loadWatchcatStatusFromStore(r.Context(), id)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *app) previewDeviceWatchcat(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_device_watchcat") || !requireOperationRoles(w, r, []operation{settingsExportOperation}) {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	var req watchcatRequest
	if err := decodeJSONBody(w, r, watchcatBodyLimit, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid watchcat request")
		return
	}
	st, code, msg := a.loadWatchcatStatusFromStore(r.Context(), id)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	cfg, rMsg := a.readVLANApplyConfig(r.Context(), id)
	if rMsg != "" {
		writeError(w, http.StatusConflict, rMsg)
		return
	}
	plan, pMsg := planWatchcat(cfg, st.Role, st.Installed, st.Restarts24h, req)
	if pMsg != "" {
		writeError(w, http.StatusBadRequest, pMsg)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (a *app) applyDeviceWatchcat(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_device_watchcat") || !requireOperationRoles(w, r, []operation{settingsExportOperation}) {
		return
	}
	a.executeDeviceWatchcat(w, r, false)
}

func (a *app) undoDeviceWatchcat(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "undo_device_watchcat") || !requireOperationRoles(w, r, []operation{settingsExportOperation}) {
		return
	}
	a.executeDeviceWatchcat(w, r, true)
}

func (a *app) executeDeviceWatchcat(w http.ResponseWriter, r *http.Request, undo bool) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	var req watchcatRequest
	if err := decodeJSONBody(w, r, watchcatBodyLimit, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid watchcat request")
		return
	}
	if undo {
		req.Enabled = false
	}
	st, code, msg := a.loadWatchcatStatusFromStore(r.Context(), id)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	releaseOp, busyMsg, bErr := claimDirectOp(r.Context(), a.db, id, "watchcat")
	if bErr != nil {
		writeError(w, http.StatusInternalServerError, "could not check device lock")
		return
	}
	if busyMsg != "" {
		writeError(w, http.StatusConflict, busyMsg)
		return
	}
	defer releaseOp()

	cfg, rMsg := a.readVLANApplyConfig(r.Context(), id)
	if rMsg != "" {
		writeError(w, http.StatusConflict, rMsg)
		return
	}
	plan, pMsg := planWatchcat(cfg, st.Role, st.Installed, st.Restarts24h, req)
	if pMsg != "" {
		writeError(w, http.StatusBadRequest, pMsg)
		return
	}
	if len(req.Guards) > 0 && !vlanApplyGuardsMatch(cfg, req.Guards) {
		writeError(w, http.StatusConflict, "watchcat settings changed since preview; preview again")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	detail, digests := a.applyVLANOps(r.Context(), id, plan.Ops, user.ID, "")
	if digests == nil {
		writeError(w, http.StatusConflict, detail)
		return
	}
	if atx, aerr := a.db.Begin(r.Context()); aerr == nil {
		if err := insertAuditEvent(r.Context(), atx, user.ID, "device.watchcat", "device", id,
			map[string]any{"enabled": req.Enabled, "undo": undo, "ping_host": req.PingHost, "period_minutes": req.PeriodMinutes}); err == nil {
			_ = atx.Commit(r.Context())
		} else {
			_ = atx.Rollback(r.Context())
		}
	}
	updated, _, _ := a.loadWatchcatStatusFromStore(r.Context(), id)
	writeJSON(w, http.StatusOK, watchcatResult{Status: updated, Detail: detail, UndoOps: plan.UndoOps})
}
