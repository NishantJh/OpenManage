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
	if allowed, retryAfter := toolRuns.allow(user.ID, time.Now()); !allowed {
		secs := int(retryAfter.Seconds() + 0.5)
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "too many diagnostics; wait a moment and try again")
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

// locateRestores remembers the trigger each device had before "Find this device" replaced
// it with timer, so Stop can put it back without a second read. In memory only: the device
// itself restores the trigger after locateSeconds.
var locateRestores = struct {
	sync.Mutex
	byDevice map[string]string
}{byDevice: map[string]string{}}

var locateStartOperation = operation{
	Name: "locate_led_start", Label: "Blink the status light", Class: operationWrite, Roles: rolesOperate,
	Timeout: 15 * time.Second, OutputLimit: 1024, Audit: auditTransactional,
	command: `read -r p && l=$(printf '%s' "$p" | jsonfilter -e '@.led' 2>/dev/null) && ` +
		`case "$l" in ""|*[!A-Za-z0-9_.:-]*) exit 2 ;; esac; d="/sys/class/leds/$l"; [ -d "$d" ] || exit 2; ` +
		`cur=$(sed -n 's/.*\[\(.*\)\].*/\1/p' "$d/trigger" 2>/dev/null); echo "previous=${cur:-none}"; ` +
		`echo timer > "$d/trigger" && echo 200 > "$d/delay_on" && echo 200 > "$d/delay_off" && ` +
		`{ [ -n "$cur" ] && (sleep ` + strconv.Itoa(locateSeconds) + `; echo "$cur" > "$d/trigger") >/dev/null 2>&1 & } ; true`,
}

// stopLocateOperation restores one known trigger. The name is checked twice: in Go and in
// the fixed case pattern.
var stopLocateOperation = operation{
	Name: "locate_led_stop", Label: "Restore the status light", Class: operationWrite, Roles: rolesOperate,
	Timeout: 10 * time.Second, OutputLimit: 1024, Audit: auditTransactional,
	command: `read -r p && l=$(printf '%s' "$p" | jsonfilter -e '@.led' 2>/dev/null) && ` +
		`t=$(printf '%s' "$p" | jsonfilter -e '@.trigger' 2>/dev/null) && ` +
		`case "$l$t" in ""|*[!A-Za-z0-9_.:-]*) exit 2 ;; esac; ` +
		`d="/sys/class/leds/$l"; [ -n "$t" ] && echo "$t" > "$d/trigger" && echo restored`,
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
		if prev == "" {
			writeError(w, http.StatusConflict, "the 30 second timer already restored the light")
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
		res := session.runWrite(stopLocateOperation, map[string]string{"led": caps.LocateLED, "trigger": prev})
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
	prev := parseLocatePrevious(res.Output)
	if prev != "" && prev != "none" {
		locateRestores.Lock()
		locateRestores.byDevice[deviceID] = prev
		locateRestores.Unlock()
	}
	writeJSON(w, http.StatusOK, map[string]any{"led": caps.LocateLED, "seconds": locateSeconds})
}

// parseLocatePrevious reads the trigger name printed by the start operation.
func parseLocatePrevious(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "previous="); ok {
			return v
		}
	}
	return ""
}
