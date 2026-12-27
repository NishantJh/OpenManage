package main

import (
	"context"
	"encoding/json"
	"strconv"
	"time"
)

// One implementation of "stage in an rpcd session, apply with a rollback timer, read back
// over a fresh connection, confirm or roll back". Every feature that changes a live device
// configuration goes through it, so the rules cannot drift apart again:
//   - the confirm goes to the fresh connection first (the old one may be gone after a
//     network restart) and falls back to the original one;
//   - a rollback that fails on the original connection is retried over a fresh one;
//   - a lost reply to "uci apply" is not read as a failure when the read-back matches.

type stagedApplySpec struct {
	Target  deviceTarget
	Session *deviceSession // open, owned and closed by the caller
	// Grants lists the {config, "read"|"write"} pairs the rpcd session may touch.
	Grants [][]string
	// Stage writes the changes into the rpcd session. It returns a failure message, or "".
	Stage func(rpcID string) string
	// BeforeApply runs after staging and before the apply. A non-empty result aborts with
	// "failed". Nothing is applied yet, so there is nothing to undo on the device.
	BeforeApply func() string
	// OnNotApplied runs when BeforeApply succeeded but the change did not end up applied.
	OnNotApplied func()
	// Open makes the fresh connection used for the read-back; default is a plain
	// connection to Target.
	Open func() (*deviceSession, error)
	// RollbackOpen, when set, is the connection used to roll back; default is Open. A step
	// that waits for a service to come back (STP) uses a plain connection for the rollback so
	// a still rebuilding bridge does not block the undo.
	RollbackOpen func() (*deviceSession, error)
	// HoldOff delays the first fresh connection after the apply. Zero uses applyHoldOff.
	HoldOff time.Duration
	// OpenRetryFor keeps retrying the fresh connection until this long after the apply. Zero
	// means one attempt, as before.
	OpenRetryFor time.Duration
	// Verify checks the live state on the fresh connection and returns why it does not
	// match, or "". appliedAt is when the device accepted the apply.
	Verify func(verify *deviceSession, appliedAt time.Time) string
	// Health, when set, checks the touched services on the fresh connection after the
	// read-back matched (empty result: healthy). It is polled until the confirm deadline.
	Health func(verify *deviceSession) string
	// Require, when set, is polled with the built-in health check: a change that must start
	// something (a new Wi-Fi network) is not done until it returns "".
	Require func(after applyHealth) string
	// NoHealth turns the built-in service health check off (it watches dnsmasq and the
	// radios that were up before the apply, by what Touched lists).
	NoHealth bool
	// RemovesWifi says the change deletes a Wi-Fi interface, so its hostapd object is
	// expected to be gone after the apply (the health check must not roll that back).
	RemovesWifi bool
	// RemovesDnsmasq says the change deletes a dnsmasq section (undo of an added om_dnsmasq),
	// so dnsmasq stopping afterwards is expected and not rolled back.
	RemovesDnsmasq bool
	// DFS lists the radios this batch moves to a DFS channel (only when the gate is open).
	// The built-in health check waits for each radio's radar check instead of judging it by
	// "up"; a radio hostapd moved after radar is reported through dfsApply.Moved.
	DFS []dfsApply

	// Touched lists the UCI configs the change writes. Empty means unknown, which is treated
	// as touching the network. It decides whether the second verify runs.
	Touched []string

	Rollback         int // seconds; default changeRollbackSeconds
	SessionTimeout   int // seconds; default 2 x Rollback
	NoDestroy        bool
	RecoverLostApply bool // a failed apply reply is checked by read-back instead of refused
	GrantFailMsg     string
	ApplyFailMsg     string
	ReconnectFailMsg string
	LostApplyDetail  string
	AppliedDetail    string
	OpenFailMsg      string
	ConfirmFailMsg   string
}

// stagedApplyHandle is a staged configuration with its rollback timer armed.
type stagedApplyHandle struct {
	session  *deviceSession
	rpcID    string
	open     func() (*deviceSession, error)
	rollback int
}

