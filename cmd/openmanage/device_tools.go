package main

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// L23: typed diagnostics and "Find this device". Every command is fixed on the server;
// the only browser-provided value is a target that is checked here and again by a case
// pattern on the device, then passed on stdin. Nothing is stored except the audit event.

const (
	deviceToolTimeout = 20 * time.Second
	deviceToolLimit   = 32 * 1024
	toolRunsPerMinute = 10
	locateSeconds     = 30
)

// toolTargetPattern accepts an IPv4/IPv6 literal or a hostname: letters, digits, dots,
// hyphens, underscores and colons, never starting with a separator. It deliberately
// rejects spaces, quotes, slashes and every shell metacharacter.
var toolTargetPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._:-]{0,251}[A-Za-z0-9])?$`)

const toolTargetGate = `case "$t" in ""|*[!A-Za-z0-9._:-]*) exit 2 ;; esac; `

func deviceToolOperation(name, label, command string) operation {
	return operation{
		Name: name, Label: label, Class: operationRead, Roles: rolesOperate,
		Timeout: deviceToolTimeout, OutputLimit: deviceToolLimit, Audit: auditBestEffort,
		command: `read -r p && t=$(printf '%s' "$p" | jsonfilter -e '@.target' 2>/dev/null) && ` +
			toolTargetGate + command,
	}
}

var deviceToolOperations = map[string]operation{
	"ping":       deviceToolOperation("tool_ping", "Ping a device", `ping -c 4 -W 2 "$t"`),
	"traceroute": deviceToolOperation("tool_traceroute", "Trace a route", `traceroute -n -w 2 -q 1 -m 15 "$t"`),
	"host":       deviceToolOperation("tool_host", "Look up a name", `nslookup "$t"`),
}

// toolRuns limits diagnostics per user. The key is the user ID, so two administrators do
// not share one budget and a browser tab cannot flood a device.
var toolRuns = newSendRateLimiter(toolRunsPerMinute, time.Minute)

func validToolTarget(target string) bool {
	return len(target) > 0 && len(target) <= 253 && toolTargetPattern.MatchString(target)
}

// allowToolRun spends one of the user's diagnostic runs, or answers 429.
func allowToolRun(w http.ResponseWriter, r *http.Request) bool {
	user := r.Context().Value(userContextKey).(authUser)
	allowed, retryAfter := toolRuns.allow(user.ID, time.Now())
	if allowed {
		return true
	}
	secs := max(int(retryAfter.Seconds()+0.5), 1)
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeError(w, http.StatusTooManyRequests, "too many diagnostics; wait a moment and try again")
	return false
}

// runDeviceTool serves POST /api/devices/{id}/tools. The target is audited before the
// command runs, and a failed audit stops it.
func (a *app) runDeviceTool(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_device_tool") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	var in struct {
		Tool   string `json:"tool"`
		Target string `json:"target"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	op, ok := deviceToolOperations[in.Tool]
	if !ok {
		writeError(w, http.StatusBadRequest, "choose ping, traceroute or host")
		return
	}
	in.Target = strings.TrimSpace(in.Target)
	if !validToolTarget(in.Target) {
		writeError(w, http.StatusBadRequest, "enter an address or host name (letters, digits, dots, hyphens or colons)")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if !allowToolRun(w, r) {
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if !a.recordToolRun(r.Context(), user.ID, deviceID, in.Tool, in.Target, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the target in the audit log; nothing was run")
		return
	}
	session, err := openDeviceSession(r.Context(), target, deviceToolTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	res := session.runReadInput(op, map[string]string{"target": in.Target})
	outcome := "success"
	if res.Status != "ok" {
		outcome = "failed"
	}
	// The target is already audited at "started", so a missing outcome row is not fatal.
	_ = a.recordToolRun(r.Context(), user.ID, deviceID, in.Tool, in.Target, outcome, res.Error)
	if res.Status != "ok" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": res.Error})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tool":   in.Tool,
		"target": in.Target,
		"output": scrubStatusText(res.Output),
		"ran_at": time.Now().UTC(),
	})
}

// recordToolRun writes one secret-free audit row for a diagnostic or locate attempt.
func (a *app) recordToolRun(ctx context.Context, userID, deviceID, action, target, outcome, reason string) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return false
	}
	defer tx.Rollback(ctx)
	if err = insertAuditEvent(ctx, tx, userID, "device.tool."+action, "device", deviceID,
		map[string]string{"target": target, "outcome": outcome, "reason": reason}); err != nil {
		return false
	}
	return tx.Commit(ctx) == nil
}

