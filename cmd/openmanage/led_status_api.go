package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Status light API and poll hook (docs/dev/design/led-status.md). Opt-in per device. The page
// reads only stored facts; the poll that already holds an SSH session judges the state and
// re-applies the light when it differs, which is also how the light comes back after a reboot.

type ledOriginal struct {
	LED        string `json:"led"`
	Trigger    string `json:"trigger"`
	Brightness int    `json:"brightness"`
}

type ledConfig struct {
	Enabled       bool
	GroupKey      string
	Judge         string
	Mapping       ledMapping // nil = the preset
	Originals     []ledOriginal
	LastState     string
	LastAppliedAt *time.Time
}

func (a *app) loadLEDConfig(ctx context.Context, deviceID string) (ledConfig, error) {
	var c ledConfig
	var mapping, originals []byte
	err := a.db.QueryRow(ctx, `SELECT enabled, group_key, judge, mapping, originals, last_state, last_applied_at
		FROM led_status WHERE device_id=$1`, deviceID).Scan(&c.Enabled, &c.GroupKey, &c.Judge, &mapping, &originals, &c.LastState, &c.LastAppliedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ledConfig{Judge: "internet"}, nil
	}
	if err != nil {
		return ledConfig{}, err
	}
	if len(mapping) > 0 && string(mapping) != "null" {
		_ = json.Unmarshal(mapping, &c.Mapping)
		if !validLEDMapping(c.Mapping) {
			c.Mapping = nil
		}
	}
	_ = json.Unmarshal(originals, &c.Originals)
	return c, nil
}

func (a *app) loadLEDUnits(ctx context.Context, deviceID string) ([]ledUnit, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	recs, err := loadDeviceRecords(ctx, tx, deviceID, func(c, e string) bool { return c == "device" && e == entityLED })
	if err != nil {
		return nil, err
	}
	return ledUnitsFromRecords(recs), nil
}

// loadLightState reads the judged state the poll stored ("" when none yet).
func (a *app) loadLightState(ctx context.Context, deviceID string) (state, otherService string) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "", ""
	}
	defer tx.Rollback(ctx)
	recs, err := loadDeviceRecords(ctx, tx, deviceID, func(c, e string) bool { return c == "device" && e == entityLightState })
	if err != nil || len(recs) == 0 {
		return "", ""
	}
	return recs[0].Fields["state"], recs[0].Fields["led_service"]
}

type ledStateView struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Help    string   `json:"help"`
	Color   string   `json:"color"`
	Pattern string   `json:"pattern"`
	Approx  bool     `json:"approx"`
	Lit     []string `json:"lit"`
}

type ledGroupView struct {
	Key        string   `json:"key"`
	LEDs       []string `json:"leds"`
	Colors     []string `json:"colors"`
	CanColor   bool     `json:"can_color"`
	CanBlink   bool     `json:"can_blink"`
	CanBreathe bool     `json:"can_breathe"`
}

type ledStatusView struct {
	Available     bool           `json:"available"`
	Reason        string         `json:"reason,omitempty"`
	Enabled       bool           `json:"enabled"`
	Group         string         `json:"group"`
	Groups        []ledGroupView `json:"groups"`
	Judge         string         `json:"judge"`
	Custom        bool           `json:"custom"`
	States        []ledStateView `json:"states"`
	Colors        []string       `json:"colors"`
	Patterns      []string       `json:"patterns"`
	CurrentState  string         `json:"current_state,omitempty"`
	OtherService  string         `json:"other_service,omitempty"`
	LastAppliedAt *time.Time     `json:"last_applied_at,omitempty"`
}

