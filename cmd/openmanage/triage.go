package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Pillar 11 S7c (docs/guided-care.md): three guided checks that answer "what is wrong?"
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
	// The handler keeps its own copy for the 202 response while the goroutine updates the
	// registry, so the two must not share the steps slice.
	view.Steps = append([]triageStepView(nil), view.Steps...)
	if view.Verdict != nil {
		verdict := *view.Verdict
		view.Verdict = &verdict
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

func newTriageRun(rb triageRunbook, deviceID, deviceName string, now time.Time) (triageRunView, error) {
	id, err := triageRunID()
	if err != nil {
		return triageRunView{}, err
	}
	steps := make([]triageStepView, 0, len(rb.Steps))
	for _, step := range rb.Steps {
		steps = append(steps, triageStepView{Key: step.Key, Label: step.Label, Status: "pending"})
	}
	return triageRunView{
		ID: id, Runbook: rb.ID, Title: rb.Title, Status: "running",
		DeviceID: deviceID, DeviceName: deviceName, StartedAt: now,
		ExpiresAt: now.Add(triageRunTTL), Steps: steps,
	}, nil
}

func triageRunID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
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
	if !require(w, r, "list_triage_runbooks") {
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
	if !require(w, r, "start_triage_run") {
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
	if decodeTriageBody(w, r, &in) != nil {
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
	view, err := newTriageRun(rb, deviceID, deviceName, time.Now())
	if err != nil {
		unlock()
		writeError(w, http.StatusInternalServerError, "could not start the check")
		return
	}
	a.triageRuns.put(view)
	go a.runTriage(view.ID, rb, deviceID, user.ID, unlock)
	writeJSON(w, http.StatusAccepted, view)
}

// decodeTriageBody accepts an empty body as "no fields", so a runbook that needs no target
// can be started with a plain POST.
func decodeTriageBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, triageBodyMax)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("trailing data")
	}
	return nil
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
	if !require(w, r, "get_triage_run") {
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
	released := false
	defer func() {
		if !released {
			unlock()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), triageTimeout)
	defer cancel()
	report := func(key, status, detail string) {
		a.triageRuns.update(runID, time.Now(), func(view *triageRunView) {
			setTriageStep(view, key, status, detail)
		})
	}
	var verdict diagVerdict
	switch rb.ID {
	case "internet_down":
		verdict = a.runInternetDownTriage(ctx, deviceID, report)
	case "wifi_drops":
		verdict = a.runWifiDropsTriage(ctx, report)
	case "device_missing":
		verdict = a.runDeviceMissingTriage(ctx, deviceID, report)
	}
	a.auditTriage(userID, rb.ID, verdict.Code)
	// Free the device before the result is visible, so "check something else" can start at
	// once and the test that sees "done" never races the lock release.
	unlock()
	released = true
	a.triageRuns.update(runID, time.Now(), func(view *triageRunView) {
		view.Status = "done"
		view.Verdict = &verdict
	})
}

// triageUnavailable marks every step that could not run and returns the matching verdict.
func triageUnavailable(report func(string, string, string), keys []string, detail string, verdict diagVerdict) diagVerdict {
	for _, key := range keys {
		report(key, "failed", detail)
	}
	return verdict
}

func (a *app) runInternetDownTriage(ctx context.Context, deviceID string, report func(string, string, string)) diagVerdict {
	keys := []string{"route", "ping", "dns"}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return triageUnavailable(report, keys, "OpenManage could not use the saved login for the router, so this step was not checked.", routerNotReadyVerdict(deviceID, err))
	}
	session, err := openDeviceSession(ctx, target, triageTimeout)
	if err != nil {
		return triageUnavailable(report, keys, "OpenManage could not reach the router, so this step was not checked.", routerUnreachableVerdict())
	}
	defer session.Close()
	return runInternetDownChecks(ctx, session, report)
}

// wifiDropsMinHours is the least hourly history this check trusts before giving an answer.
const wifiDropsMinHours = 6

