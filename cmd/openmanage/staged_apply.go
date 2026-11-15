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
	// Verify checks the live state on the fresh connection and returns why it does not
	// match, or "". appliedAt is when the device accepted the apply.
	Verify func(verify *deviceSession, appliedAt time.Time) string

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
	destroy := func() {
		if !s.NoDestroy {
			session.runWrite(opSessionDestroy, map[string]string{"ubus_rpc_session": rpc.ID})
		}
	}
	if res = session.runWrite(opSessionGrant, map[string]any{"ubus_rpc_session": rpc.ID, "scope": "uci", "objects": s.Grants}); res.Status != "ok" {
		destroy()
		return nil, "failed", s.GrantFailMsg, time.Time{}
	}
	if msg := s.Stage(rpc.ID); msg != "" {
		destroy()
		return nil, "failed", msg, time.Time{}
	}
	if s.BeforeApply != nil {
		if msg := s.BeforeApply(); msg != "" {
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
	h, outcome, detail, appliedAt := beginStagedApply(&s)
	if h == nil {
		return notApplied(outcome, detail)
	}
	if !s.NoDestroy {
		defer s.Session.runWrite(opSessionDestroy, map[string]string{"ubus_rpc_session": h.rpcID})
	}
	rollback := func(reason string) (string, string) {
		if h.rollBack() {
			return notApplied("rolled_back", reason+"; the previous configuration was restored")
		}
		return notApplied("rolled_back", reason+"; the device's rollback timer will restore the previous configuration within "+strconv.Itoa(h.rollback)+" seconds")
	}
	// A lost reply to "uci apply" does not mean the apply failed: read back and confirm
	// when the change is there, instead of reverting a working configuration.
	if outcome == "unconfirmed" {
		verify, err := s.Open()
		if err == nil {
			if s.Verify(verify, appliedAt) == "" && h.confirm(verify) {
				verify.Close()
				return "applied", s.LostApplyDetail
			}
			verify.Close()
		}
		return rollback("the device did not confirm the apply")
	}
	verify, err := s.Open()
	if err != nil {
		return rollback(s.ReconnectFailMsg)
	}
	if reason := s.Verify(verify, appliedAt); reason != "" {
		verify.Close()
		return rollback(reason)
	}
	ok := h.confirm(verify)
	verify.Close()
	if !ok {
		return rollback(s.ConfirmFailMsg)
	}
	return "applied", s.AppliedDetail
}