// locateRestoreState holds the LED state read before "Find this device" switches the LED
// to timer, so both the 30 s device-side restore and Stop can put back trigger, brightness
// (when trigger is none) and multi_intensity (when present).
type locateRestoreState struct {
	Trigger        string
	Brightness     string
	MultiIntensity string
}

var (
	locateNamePattern      = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
	locateBriPattern       = regexp.MustCompile(`^[0-9]{1,5}$`)
	locateIntensityPattern = regexp.MustCompile(`^[0-9]+( [0-9]+)*$`)
)

// locateRestores remembers the LED state each device had before "Find this device" replaced
// it with timer, so Stop can put it back without a second read. In memory only: the device
// itself restores the state after locateSeconds.
var locateRestores = struct {
	sync.Mutex
	byDevice map[string]locateRestoreState
}{byDevice: map[string]locateRestoreState{}}

var locateStartOperation = operation{
	Name: "locate_led_start", Label: "Blink the status light", Class: operationWrite, Roles: rolesOperate,
	Timeout: 15 * time.Second, OutputLimit: 1024, Audit: auditTransactional,
	command: `read -r p && l=$(printf '%s' "$p" | jsonfilter -e '@.led' 2>/dev/null) && ` +
		`case "$l" in ""|*[!A-Za-z0-9_.:-]*) exit 2 ;; esac; d="/sys/class/leds/$l"; [ -d "$d" ] || exit 2; ` +
		`cur=$(sed -n 's/.*\[\(.*\)\].*/\1/p' "$d/trigger" 2>/dev/null); cur=${cur:-none}; ` +
		`bri=$(tr -cd '0-9' < "$d/brightness" 2>/dev/null); ` +
		`mi=""; [ -f "$d/multi_intensity" ] && mi=$(tr -cd '0-9 ' < "$d/multi_intensity" 2>/dev/null | sed 's/^ *//;s/ *$//;s/  */ /g'); ` +
		`echo "previous=$cur"; [ -n "$bri" ] && echo "brightness=$bri"; [ -n "$mi" ] && echo "multi_intensity=$mi"; ` +
		`echo timer > "$d/trigger" && echo 200 > "$d/delay_on" && echo 200 > "$d/delay_off" && ` +
		`{ (sleep ` + strconv.Itoa(locateSeconds) + `; echo "$cur" > "$d/trigger"; if [ "$cur" = "none" ]; then [ -n "$mi" ] && [ -f "$d/multi_intensity" ] && echo "$mi" > "$d/multi_intensity"; [ -n "$bri" ] && echo "$bri" > "$d/brightness"; fi) >/dev/null 2>&1 & } ; true`,
}

// stopLocateOperation restores one known trigger, plus multi_intensity (if present) and
// brightness when the trigger is none. Every field is checked in Go and in the shell case.
var stopLocateOperation = operation{
	Name: "locate_led_stop", Label: "Restore the status light", Class: operationWrite, Roles: rolesOperate,
	Timeout: 10 * time.Second, OutputLimit: 1024, Audit: auditTransactional,
	command: `read -r p && l=$(printf '%s' "$p" | jsonfilter -e '@.led' 2>/dev/null) && ` +
		`t=$(printf '%s' "$p" | jsonfilter -e '@.trigger' 2>/dev/null) && ` +
		`bri=$(printf '%s' "$p" | jsonfilter -e '@.brightness' 2>/dev/null); ` +
		`mi=$(printf '%s' "$p" | jsonfilter -e '@.multi_intensity' 2>/dev/null); ` +
		`case "$l" in ""|*[!A-Za-z0-9_.:-]*) exit 2 ;; esac; ` +
		`case "$t" in ""|*[!A-Za-z0-9_.:-]*) exit 2 ;; esac; ` +
		`case "$bri" in *[!0-9]*) exit 2 ;; esac; ` +
		`case "$mi" in *[!0-9\ ]*) exit 2 ;; esac; ` +
		`d="/sys/class/leds/$l"; [ -d "$d" ] || exit 2; ` +
		`echo "$t" > "$d/trigger" && ` +
		`{ if [ "$t" = "none" ]; then { [ -z "$mi" ] || [ ! -f "$d/multi_intensity" ] || echo "$mi" > "$d/multi_intensity"; } && { [ -z "$bri" ] || echo "$bri" > "$d/brightness"; }; fi; } && echo restored`,
}