func (a *app) runWifiDropsTriage(ctx context.Context, report func(string, string, string)) diagVerdict {
	report("history", "running", "")
	now := time.Now()
	var tracking bool
	err := a.db.QueryRow(ctx, `SELECT client_tracking_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&tracking)
	if err != nil {
		report("history", "failed", "The Wi-Fi history settings could not be read.")
		return triageUnavailable(report, []string{"rules"}, "Not checked.", historyUnavailableVerdict())
	}
	if !tracking {
		report("history", "failed", "Client tracking is off, so there is no Wi-Fi history to read.")
		return triageUnavailable(report, []string{"rules"}, "Not checked.", trackingOffVerdict())
	}
	findings, hours, err := a.loadHomeWifiTrouble(ctx, now)
	if err != nil {
		report("history", "failed", "The Wi-Fi history could not be read.")
		return triageUnavailable(report, []string{"rules"}, "Not checked.", historyUnavailableVerdict())
	}
	if hours < wifiDropsMinHours {
		report("history", "ok", "Only "+plural(hours, "hour", "hours")+" of Wi-Fi history is available so far.")
		return triageUnavailable(report, []string{"rules"}, "Not checked.", notEnoughHistoryVerdict())
	}
	report("history", "ok", "Read the last day of Wi-Fi history.")
	report("rules", "running", "")
	verdict := wifiDropsVerdict(findings, now)
	report("rules", "ok", "Compared every device with the usual rules.")
	return verdict
}

func (a *app) runDeviceMissingTriage(ctx context.Context, deviceID string, report func(string, string, string)) diagVerdict {
	report("lookup", "running", "")
	var name, address string
	err := a.db.QueryRow(ctx, `SELECT name,address FROM devices WHERE id=$1`, deviceID).Scan(&name, &address)
	if err != nil {
		report("lookup", "failed", "The device could not be read from OpenManage.")
		return triageUnavailable(report, []string{"reach"}, "Not checked.", diagVerdict{
			Code: "device_unknown", Severity: "warning",
			Text: "The device is no longer in OpenManage. Refresh the page and choose it again.",
		})
	}
	report("lookup", "ok", "Found "+name+" in OpenManage.")

	report("reach", "running", "")
	if !isPrivateDeviceIP(address) {
		report("reach", "failed", "The saved address is not a private network address, so the check was skipped.")
		return diagVerdict{
			Code: "device_address", Severity: "warning",
			Text:   "OpenManage only checks devices on your private network. The saved address for " + name + " is not private, so the check was skipped. Fix its address in OpenManage, then try again.",
			Action: &attentionAction{Kind: "navigate", Path: "/devices/" + deviceID, Label: "Open the device"},
		}
	}
	reach := a.triageReach
	if reach == nil {
		reach = defaultTriageReach
	}
	reachCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	reachable := reach(reachCtx, address) == nil
	if reachable {
		report("reach", "ok", name+" accepted a connection on its management port.")
	} else {
		report("reach", "failed", name+" did not answer on its management port within a few seconds.")
	}
	verdict := deviceMissingVerdict(name, reachable)
	verdict.Action = &attentionAction{Kind: "navigate", Path: "/devices/" + deviceID, Label: "Open the device"}
	return verdict
}

// routerNotReadyVerdict explains a stored-login problem without guessing at cabling. The
// sentinel errors are the same ones health checks map to their own responses.
func routerNotReadyVerdict(deviceID string, err error) diagVerdict {
	text := "OpenManage cannot use the saved login for the router, so it cannot run the check. Open the device, check that it is enrolled, and try again."
	switch {
	case errors.Is(err, errTargetNotEnrolled):
		text = "The router is not enrolled yet, so OpenManage cannot run checks on it. Enroll it first, then try again."
	case errors.Is(err, errTargetKeyUnavailable):
		text = "SSH checks are turned off because the server encryption key is not configured. Set it up, then try again."
	case errors.Is(err, errTargetDecrypt), errors.Is(err, errTargetBadCredential):
		text = "The saved login for the router cannot be read. Enroll it again with the same host-key fingerprint, then try again."
	case errors.Is(err, errTargetNotPrivate):
		text = "OpenManage only runs checks on private network addresses. Fix the router's address in OpenManage, then try again."
	}
	return diagVerdict{
		Code: "router_not_ready", Severity: "warning", Text: text,
		Action: &attentionAction{Kind: "navigate", Path: "/devices/" + deviceID, Label: "Open the router"},
	}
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
func (a *app) loadHomeWifiTrouble(ctx context.Context, now time.Time) ([]homeWifiTrouble, int, error) {
	from := now.Add(-diagWindow)
	labels := map[string]string{}
	lrows, err := a.db.Query(ctx, `SELECT encode(client_key,'hex'), COALESCE(NULLIF(label,''),dhcp_name) FROM wifi_clients WHERE NOT hidden`)
	if err != nil {
		return nil, 0, err
	}
	for lrows.Next() {
		var id, label string
		if err := lrows.Scan(&id, &label); err != nil {
			lrows.Close()
			return nil, 0, err
		}
		labels[id] = label
	}
	lrows.Close()
	if err := lrows.Err(); err != nil {
		return nil, 0, err
	}

	hours := map[string][]diagHour{}
	hourSet := map[time.Time]bool{}
	hrows, err := a.db.Query(ctx, `SELECT encode(h.client_key,'hex'), h.device_id::text, h.hour,
			h.samples, h.connected_samples, h.min_dbm, h.max_dbm, h.histogram
		FROM wifi_signal_hourly h JOIN wifi_clients c ON c.client_key=h.client_key
		WHERE NOT c.hidden AND h.hour >= $1 ORDER BY h.hour`, from)
	if err != nil {
		return nil, 0, err
	}
	for hrows.Next() {
		var id, deviceID string
		var hour time.Time
		var st signalStats
		var hist []int32
		if err := hrows.Scan(&id, &deviceID, &hour, &st.Samples, &st.Connected, &st.Min, &st.Max, &hist); err != nil {
			hrows.Close()
			return nil, 0, err
		}
		for i := 0; i < len(hist) && i < signalBins; i++ {
			st.Hist[i] = int(hist[i])
		}
		hourSet[hour] = true
		hours[id] = append(hours[id], diagHour{DeviceID: deviceID, Hour: hour, Stats: st.summary()})
	}
	hrows.Close()
	if err := hrows.Err(); err != nil {
		return nil, 0, err
	}

	events := map[string][]diagEvent{}
	erows, err := a.db.Query(ctx, `SELECT encode(e.client_key,'hex'), e.kind,
			COALESCE(e.from_device_id::text,''), COALESCE(e.to_device_id::text,''), e.at
		FROM wifi_client_events e JOIN wifi_clients c ON c.client_key=e.client_key
		WHERE NOT c.hidden AND e.at >= $1 ORDER BY e.at`, from)
	if err != nil {
		return nil, 0, err
	}
	for erows.Next() {
		var id string
		var e diagEvent
		if err := erows.Scan(&id, &e.Kind, &e.From, &e.To, &e.At); err != nil {
			erows.Close()
			return nil, 0, err
		}
		events[id] = append(events[id], e)
	}
	erows.Close()
	if err := erows.Err(); err != nil {
		return nil, 0, err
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
	return out, len(hourSet), nil
}
