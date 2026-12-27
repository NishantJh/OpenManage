package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Repair of a network that is on but not broadcasting (docs/dev/design/guest-wifi.md): one
// radio is restarted, no setting changes. By itself OpenManage does it only when it knows
// that no device is connected on that radio; otherwise a person presses Repair.

const (
	repairMaxTries  = 2
	repairOffKind   = "wifi_auto_repair_off"
	repairLockKind  = "wifi_repair"
	repairVerifyFor = 60 * time.Second
)

var radioNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)

// The restart runs on the device by itself, so a link that goes over this radio cannot
// leave it down.
var wifiRadioRestartOperation = maintenanceOperation("wifi_radio_restart", "Restart one Wi-Fi radio",
	`read -r p; r=$(printf '%s' "$p" | jsonfilter -e '@.radio'); case "$r" in ''|*[!A-Za-z0-9_]*) exit 2;; esac; `+
		`(wifi down "$r"; sleep 3; wifi up "$r") </dev/null >/dev/null 2>&1 &`)

// radioClients lists who is connected on a radio, from one client poll. known is false when
// that cannot be told for sure, which callers must read as "devices connected".
func radioClients(output, radio string) (macs []string, known bool) {
	idx := strings.Index(output, wifiStatusTag)
	if idx < 0 {
		return nil, false
	}
	status := []string{strings.TrimSpace(output[idx+len(wifiStatusTag):])}
	if parseSectionIfnames(status) == nil {
		return nil, false
	}
	onRadio := parseWirelessIfnames(status)[radio]
	// Counted per interface, not from parseWifiClients: that keeps each MAC once, so a phone
	// listed on both radios would make one of them look empty.
	for _, block := range strings.Split("\n"+output, "\n@@ ")[1:] {
		name, body, _ := strings.Cut(block, "\n")
		iface, isAP := strings.CutPrefix(strings.TrimSpace(name), "hostapd.")
		if !isAP || !slices.Contains(onRadio, iface) {
			continue
		}
		var parsed struct {
			Clients map[string]struct {
				Assoc *bool `json:"assoc"`
			} `json:"clients"`
		}
		if json.Unmarshal([]byte(body), &parsed) != nil || parsed.Clients == nil {
			return nil, false
		}
		for mac, c := range parsed.Clients {
			if c.Assoc == nil || *c.Assoc {
				macs = append(macs, strings.ToLower(mac))
			}
		}
	}
	slices.Sort(macs)
	return macs, true
}

// repairCandidates are the radios to restart now. A radio with nothing on the air can have
// nobody on it, so it goes at once; a radio with some networks still up waits for a second
// poll (again), in case a reload is in progress.
func repairCandidates(off []offAir, again []string) []string {
	out := []string{}
	for _, o := range off {
		if o.Section == "" {
			out = append(out, o.Radio)
		}
	}
	for _, radio := range again {
		if !slices.Contains(out, radio) {
			out = append(out, radio)
		}
	}
	return out
}

// radioHasLink says whether the radio also carries something a client list does not show:
// a mesh or an uplink to another device.
func radioHasLink(cfg uciConfig, radio string) bool {
	for _, section := range uciSections(cfg, "wireless", "wifi-iface") {
		p := "wireless." + section + "."
		if cfg[p+"device"] == radio && cfg[p+"disabled"] != "1" && cfg[p+"mode"] != "" && cfg[p+"mode"] != "ap" {
			return true
		}
	}
	return false
}

// repairTries counts restarts of a radio since it was last seen healthy.
type repairTries struct {
	mu    sync.Mutex
	tries map[string]int
	seen  map[string]bool // off on the previous poll too
}

func (t *repairTries) count(key string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tries[key]
}

// observe records the radios of one device that are off now and returns those that were
// already off at the previous poll, so a reload in progress is left alone.
func (t *repairTries) observe(deviceID string, off []string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tries == nil {
		t.tries, t.seen = map[string]int{}, map[string]bool{}
	}
	var again []string
	for key := range t.seen {
		if radio, ok := strings.CutPrefix(key, deviceID+"|"); ok && !slices.Contains(off, radio) {
			delete(t.seen, key)
			delete(t.tries, key)
		}
	}
	for _, radio := range off {
		key := deviceID + "|" + radio
		if t.seen[key] {
			again = append(again, radio)
		}
		t.seen[key] = true
	}
	return again
}

func (t *repairTries) add(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tries == nil {
		t.tries, t.seen = map[string]int{}, map[string]bool{}
	}
	t.tries[key]++
}

type wifiRepairResult struct {
	Status string `json:"status"` // repaired, checking, still_off, busy, skipped, failed
	Detail string `json:"detail"`
}

// readRadio takes one client poll over SSH.
func (a *app) readRadio(ctx context.Context, deviceID string) (string, bool) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return "", false
	}
	session, err := openPooledDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return "", false
	}
	defer session.Close()
	res := session.run(wifiClientsOperation)
	return res.Output, res.Status == "ok"
}