// deviceCapabilitiesHandler exposes what the stored facts let this device do, so the Tools
// tab can hide "Find this device" when no LED path has been read yet.
func (a *app) deviceCapabilitiesHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_capabilities") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	caps, err := a.loadCapabilities(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the device capabilities")
		return
	}
	writeJSON(w, http.StatusOK, caps)
}

// locateDevice serves POST /api/devices/{id}/locate. Start blinks the stored LED for
// locateSeconds; Stop restores the trigger captured at start.
func (a *app) locateDevice(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "locate_device") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	var in struct {
		Stop bool `json:"stop"`
	}
	if err := decodeJSONBody(w, r, 2*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	caps, err := a.loadCapabilities(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the device capabilities")
		return
	}
	if caps.LocateLED == "" {
		writeError(w, http.StatusConflict, "this device has no stored status light yet; run a refresh first")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if in.Stop {
		locateRestores.Lock()
		prev := locateRestores.byDevice[deviceID]
		locateRestores.Unlock()
		if prev.Trigger == "" {
			writeError(w, http.StatusConflict, "the 30 second timer already restored the light")
			return
		}
		if !locateNamePattern.MatchString(caps.LocateLED) || !locateNamePattern.MatchString(prev.Trigger) ||
			(prev.Brightness != "" && !locateBriPattern.MatchString(prev.Brightness)) ||
			(prev.MultiIntensity != "" && !locateIntensityPattern.MatchString(prev.MultiIntensity)) {
			writeError(w, http.StatusConflict, "stored status light state is not valid")
			return
		}
		release, busy, err := claimDirectOp(r.Context(), a.db, deviceID, "locate")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not check the device")
			return
		}
		if busy != "" {
			writeError(w, http.StatusConflict, "the device is busy ("+busy+"); stop it again when that finishes")
			return
		}
		defer release()
		target, err := a.loadDeviceTarget(r.Context(), deviceID)
		if err != nil {
			status, msg := targetError(err)
			writeError(w, status, msg)
			return
		}
		if !a.recordToolRun(r.Context(), user.ID, deviceID, "locate_stop", caps.LocateLED, "started", "") {
			writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
			return
		}
		session, err := openDeviceSession(r.Context(), target, 15*time.Second)
		if err != nil {
			status, msg := targetError(err)
			writeError(w, status, msg)
			return
		}
		defer session.Close()
		payload := map[string]string{"led": caps.LocateLED, "trigger": prev.Trigger}
		if prev.Brightness != "" {
			payload["brightness"] = prev.Brightness
		}
		if prev.MultiIntensity != "" {
			payload["multi_intensity"] = prev.MultiIntensity
		}
		res := session.runWrite(stopLocateOperation, payload)
		if res.Status != "ok" {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "could not stop the status light"})
			return
		}
		locateRestores.Lock()
		delete(locateRestores.byDevice, deviceID)
		locateRestores.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"led": caps.LocateLED, "stopped": true})
		return
	}
	release, busy, err := claimDirectOp(r.Context(), a.db, deviceID, "locate")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the device")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, "the device is busy ("+busy+"); find it again when that finishes")
		return
	}
	defer release()
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if !a.recordToolRun(r.Context(), user.ID, deviceID, "locate", caps.LocateLED, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	session, err := openDeviceSession(r.Context(), target, 15*time.Second)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	res := session.runWrite(locateStartOperation, map[string]string{"led": caps.LocateLED})
	if res.Status != "ok" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "could not blink the status light"})
		return
	}
	prev := parseLocateRestore(res.Output)
	if prev.Trigger != "" {
		locateRestores.Lock()
		locateRestores.byDevice[deviceID] = prev
		locateRestores.Unlock()
	}
	writeJSON(w, http.StatusOK, map[string]any{"led": caps.LocateLED, "seconds": locateSeconds})
}

// parseLocateRestore reads trigger, brightness and multi_intensity printed by locateStartOperation.
// Every value is validated against its fixed pattern; invalid values are dropped.
func parseLocateRestore(out string) locateRestoreState {
	var st locateRestoreState
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "previous="); ok && locateNamePattern.MatchString(v) {
			st.Trigger = v
		} else if v, ok := strings.CutPrefix(line, "brightness="); ok && locateBriPattern.MatchString(v) {
			st.Brightness = v
		} else if v, ok := strings.CutPrefix(line, "multi_intensity="); ok && len(v) <= 64 && locateIntensityPattern.MatchString(v) {
			st.MultiIntensity = v
		}
	}
	return st
}
