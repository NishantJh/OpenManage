package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Pillar 11 S7c (docs/updateplan-build.md): three guided checks that answer "what is wrong?"
// with stored facts and a few fixed, read-only device commands. Runs live in memory only,
// expire after ten minutes, and never store raw device output.

const (
	triageRunTTL  = 10 * time.Minute
	triageTimeout = 60 * time.Second
	triageBodyMax = 4 * 1024
)

type triageStepDef struct {
	Key   string
	Label string
}

type triageRunbook struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	NeedsDevice bool   `json:"needs_device"`
	// DeviceRole is the device the check runs against, chosen by the server.
	DeviceRole string          `json:"-"`
	Steps      []triageStepDef `json:"-"`
}

var triageRunbooks = []triageRunbook{
	{
		ID: "internet_down", Title: "The internet is down",
		Description: "Checks the router's internet route, then whether it can reach a public address and look up a name.",
		DeviceRole:  "router",
		Steps: []triageStepDef{
			{Key: "route", Label: "Ask the router for its internet route"},
			{Key: "ping", Label: "Reach a public address"},
			{Key: "dns", Label: "Look up a name"},
		},
	},
	{
		ID: "wifi_drops", Title: "Wi-Fi keeps dropping",
		Description: "Reads the last day of Wi-Fi history and compares every device with the usual rules. Nothing is sent to a device.",
		Steps: []triageStepDef{
			{Key: "history", Label: "Read the last day of Wi-Fi history"},
			{Key: "rules", Label: "Compare each device with the usual rules"},
		},
	},
	{
		ID: "device_missing", Title: "A device is offline",
		Description: "Looks the device up in OpenManage, then tries to reach it on your network.",
		NeedsDevice: true,
		Steps: []triageStepDef{
			{Key: "lookup", Label: "Find the device in OpenManage"},
			{Key: "reach", Label: "Try to reach it on your network"},
		},
	},
}

func triageRunbookByID(id string) (triageRunbook, bool) {
	for _, rb := range triageRunbooks {
		if rb.ID == id {
			return rb, true
		}
	}
	return triageRunbook{}, false
}

type triageStepView struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Status string `json:"status"` // pending, running, ok or failed
	Detail string `json:"detail,omitempty"`
}

type triageRunView struct {
	ID         string           `json:"id"`
	Runbook    string           `json:"runbook"`
	Title      string           `json:"title"`
	Status     string           `json:"status"` // running, done or failed
	DeviceID   string           `json:"device_id,omitempty"`
	DeviceName string           `json:"device_name,omitempty"`
	StartedAt  time.Time        `json:"started_at"`
	ExpiresAt  time.Time        `json:"expires_at"`
	Steps      []triageStepView `json:"steps"`
	Verdict    *diagVerdict     `json:"verdict,omitempty"`
	Detail     string           `json:"detail,omitempty"`
}

type triageRegistry struct {
	mu   sync.Mutex
	runs map[string]triageRunView
}

func (g *triageRegistry) put(view triageRunView) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.runs == nil {
		g.runs = map[string]triageRunView{}
	}
	g.runs[view.ID] = view
}

func (g *triageRegistry) update(id string, now time.Time, fn func(*triageRunView)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneLocked(now)
	view, ok := g.runs[id]
	if !ok {
		return
	}
	fn(&view)
	g.runs[id] = view
}

func (g *triageRegistry) get(id string, now time.Time) (triageRunView, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneLocked(now)
	view, ok := g.runs[id]
	if !ok {
		return triageRunView{}, false
	}
	view.Steps = append([]triageStepView(nil), view.Steps...)
	if view.Verdict != nil {
		verdict := *view.Verdict
		view.Verdict = &verdict
	}
	return view, true
}

func (g *triageRegistry) pruneLocked(now time.Time) {
	for id, view := range g.runs {
		if !view.ExpiresAt.After(now) {
			delete(g.runs, id)
		}
	}
}