func (s *stagedApplySpec) defaults() {
	if s.Rollback == 0 {
		s.Rollback = changeRollbackSeconds
	}
	if s.SessionTimeout == 0 {
		s.SessionTimeout = s.Rollback * 2
	}
	if s.GrantFailMsg == "" {
		s.GrantFailMsg = "could not grant access to the selected settings; nothing was applied"
	}
	if s.ApplyFailMsg == "" {
		s.ApplyFailMsg = "the device refused to apply (another apply may be pending); nothing was applied"
	}
	if s.ReconnectFailMsg == "" {
		s.ReconnectFailMsg = "OpenManage could not reconnect after applying"
	}
	if s.AppliedDetail == "" {
		s.AppliedDetail = "applied, verified over a new connection, and confirmed"
	}
	if s.LostApplyDetail == "" {
		s.LostApplyDetail = "applied (the response was lost, but the fresh read-back matched and the apply was confirmed)"
	}
	if s.OpenFailMsg == "" {
		s.OpenFailMsg = "could not open an rpcd session on the device"
	}
	if s.ConfirmFailMsg == "" {
		s.ConfirmFailMsg = "the device did not accept the confirmation"
	}
	if s.Open == nil {
		target := s.Target
		s.Open = func() (*deviceSession, error) {
			return openDeviceSession(context.Background(), target, changeStepTimeout)
		}
	}
}

// beginStagedApply opens the rpcd session, grants access, stages and applies with the
// rollback timer armed. It returns the handle, or "failed" with a message. When the
// apply reply is lost the handle is still returned with outcome "unconfirmed" so the
// caller can look at the device before deciding.
func beginStagedApply(s *stagedApplySpec) (h *stagedApplyHandle, outcome, detail string, appliedAt time.Time) {
	s.defaults()
	session := s.Session
	res := session.runWrite(opSessionCreate, map[string]int{"timeout": s.SessionTimeout})
	var rpc struct {
		ID string `json:"ubus_rpc_session"`
	}
	if res.Status != "ok" || json.Unmarshal([]byte(res.Output), &rpc) != nil || rpc.ID == "" {
		return nil, "failed", s.OpenFailMsg, time.Time{}
	}
	h = &stagedApplyHandle{session: session, rpcID: rpc.ID, open: s.Open, rollback: s.Rollback}
	if s.RollbackOpen != nil {
		h.open = s.RollbackOpen
	}
	destroy := func() {
		if !s.NoDestroy {
			session.runWrite(opSessionDestroy, map[string]string{"ubus_rpc_session": rpc.ID})
		}
	}
	if res = session.runWrite(opSessionGrant, map[string]any{"ubus_rpc_session": rpc.ID, "scope": "uci", "objects": s.Grants}); res.Status != "ok" {
		destroy()
		return nil, "failed", s.GrantFailMsg, time.Time{}
	}
	// A failed stage (or a failed apply below) must not leave its half-staged changes in the
	// config's delta file: the next change would find them and, for example, report a section it
	// meant to delete as not found.
	revert := func() {
		for _, config := range s.Touched {
			session.runWrite(opUCIRevert, map[string]string{"ubus_rpc_session": rpc.ID, "config": config})
		}
	}
	if msg := s.Stage(rpc.ID); msg != "" {
		revert()
		destroy()
		return nil, "failed", msg, time.Time{}
	}
	if s.BeforeApply != nil {
		if msg := s.BeforeApply(); msg != "" {
			revert()
			destroy()
			return nil, "failed", msg, time.Time{}
		}
	}
	if res = session.runWrite(opUCIApply, map[string]any{"ubus_rpc_session": rpc.ID, "rollback": true, "timeout": s.Rollback}); res.Status != "ok" {
		if s.RecoverLostApply {
			return h, "unconfirmed", s.ApplyFailMsg, time.Now()
		}
		destroy()
		return nil, "failed", s.ApplyFailMsg, time.Time{}
	}
	return h, "ok", "", time.Now()
}

// rollBack undoes the armed apply, over a fresh connection when the original one is gone.
// It reports whether the device accepted the rollback.
func (h *stagedApplyHandle) rollBack() bool {
	res := h.session.runWrite(opUCIRollback, map[string]string{"ubus_rpc_session": h.rpcID})
	if res.Status == "ok" {
		return true
	}
	// The apply may have restarted the network and dropped this SSH connection. The rpcd
	// session still exists on the device, so roll it back over a fresh one.
	fresh, err := h.open()
	if err != nil {
		return false
	}
	defer fresh.Close()
	return fresh.runWrite(opUCIRollback, map[string]string{"ubus_rpc_session": h.rpcID}).Status == "ok"
}

