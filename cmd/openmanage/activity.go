package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Live activity log: the commands OpenManage runs on each device, newest last. It is
// in memory only (lost on restart, nothing stored in PostgreSQL) and records just the
// operation label, the fixed command text, the outcome and the duration. Stdin (which
// carries write parameters and uploaded archives) and stdout/stderr are never recorded.
// Command text is redacted defensively in case a future operation embeds a secret.

const (
	activityPerDevice   = 100
	activityMaxDevices  = 500
	activityCommandSize = 300
)

type activityEntry struct {
	Seq      int64     `json:"seq"`
	Time     time.Time `json:"time"`
	Label    string    `json:"label"`
	Class    string    `json:"class"`
	Command  string    `json:"command"`
	Status   string    `json:"status"` // running, ok, error
	Error    string    `json:"error,omitempty"`
	Duration int64     `json:"duration_ms"`
}

type activityLog struct {
	mu      sync.Mutex
	seq     int64
	devices map[string][]activityEntry
}

var deviceActivity = &activityLog{devices: map[string][]activityEntry{}}

var activitySecretPattern = regexp.MustCompile(`(?i)((?:pass(?:word|wd)?|psk|key|secret|token|auth\w*)\s*[=:]\s*)('[^']*'|"[^"]*"|\S+)`)

func redactCommand(command string) string {
	command = activitySecretPattern.ReplaceAllString(command, "${1}[redacted]")
	command = strings.Join(strings.Fields(command), " ")
	if len(command) > activityCommandSize {
		command = command[:activityCommandSize] + "…"
	}
	return command
}

// start records a command as running and returns its sequence number.
func (l *activityLog) start(deviceID string, op operation) int64 {
	if deviceID == "" {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.devices[deviceID]; !ok && len(l.devices) >= activityMaxDevices {
		return 0
	}
	l.seq++
	entries := append(l.devices[deviceID], activityEntry{
		Seq: l.seq, Time: time.Now().UTC(), Label: op.Label, Class: string(op.Class),
		Command: redactCommand(op.command), Status: "running",
	})
	if len(entries) > activityPerDevice {
		entries = append([]activityEntry(nil), entries[len(entries)-activityPerDevice:]...)
	}
	l.devices[deviceID] = entries
	return l.seq
}

func (l *activityLog) finish(deviceID string, seq int64, result operationResult) {
	if seq == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	entries := l.devices[deviceID]
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Seq == seq {
			entries[i].Status, entries[i].Error, entries[i].Duration = result.Status, result.Error, result.Duration
			return
		}
	}
}

func (l *activityLog) since(deviceID string, after int64) []activityEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []activityEntry{}
	for _, e := range l.devices[deviceID] {
		if e.Seq > after {
			out = append(out, e)
		}
	}
	return out
}

func (a *app) deviceActivity(w http.ResponseWriter, r *http.Request) {
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !requireAnyRole(w, r, "admin", "operator", "readonly") {
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(deviceActivity.since(deviceID, after))
}