// buildLEDView is pure: stored LEDs and the saved choice in, the page model out.
func buildLEDView(units []ledUnit, c ledConfig) ledStatusView {
	v := ledStatusView{Groups: []ledGroupView{}, States: []ledStateView{}, Colors: ledColors, Patterns: ledPatterns, Judge: c.Judge, Enabled: c.Enabled}
	if v.Judge == "" {
		v.Judge = "internet"
	}
	groups := ledGroups(units)
	if len(groups) == 0 {
		v.Reason = "OpenManage has not found a status light on this device yet. Refresh the device once, then try again."
		return v
	}
	v.Available = true
	for _, g := range groups {
		gv := ledGroupView{Key: g.Key, Colors: g.Colors, CanColor: g.CanColor, CanBlink: g.CanBlink, CanBreathe: g.CanBreathe, LEDs: []string{}}
		if gv.Colors == nil {
			gv.Colors = []string{}
		}
		for _, u := range g.LEDs {
			gv.LEDs = append(gv.LEDs, u.Name)
		}
		v.Groups = append(v.Groups, gv)
	}
	g, _ := pickLEDGroup(groups, c.GroupKey)
	v.Group, v.Custom, v.CurrentState, v.LastAppliedAt = g.Key, c.Mapping != nil, c.LastState, c.LastAppliedAt
	m := c.Mapping
	if m == nil {
		m = defaultLEDMapping(g)
	}
	for _, st := range ledStates {
		sv := ledStateView{Key: st.Key, Label: st.Label, Help: st.Help, Color: m[st.Key].Color, Pattern: m[st.Key].Pattern, Lit: []string{}}
		acts, approx := ledPlan(g, m[st.Key])
		sv.Approx = approx
		for _, a := range acts {
			if a.Trigger != "none" || a.Brightness > 0 {
				sv.Lit = append(sv.Lit, a.LED)
			}
		}
		v.States = append(v.States, sv)
	}
	return v
}

func (a *app) getLEDStatus(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_led_status") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	units, err := a.loadLEDUnits(r.Context(), deviceID)
	if err == nil {
		var c ledConfig
		if c, err = a.loadLEDConfig(r.Context(), deviceID); err == nil {
			var other string
			c.LastState, other = a.loadLightState(r.Context(), deviceID)
			v := buildLEDView(units, c)
			v.OtherService = other
			writeJSON(w, http.StatusOK, v)
			return
		}
	}
	writeError(w, http.StatusInternalServerError, "could not read the status light settings")
}

type ledPutBody struct {
	Enabled bool        `json:"enabled"`
	Group   string      `json:"group"`
	Judge   string      `json:"judge"`
	Mapping *ledMapping `json:"mapping"` // null = the preset
}

func (a *app) putLEDStatus(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_led_status") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	var in ledPutBody
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil || (in.Judge != "internet" && in.Judge != "gateway") {
		writeError(w, http.StatusBadRequest, "invalid status light settings")
		return
	}
	if in.Mapping != nil && !validLEDMapping(*in.Mapping) {
		writeError(w, http.StatusBadRequest, "invalid status light settings")
		return
	}
	units, err := a.loadLEDUnits(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the status light settings")
		return
	}
	groups := ledGroups(units)
	g, found := pickLEDGroup(groups, in.Group)
	if !found || (in.Group != "" && g.Key != in.Group) {
		writeError(w, http.StatusBadRequest, "choose one of the lights this device has")
		return
	}
	old, err := a.loadLEDConfig(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the status light settings")
		return
	}
	user := currentUser(r)
	originals := old.Originals
	restored := true
	if in.Enabled && old.Enabled && old.GroupKey != g.Key {
		// Switching groups while enabled: put the previous group's LEDs back and keep the
		// remembered stock originals instead of overwriting them with driven states.
		restored = a.restoreLEDs(r.Context(), deviceID, old.Originals)
	}
	if in.Enabled && !old.Enabled {
		// Remember how the lights were before OpenManage took them, so Off can put them back.
		originals = nil
		for _, u := range units {
			originals = append(originals, ledOriginal{LED: u.Name, Trigger: u.Trigger, Brightness: u.Brightness})
		}
	}
	if !in.Enabled && old.Enabled {
		restored = a.restoreLEDs(r.Context(), deviceID, old.Originals)
	}
	var mapping any
	if in.Mapping != nil {
		b, _ := json.Marshal(in.Mapping)
		mapping = string(b)
	}
	origB, _ := json.Marshal(originals)
	origJSON := string(origB)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the status light settings")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `INSERT INTO led_status(device_id,enabled,group_key,judge,mapping,originals,last_state,updated_by,updated_at)
		VALUES($1,$2,$3,$4,$5,$6,'',$7,NOW()) ON CONFLICT (device_id) DO UPDATE SET enabled=EXCLUDED.enabled, group_key=EXCLUDED.group_key,
		judge=EXCLUDED.judge, mapping=EXCLUDED.mapping, originals=EXCLUDED.originals, last_state='', updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
		deviceID, in.Enabled, g.Key, in.Judge, mapping, origJSON, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the status light settings")
		return
	}
	if err = insertAuditEvent(r.Context(), tx, user.ID, "device.led_status.settings", "device", deviceID,
		map[string]any{"enabled": in.Enabled, "group": g.Key, "judge": in.Judge, "custom": in.Mapping != nil, "restored": restored}); err != nil || tx.Commit(r.Context()) != nil {
		writeError(w, http.StatusInternalServerError, "could not save the status light settings")
		return
	}
	units2, _ := a.loadLEDUnits(r.Context(), deviceID)
	c, _ := a.loadLEDConfig(r.Context(), deviceID)
	v := buildLEDView(units2, c)
	_, v.OtherService = a.loadLightState(r.Context(), deviceID)
	writeJSON(w, http.StatusOK, map[string]any{"status": v, "restored": restored})
}