// repairRadio restarts one radio under the device lock. auto refuses unless nobody is
// known to be connected.
func (a *app) repairRadio(ctx context.Context, deviceID, radio, userID string, auto bool) wifiRepairResult {
	release, busy, err := claimDirectOp(ctx, a.db, deviceID, repairLockKind)
	if err != nil {
		return wifiRepairResult{"failed", "Could not lock the device."}
	}
	if busy != "" {
		return wifiRepairResult{"busy", "The device is busy (" + busy + "). Nothing was done."}
	}
	defer release()
	cfg, _, found, err := a.latestSnapshotConfig(ctx, deviceID)
	if err != nil || !found || cfg["wireless."+radio] != "wifi-device" || cfg["wireless."+radio+".disabled"] == "1" {
		return wifiRepairResult{"skipped", "The radio is not switched on in the saved settings."}
	}
	out, ok := a.readRadio(ctx, deviceID)
	if auto {
		macs, known := radioClients(out, radio)
		if !ok || !known || len(macs) > 0 || radioHasLink(cfg, radio) {
			return wifiRepairResult{"skipped", "Devices may be connected on this radio."}
		}
		scheduled, err := a.scheduledSSIDs(ctx)
		on, read := onAirSections(out)
		if err != nil || !read || !radioOff(cfg, radio, strings.Join(append(on, radarSections(out)...), "\n"), scheduled) {
			return wifiRepairResult{"skipped", "The radio is broadcasting now."}
		}
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return wifiRepairResult{"failed", "Could not load the device's credentials."}
	}
	session, err := openDeviceSession(ctx, target, maintenanceTimeout)
	if err != nil {
		return wifiRepairResult{"failed", "Could not connect to the device."}
	}
	res := session.runWrite(wifiRadioRestartOperation, map[string]string{"radio": radio})
	session.Close()
	a.repair.add(deviceID + "|" + radio)
	result := wifiRepairResult{"failed", "The device refused to restart the radio."}
	if res.Status == "ok" {
		result = a.verifyRadio(ctx, deviceID, radio, cfg)
	}
	tx, err := a.db.Begin(ctx)
	if err == nil {
		defer tx.Rollback(ctx)
		if insertAuditEvent(ctx, tx, userID, "device.wifi_repair", "device", deviceID, map[string]any{
			"radio": radio, "automatic": auto, "result": result.Status,
		}) == nil {
			_ = tx.Commit(ctx)
		}
	}
	a.invalidateNetworkState()
	return result
}

// verifyRadio waits until the radio's networks are on the air, or a radar check has begun.
func (a *app) verifyRadio(ctx context.Context, deviceID, radio string, cfg uciConfig) wifiRepairResult {
	scheduled, err := a.scheduledSSIDs(ctx)
	if err != nil {
		return wifiRepairResult{"failed", "The result could not be checked."}
	}
	deadline := time.Now().Add(repairVerifyFor)
	for {
		select {
		case <-ctx.Done():
			return wifiRepairResult{"failed", "The check was interrupted."}
		case <-time.After(a.repairPoll()):
		}
		if out, ok := a.readRadio(ctx, deviceID); ok {
			if on, known := onAirSections(out); known {
				_ = a.storeOnAir(ctx, deviceID, out)
				if !radioOff(cfg, radio, strings.Join(on, "\n"), scheduled) {
					return wifiRepairResult{"repaired", "The radio is broadcasting again."}
				}
				if !radioOff(cfg, radio, strings.Join(append(on, radarSections(out)...), "\n"), scheduled) {
					return wifiRepairResult{"checking", "The radio was restarted and is checking for radar. This takes 1 to 10 minutes."}
				}
			}
		}
		if time.Now().After(deadline) {
			return wifiRepairResult{"still_off", "The radio was restarted but is still not broadcasting. Check its channel."}
		}
	}
}

func radioOff(cfg uciConfig, radio, broadcasting string, scheduled map[string]bool) bool {
	return slices.ContainsFunc(offAirNetworks(cfg, broadcasting, scheduled), func(o offAir) bool { return o.Radio == radio })
}

func (a *app) repairPoll() time.Duration {
	if a.repairPollEvery > 0 {
		return a.repairPollEvery
	}
	return 5 * time.Second
}