func newTriageRun(rb triageRunbook, deviceID, deviceName string, now time.Time) triageRunView {
	steps := make([]triageStepView, 0, len(rb.Steps))
	for _, step := range rb.Steps {
		steps = append(steps, triageStepView{Key: step.Key, Label: step.Label, Status: "pending"})
	}
	return triageRunView{
		ID: triageRunID(), Runbook: rb.ID, Title: rb.Title, Status: "running",
		DeviceID: deviceID, DeviceName: deviceName, StartedAt: now,
		ExpiresAt: now.Add(triageRunTTL), Steps: steps,
	}
}

func triageRunID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(b)
}

func setTriageStep(view *triageRunView, key, status, detail string) {
	for i := range view.Steps {
		if view.Steps[i].Key == key {
			view.Steps[i].Status = status
			view.Steps[i].Detail = detail
			return
		}
	}
}

type triageDeviceView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Status string `json:"status"`
}

type triageCatalog struct {
	Runbooks []triageRunbook    `json:"runbooks"`
	Devices  []triageDeviceView `json:"devices"`
}

// listTriageRunbooks serves GET /api/triage/runbooks.
func (a *app) listTriageRunbooks(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	out := triageCatalog{Runbooks: triageRunbooks, Devices: []triageDeviceView{}}
	rows, err := a.db.Query(r.Context(), `SELECT id::text,name,role,status FROM devices ORDER BY role DESC, name`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list devices")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var d triageDeviceView
		if err := rows.Scan(&d.ID, &d.Name, &d.Role, &d.Status); err != nil {
			writeError(w, http.StatusInternalServerError, "could not list devices")
			return
		}
		out.Devices = append(out.Devices, d)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not list devices")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// startTriageRun serves POST /api/triage/runbooks/{id}/run.
func (a *app) startTriageRun(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	rb, ok := triageRunbookByID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "check not found")
		return
	}
	var in struct {
		DeviceID string `json:"device_id"`
	}
	if decodeJSONBody(w, r, triageBodyMax, &in) != nil {
		writeError(w, http.StatusBadRequest, "invalid check request")
		return
	}
	deviceID, deviceName, status, msg := a.resolveTriageTarget(r.Context(), rb, in.DeviceID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	lockKey := deviceID
	if lockKey == "" {
		lockKey = "home"
	}
	unlock, ok := a.triageLocks.tryLock(lockKey)
	if !ok {
		writeError(w, http.StatusConflict, "a check is already running for that device")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	view := newTriageRun(rb, deviceID, deviceName, time.Now())
	a.triageRuns.put(view)
	go a.runTriage(view.ID, rb, deviceID, user.ID, unlock)
	writeJSON(w, http.StatusAccepted, view)
}

func (a *app) resolveTriageTarget(ctx context.Context, rb triageRunbook, requested string) (string, string, int, string) {
	switch {
	case rb.NeedsDevice:
		if !validUUID(requested) {
			return "", "", http.StatusBadRequest, "choose a device"
		}
		var name string
		err := a.db.QueryRow(ctx, `SELECT name FROM devices WHERE id=$1`, requested).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", http.StatusNotFound, "device not found"
		}
		if err != nil {
			return "", "", http.StatusInternalServerError, "could not read the device"
		}
		return requested, name, 0, ""
	case rb.DeviceRole != "":
		var id, name string
		err := a.db.QueryRow(ctx, `SELECT id::text,name FROM devices WHERE role=$1 ORDER BY name LIMIT 1`, rb.DeviceRole).Scan(&id, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", http.StatusConflict, "add your router before running this check"
		}
		if err != nil {
			return "", "", http.StatusInternalServerError, "could not read the " + rb.DeviceRole
		}
		return id, name, 0, ""
	}
	return "", "", 0, ""
}

// getTriageRun serves GET /api/triage/runs/{id}. Results are memory only.
func (a *app) getTriageRun(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	view, ok := a.triageRuns.get(r.PathValue("id"), time.Now())
	if !ok {
		writeError(w, http.StatusNotFound, "check not found or expired")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *app) runTriage(runID string, rb triageRunbook, deviceID, userID string, unlock func()) {
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), triageTimeout)
	defer cancel()
	report := func(key, status, detail string) {
		a.triageRuns.update(runID, time.Now(), func(view *triageRunView) {
			setTriageStep(view, key, status, detail)
		})
	}
	verdict := diagVerdict{}
	switch rb.ID {
	case "internet_down":
		verdict = a.runInternetDownTriage(ctx, deviceID, report)
	case "wifi_drops":
		verdict = a.runWifiDropsTriage(ctx, report)
	case "device_missing":
		var failed bool
		verdict, failed = a.runDeviceMissingTriage(ctx, deviceID, report)
		if failed {
			a.auditTriage(userID, rb.ID, "error")
			return
		}
	}
	a.triageRuns.update(runID, time.Now(), func(view *triageRunView) {
		view.Status = "done"
		view.Verdict = &verdict
	})
	a.auditTriage(userID, rb.ID, verdict.Code)
}