// restoreLEDs puts every remembered LED back, then lets the device's own led script re-apply
// its system.led settings. False when the device could not be reached or a write failed.
func (a *app) restoreLEDs(ctx context.Context, deviceID string, originals []ledOriginal) bool {
	release, busy, err := claimDirectOp(ctx, a.db, deviceID, "led_status")
	if err != nil || busy != "" {
		return false
	}
	defer release()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return false
	}
	session, err := openDeviceSession(ctx, target, 15*time.Second)
	if err != nil {
		return false
	}
	defer session.Close()
	ok := true
	for _, o := range originals {
		if o.Trigger == "" {
			continue
		}
		res := session.runWrite(ledRestoreOperation, map[string]string{"led": o.LED, "trigger": o.Trigger, "brightness": strconv.Itoa(o.Brightness)})
		ok = ok && res.Status == "ok"
	}
	res := session.runWrite(ledReloadOperation, map[string]string{})
	return ok && res.Status == "ok"
}

// tryLEDStatus shows one state on the device now, so the user sees what it looks like. The
// next poll puts the real state back.
func (a *app) tryLEDStatus(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "try_led_status") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	var in struct {
		State string `json:"state"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || !validLEDState(in.State) {
		writeError(w, http.StatusBadRequest, "choose one of the listed states")
		return
	}
	units, err := a.loadLEDUnits(r.Context(), deviceID)
	c, err2 := a.loadLEDConfig(r.Context(), deviceID)
	if err != nil || err2 != nil {
		writeError(w, http.StatusInternalServerError, "could not read the status light settings")
		return
	}
	if !c.Enabled {
		writeError(w, http.StatusConflict, "turn the status light on first")
		return
	}
	g, found := pickLEDGroup(ledGroups(units), c.GroupKey)
	if !found {
		writeError(w, http.StatusConflict, "this device has no status light stored yet")
		return
	}
	m := c.Mapping
	if m == nil {
		m = defaultLEDMapping(g)
	}
	acts, _ := ledPlan(g, m[in.State])
	release, busy, err := claimDirectOp(r.Context(), a.db, deviceID, "led_status")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the device")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, "the device is busy ("+busy+"); try again when that finishes")
		return
	}
	defer release()
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	user := currentUser(r)
	if !a.recordToolRun(r.Context(), user.ID, deviceID, "led_status_try", in.State, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	session, err := openDeviceSession(r.Context(), target, 15*time.Second)
	if err != nil {
		_ = a.recordToolRun(r.Context(), user.ID, deviceID, "led_status_try", in.State, "failed", "")
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	if !runLEDActions(session, acts) {
		_ = a.recordToolRun(r.Context(), user.ID, deviceID, "led_status_try", in.State, "failed", "")
		writeError(w, http.StatusBadGateway, "could not set the status light")
		return
	}
	_ = a.recordToolRun(r.Context(), user.ID, deviceID, "led_status_try", in.State, "success", "")
	// The preview may share a trigger with the real state (slow and fast are both timers), so
	// forget the applied state: the next poll then writes the real look again.
	_, _ = a.db.Exec(r.Context(), `UPDATE led_status SET last_state='' WHERE device_id=$1`, deviceID)
	writeJSON(w, http.StatusOK, map[string]any{"state": in.State})
}

func runLEDActions(session *deviceSession, acts []ledAction) bool {
	ok := true
	for _, act := range acts {
		res := session.runWrite(ledApplyOperation, ledApplyInput(act))
		ok = ok && res.Status == "ok"
	}
	return ok
}

// ledStatusTick runs inside the monitor session. It is best effort: any failure leaves the light
// as it is and the next poll tries again. It writes only when the shown look differs from the
// wanted one (state changed, LED read differs, or the device rebooted).
func (a *app) ledStatusTick(ctx context.Context, session *deviceSession, deviceID, status string, layout *boardLayout) {
	if !ledStatusUnlocked || layout == nil || !layout.Known {
		return
	}
	c, err := a.loadLEDConfig(ctx, deviceID)
	if err != nil || !c.Enabled {
		return
	}
	locateRestores.Lock()
	_, locating := locateRestores.byDevice[deviceID]
	locateRestores.Unlock()
	if locating {
		return
	}
	res := session.run(ledProbeOperation)
	if res.Status != "ok" {
		return
	}
	probe := parseLEDProbe(res.Output)
	state := ledStateFrom(probe, status, c.Judge)
	if state == "" {
		return
	}
	a.ingestLightState(ctx, deviceID, state, probe)
	units := ledUnitsFromBoard(layout)
	g, found := pickLEDGroup(ledGroups(units), c.GroupKey)
	if !found {
		return
	}
	m := c.Mapping
	if m == nil {
		m = defaultLEDMapping(g)
	}
	acts, _ := ledPlan(g, m[state])
	if state == c.LastState && ledMatches(acts, units) {
		return
	}
	release, busy, err := claimDirectOp(ctx, a.db, deviceID, "led_status")
	if err != nil || busy != "" {
		return
	}
	defer release()
	if !runLEDActions(session, acts) {
		log.Printf("status light could not be set on device %s", deviceID)
		return
	}
	if _, err := a.db.Exec(ctx, `UPDATE led_status SET last_state=$2, last_applied_at=NOW() WHERE device_id=$1`, deviceID, state); err != nil {
		return
	}
	if state != c.LastState {
		a.recordToolRun(ctx, "", deviceID, "led_status", state, "applied", "")
	}
}

// ledUnitsFromBoard builds units from one fresh board read (the same poll).
func ledUnitsFromBoard(l *boardLayout) []ledUnit {
	return ledUnitsFromRecords(boardRecords(*l))
}

// ingestLightState stores the judged state as a volatile fact, so the page reads the store.
func (a *app) ingestLightState(ctx context.Context, deviceID, state string, p ledProbe) {
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	f := map[string]string{"state": state, "gateway_ok": strconv.FormatBool(p.GatewayOK), "internet_ok": strconv.FormatBool(p.NetOK)}
	put(f, "dev", p.Dev)
	put(f, "driver", p.Driver)
	put(f, "led_service", p.OtherService)
	w := recordWrite{Records: []deviceRecord{{Category: "device", Entity: entityLightState, Key: "state", Fields: f}},
		Replace: func(c, e string) bool { return c == "device" && e == entityLightState }}
	if err := a.ingestRecords(ictx, ingestSourcePoll, deviceID, w); err != nil {
		log.Printf("status light state could not be stored for device %s", deviceID)
	}
}