func (a *app) autoRepairOn(ctx context.Context) bool {
	var off bool
	err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_facts WHERE kind=$1)`, repairOffKind).Scan(&off)
	return err == nil && !off
}

// autoRepair runs after a client poll stored what is on the air. It restarts a radio that
// is silent or was already off at the last poll, at most repairMaxTries times until it is healthy again.
func (a *app) autoRepair(ctx context.Context, deviceID, output string) {
	sections, ok := onAirSections(output)
	if !ok {
		return
	}
	cfg, _, found, err := a.latestSnapshotConfig(ctx, deviceID)
	if err != nil || !found {
		return
	}
	scheduled, err := a.scheduledSSIDs(ctx)
	if err != nil {
		return
	}
	off := offAirNetworks(cfg, strings.Join(sections, "\n"), scheduled)
	var radios []string
	for _, o := range off {
		if !slices.Contains(radios, o.Radio) {
			radios = append(radios, o.Radio)
		}
	}
	// A radio in a radar check is left alone, and its tries are kept until it broadcasts.
	orRadar := strings.Join(append(sections, radarSections(output)...), "\n")
	again := repairCandidates(off, a.repair.observe(deviceID, radios))
	i := slices.IndexFunc(again, func(radio string) bool {
		return radioOff(cfg, radio, orRadar, scheduled) && a.repair.count(deviceID+"|"+radio) < repairMaxTries
	})
	if i < 0 || !a.autoRepairOn(ctx) {
		return
	}
	radio := again[i]
	go func() {
		rctx, cancel := context.WithTimeout(context.Background(), repairVerifyFor+2*time.Minute)
		defer cancel()
		if r := a.repairRadio(rctx, deviceID, radio, "", true); r.Status != "repaired" {
			log.Printf("Wi-Fi repair: device %s radio %s: %s", deviceID, radio, r.Status)
		}
	}()
}

func (a *app) previewWifiRepair(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "repair_wifi") {
		return
	}
	id, radio := r.PathValue("id"), r.URL.Query().Get("radio")
	if !validUUID(id) || !radioNamePattern.MatchString(radio) {
		writeError(w, http.StatusBadRequest, "invalid repair request")
		return
	}
	out, ok := a.readRadio(r.Context(), id)
	macs, known := radioClients(out, radio)
	names := []string{}
	for _, mac := range macs {
		name := a.leaseNames.lookup(mac)
		if name == "" {
			name = mac
		}
		names = append(names, name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"known": ok && known, "clients": names})
}

func (a *app) postWifiRepair(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "repair_wifi") {
		return
	}
	id := r.PathValue("id")
	var in struct {
		Radio string `json:"radio"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || !validUUID(id) || !radioNamePattern.MatchString(in.Radio) {
		writeError(w, http.StatusBadRequest, "invalid repair request")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx, cancel := detachedApplyContext(r.Context())
	defer cancel()
	writeJSON(w, http.StatusOK, a.repairRadio(ctx, id, in.Radio, user.ID, false))
}

func (a *app) getWifiRepairSettings(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_wifi_repair") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"automatic": a.autoRepairOn(r.Context())})
}

func (a *app) putWifiRepairSettings(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_wifi_repair") {
		return
	}
	var in struct {
		Automatic *bool `json:"automatic"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || in.Automatic == nil {
		writeError(w, http.StatusBadRequest, "invalid repair setting")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err == nil {
		defer tx.Rollback(r.Context())
		err = setUserFact(r.Context(), tx, repairOffKind, "all", user.ID, *in.Automatic)
	}
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "wifi_repair.settings", "settings", "wifi_repair", map[string]any{"automatic": *in.Automatic})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the repair setting")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"automatic": *in.Automatic})
}

// wifiHealthRow is the health check's answer about Wi-Fi: is every network that is on also on
// the air. ok is false when the device has no access point network to judge.
func wifiHealthRow(cfg uciConfig, output string, read bool, scheduled map[string]bool) (operationResult, bool) {
	row := operationResult{Name: "wifi_on_air", Label: "Wi-Fi broadcasting", Status: "ok"}
	if len(offAirNetworks(cfg, "", scheduled)) == 0 {
		return row, false
	}
	sections, known := onAirSections(output)
	if !read || !known {
		row.Status, row.Error = "error", "Could not check whether Wi-Fi is broadcasting"
		return row, true
	}
	radar := radarSections(output)
	var off []string
	for _, o := range offAirNetworks(cfg, strings.Join(append(sections, radar...), "\n"), scheduled) {
		name := o.SSID
		if o.Section == "" {
			name = "all networks"
		}
		off = append(off, name+" ("+bandLabel(o.Band)+")")
	}
	switch {
	case len(off) > 0:
		row.Status, row.Error = "error", "Not broadcasting: "+strings.Join(off, ", ")+". Use Repair on Home."
	case len(radar) > 0:
		row.Output = "A radio is waiting for its radar check."
	default:
		row.Output = "Every network that is on is broadcasting."
	}
	return row, true
}

// checkWifiOnAir reads and stores what is on the air, inside a health check's session.
func (a *app) checkWifiOnAir(ctx context.Context, session *deviceSession, deviceID string) (operationResult, string, bool) {
	cfg, _, found, err := a.latestSnapshotConfig(ctx, deviceID)
	if err != nil || !found {
		return operationResult{}, "", false
	}
	scheduled, err := a.scheduledSSIDs(ctx)
	if err != nil {
		return operationResult{}, "", false
	}
	res := session.run(wifiClientsOperation)
	if res.Status == "ok" {
		_ = a.storeOnAir(ctx, deviceID, res.Output)
	}
	row, ok := wifiHealthRow(cfg, res.Output, res.Status == "ok", scheduled)
	row.Duration = res.Duration
	return row, res.Output, ok
}