func (a *app) runInternetDownTriage(ctx context.Context, deviceID string, report func(string, string, string)) diagVerdict {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err == nil {
		var session *deviceSession
		session, err = openDeviceSession(ctx, target, triageTimeout)
		if err == nil {
			defer session.Close()
			return runInternetDownChecks(ctx, session, report)
		}
	}
	detail := "OpenManage could not reach the router, so this step was not checked."
	for _, key := range []string{"route", "ping", "dns"} {
		report(key, "failed", detail)
	}
	return routerUnreachableVerdict()
}

func (a *app) runWifiDropsTriage(ctx context.Context, report func(string, string, string)) diagVerdict {
	report("history", "running", "")
	now := time.Now()
	findings, err := a.loadHomeWifiTrouble(ctx, now)
	if err != nil {
		report("history", "failed", "The Wi-Fi history could not be read.")
		return diagVerdict{
			Code: "history_unavailable", Severity: "note",
			Text: "OpenManage could not read the Wi-Fi history just now. Try the check again in a moment.",
		}
	}
	report("history", "ok", "Read the last day of Wi-Fi history.")
	report("rules", "running", "")
	verdict := wifiDropsVerdict(findings, now)
	report("rules", "ok", "Compared every device with the usual rules.")
	return verdict
}

func (a *app) runDeviceMissingTriage(ctx context.Context, deviceID string, report func(string, string, string)) (diagVerdict, bool) {
	report("lookup", "running", "")
	var name, address string
	err := a.db.QueryRow(ctx, `SELECT name,address FROM devices WHERE id=$1`, deviceID).Scan(&name, &address)
	if err != nil {
		report("lookup", "failed", "The device could not be read from OpenManage.")
		return diagVerdict{
			Code: "device_unknown", Severity: "warning",
			Text: "The device is no longer in OpenManage. Refresh the page and choose it again.",
		}, true
	}
	report("lookup", "ok", "Found "+name+" in OpenManage.")

	report("reach", "running", "")
	if !isPrivateDeviceIP(address) {
		report("reach", "failed", "The saved address is not a private network address, so the check was skipped.")
		return diagVerdict{
			Code: "device_address", Severity: "warning",
			Text:   "OpenManage only checks devices on your private network. The saved address for " + name + " is not private, so the check was skipped. Fix its address in OpenManage, then try again.",
			Action: &attentionAction{Kind: "navigate", Path: "/devices/" + deviceID, Label: "Open the device"},
		}, false
	}
	reach := a.triageReach
	if reach == nil {
		reach = defaultTriageReach
	}
	reachCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	reachable := reach(reachCtx, address) == nil
	if reachable {
		report("reach", "ok", name+" accepted a connection.")
	} else {
		report("reach", "failed", name+" did not answer within a few seconds.")
	}
	verdict := deviceMissingVerdict(name, reachable)
	verdict.Action = &attentionAction{Kind: "navigate", Path: "/devices/" + deviceID, Label: "Open the device"}
	return verdict, false
}