func (h *stagedApplyHandle) confirm(verify *deviceSession) bool {
	args := map[string]string{"ubus_rpc_session": h.rpcID}
	if verify != nil && verify.runWrite(opUCIConfirm, args).Status == "ok" {
		return true
	}
	return h.session.runWrite(opUCIConfirm, args).Status == "ok"
}

// runStagedApply is the whole sequence. It returns "applied", "rolled_back" or "failed"
// and a plain-words detail.
func runStagedApply(s stagedApplySpec) (string, string) {
	armed := false
	if before := s.BeforeApply; before != nil {
		s.BeforeApply = func() string {
			msg := before()
			armed = msg == ""
			return msg
		}
	}
	notApplied := func(status, msg string) (string, string) {
		if armed && s.OnNotApplied != nil {
			s.OnNotApplied()
		}
		return status, msg
	}
	var restoreServices func(*deviceSession)
	var refuse string
	s.Health, restoreServices, refuse = engineHealth(&s)
	if refuse != "" {
		return notApplied("failed", refuse)
	}
	h, outcome, detail, appliedAt := beginStagedApply(&s)
	if h == nil {
		return notApplied(outcome, detail)
	}
	if !s.NoDestroy {
		defer s.Session.runWrite(opSessionDestroy, map[string]string{"ubus_rpc_session": h.rpcID})
	}
	rollback := func(reason string) (string, string) {
		if h.rollBack() {
			if restoreServices != nil {
				if fresh, err := h.open(); err == nil {
					restoreServices(fresh)
					fresh.Close()
				}
			}
			return notApplied("rolled_back", reason+"; the previous configuration was restored")
		}
		return notApplied("rolled_back", reason+"; the device's rollback timer will restore the previous configuration within "+strconv.Itoa(h.rollback)+" seconds")
	}
	// A lost reply to "uci apply" does not mean the apply failed: read back and confirm
	// when the change is there, instead of reverting a working configuration.
	if outcome == "unconfirmed" {
		verify, reason := settleAfterApply(&s, h, appliedAt)
		if reason == "" {
			ok := h.confirm(verify)
			verify.Close()
			if ok {
				return "applied", s.LostApplyDetail
			}
		}
		return rollback("the device did not confirm the apply")
	}
	verify, reason := settleAfterApply(&s, h, appliedAt)
	if reason != "" {
		return rollback(reason)
	}
	ok := h.confirm(verify)
	verify.Close()
	if !ok {
		return rollback(s.ConfirmFailMsg)
	}
	return "applied", s.AppliedDetail
}

// Timing after `uci apply` returns. rpcd commits first and the services reload a second
// or more later, so a check made at once only sees the old running network (review P1-1).
// Tests set these to zero.
var (
	applyHoldOff           = 5 * time.Second  // wait before the first fresh connection (LuCI waits 4 s)
	applySecondVerifyAfter = 12 * time.Second // second fresh connection, after the reload settled
	applyConfirmMargin     = 15 * time.Second // confirm must be sent this long before the rollback fires
	applyHealthPoll        = 3 * time.Second
	// openRetryEvery is how often a step that waits for a service to come back retries the
	// fresh connection (STP bridge rebuild).
	openRetryEvery = 3 * time.Second
	// openRetryDeadlineMargin stops retrying this long before the confirm deadline.
	openRetryDeadlineMargin = 20 * time.Second
	// A DFS radio is off for the channel availability check, so its health step follows the
	// handoff timings: poll every 4 s and keep a 20 s margin before the rollback fires.
	dfsHealthPoll    = 4 * time.Second
	dfsConfirmMargin = 20 * time.Second
)

// networkClassConfigs are the configs whose reload can cut management a few seconds late.
var networkClassConfigs = map[string]bool{"network": true, "wireless": true, "firewall": true, "dropbear": true}

func touchesNetwork(touched []string) bool {
	if len(touched) == 0 {
		return true
	}
	for _, c := range touched {
		if networkClassConfigs[c] {
			return true
		}
	}
	return false
}