// auditTriage records the runbook and the verdict code only; step details and device output
// stay out of the audit log.
func (a *app) auditTriage(userID, runbook, code string) {
	if userID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if err := insertAuditEvent(ctx, tx, userID, "triage.run", "triage", runbook,
		map[string]any{"runbook": runbook, "verdict": code}); err != nil {
		return
	}
	_ = tx.Commit(ctx)
}

// loadHomeWifiTrouble applies the S7a per-client rules to every client with data in the last
// day, using the same hourly summaries and association events.
func (a *app) loadHomeWifiTrouble(ctx context.Context, now time.Time) ([]homeWifiTrouble, error) {
	from := now.Add(-diagWindow)
	labels := map[string]string{}
	lrows, err := a.db.Query(ctx, `SELECT encode(client_key,'hex'), COALESCE(NULLIF(label,''),dhcp_name) FROM wifi_clients`)
	if err != nil {
		return nil, err
	}
	for lrows.Next() {
		var id, label string
		if err := lrows.Scan(&id, &label); err != nil {
			lrows.Close()
			return nil, err
		}
		labels[id] = label
	}
	lrows.Close()
	if err := lrows.Err(); err != nil {
		return nil, err
	}

	hours := map[string][]diagHour{}
	hrows, err := a.db.Query(ctx, `SELECT encode(client_key,'hex'), device_id::text, hour,
			samples, connected_samples, min_dbm, max_dbm, histogram
		FROM wifi_signal_hourly WHERE hour >= $1 ORDER BY hour`, from)
	if err != nil {
		return nil, err
	}
	for hrows.Next() {
		var id, deviceID string
		var hour time.Time
		var st signalStats
		var hist []int32
		if err := hrows.Scan(&id, &deviceID, &hour, &st.Samples, &st.Connected, &st.Min, &st.Max, &hist); err != nil {
			hrows.Close()
			return nil, err
		}
		for i := 0; i < len(hist) && i < signalBins; i++ {
			st.Hist[i] = int(hist[i])
		}
		hours[id] = append(hours[id], diagHour{DeviceID: deviceID, Hour: hour, Stats: st.summary()})
	}
	hrows.Close()
	if err := hrows.Err(); err != nil {
		return nil, err
	}

	events := map[string][]diagEvent{}
	erows, err := a.db.Query(ctx, `SELECT encode(client_key,'hex'), kind,
			COALESCE(from_device_id::text,''), COALESCE(to_device_id::text,''), at
		FROM wifi_client_events WHERE at >= $1 ORDER BY at`, from)
	if err != nil {
		return nil, err
	}
	for erows.Next() {
		var id string
		var e diagEvent
		if err := erows.Scan(&id, &e.Kind, &e.From, &e.To, &e.At); err != nil {
			erows.Close()
			return nil, err
		}
		events[id] = append(events[id], e)
	}
	erows.Close()
	if err := erows.Err(); err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(hours)+len(events))
	seen := map[string]bool{}
	for id := range hours {
		seen[id] = true
		ids = append(ids, id)
	}
	for id := range events {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	out := []homeWifiTrouble{}
	for _, id := range ids {
		clientEvents := events[id]
		input := diagInput{
			Hours: hours[id], Connected: true,
			Disconnects24h: countDrops(clientEvents, from),
			PingPong24h:    countBounces(diagRoams(clientEvents, from)),
		}
		verdicts := []diagVerdict{}
		for _, v := range diagnoseClient(input, now) {
			if v.Code == "ok" || v.Code == "no_lease" {
				continue
			}
			verdicts = append(verdicts, v)
		}
		if len(verdicts) > 0 {
			out = append(out, homeWifiTrouble{Label: labels[id], Verdicts: verdicts})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := 9, 9
		for _, v := range out[i].Verdicts {
			if r := attentionSeverityRank(v.Severity); r < ri {
				ri = r
			}
		}
		for _, v := range out[j].Verdicts {
			if r := attentionSeverityRank(v.Severity); r < rj {
				rj = r
			}
		}
		if ri != rj {
			return ri < rj
		}
		return out[i].Label < out[j].Label
	})
	return out, nil
}