// settleSteps is the post-apply check sequence with its clock and connections injected.
type settleSteps struct {
	appliedAt, deadline time.Time
	second              bool
	poll                time.Duration // health poll interval; 0 uses applyHealthPoll
	holdOff             time.Duration // first reconnect delay; 0 uses applyHoldOff
	openRetryUntil      time.Time     // when set, retry the fresh connection until this time
	openRetryEvery      time.Duration // retry interval; 0 uses openRetryEvery
	openFailMsg         string
	open                func() (*deviceSession, error)
	verify              func(*deviceSession, time.Time) string
	health              func(*deviceSession) string
	closeSession        func(*deviceSession)
	now                 func() time.Time
	sleep               func(time.Duration)
}

func (c settleSteps) waitUntil(t time.Time) {
	if d := t.Sub(c.now()); d > 0 {
		c.sleep(d)
	}
}

// openWithRetry opens the fresh connection, retrying until openRetryUntil when it is set. A
// step that rebuilds a service (STP) uses this so a 30 s bridge rebuild is not read as a lost
// device.
func (c settleSteps) openWithRetry() (*deviceSession, error) {
	sess, err := c.open()
	if err == nil || c.openRetryUntil.IsZero() {
		return sess, err
	}
	every := c.openRetryEvery
	if every <= 0 {
		every = openRetryEvery
	}
	// A retry started late can run past the confirm deadline (each try may take 20 s), which
	// would force a rollback; stop retrying 20 s before it.
	until := c.openRetryUntil
	if !c.deadline.IsZero() {
		if capAt := c.deadline.Add(-openRetryDeadlineMargin); capAt.Before(until) {
			until = capAt
		}
	}
	for err != nil && c.now().Before(until) {
		c.sleep(every)
		sess, err = c.open()
	}
	return sess, err
}

// run waits for the reload, verifies over a fresh connection (twice for network-class
// changes), polls service health, and refuses to hand back a session once the confirm
// deadline has passed. It returns the session to confirm over, or the reason to roll back.
func (c settleSteps) run() (*deviceSession, string) {
	hold := c.holdOff
	if hold <= 0 {
		hold = applyHoldOff
	}
	c.waitUntil(c.appliedAt.Add(hold))
	sess, err := c.openWithRetry()
	if err != nil {
		return nil, c.openFailMsg
	}
	if reason := c.verify(sess, c.appliedAt); reason != "" {
		c.closeSession(sess)
		return nil, reason
	}
	if c.second {
		c.closeSession(sess)
		c.waitUntil(c.appliedAt.Add(applySecondVerifyAfter))
		if sess, err = c.openWithRetry(); err != nil {
			return nil, "OpenManage lost the device again after it reloaded"
		}
		if reason := c.verify(sess, c.appliedAt); reason != "" {
			c.closeSession(sess)
			return nil, reason
		}
	}
	if c.health != nil {
		poll := c.poll
		if poll <= 0 {
			poll = applyHealthPoll
		}
		for {
			reason := c.health(sess)
			if reason == "" {
				break
			}
			if !c.now().Add(poll).Before(c.deadline) {
				c.closeSession(sess)
				return nil, reason
			}
			c.sleep(poll)
		}
	}
	if c.now().After(c.deadline) {
		c.closeSession(sess)
		return nil, "the checks finished too close to the end of the rollback window to confirm safely"
	}
	return sess, ""
}

func settleAfterApply(s *stagedApplySpec, h *stagedApplyHandle, appliedAt time.Time) (*deviceSession, string) {
	margin := applyConfirmMargin
	poll := applyHealthPoll
	if len(s.DFS) > 0 {
		margin = dfsConfirmMargin
		poll = dfsHealthPoll
	}
	if window := time.Duration(s.Rollback) * time.Second; margin > window/2 {
		margin = window / 2
	}
	var openRetryUntil time.Time
	if s.OpenRetryFor > 0 {
		openRetryUntil = appliedAt.Add(s.OpenRetryFor)
	}
	return settleSteps{
		appliedAt: appliedAt, deadline: appliedAt.Add(time.Duration(s.Rollback)*time.Second - margin),
		second: touchesNetwork(s.Touched), poll: poll, openFailMsg: s.ReconnectFailMsg,
		holdOff: s.HoldOff, openRetryUntil: openRetryUntil, openRetryEvery: openRetryEvery,
		open: s.Open, verify: s.Verify, health: s.Health,
		closeSession: func(d *deviceSession) { d.Close() },
		now:          time.Now, sleep: time.Sleep,
	}.run()
}
