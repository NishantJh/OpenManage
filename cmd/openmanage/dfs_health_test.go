package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// dfsHealthFixture is one apply-health answer: dnsmasq up, radio0 (2.4 GHz) up and ENABLED,
// radio1 (5 GHz) in the given hostapd state on the given live channel.
func dfsHealthFixture(state string, channel int) string {
	up := "false"
	if state == "ENABLED" {
		up = "true"
	}
	return fmt.Sprintf(`@@dnsmasq
{"dnsmasq":{"instances":{"x":{"running":true}}}}
@@wireless
{"radio0":{"up":true,"interfaces":[{"ifname":"phy0-ap0"}]},"radio1":{"up":%s,"interfaces":[{"ifname":"phy1-ap0"}]}}
@@hostapd
== hostapd.phy0-ap0
{"status":"ENABLED"}
== hostapd.phy1-ap0
{"status":"%s"}
@@chan
== phy0-ap0
	channel 6 (2437 MHz), width: 20 MHz
== phy1-ap0
	channel %d (5500 MHz), width: 20 MHz
`, up, state, channel)
}

func TestParseApplyHealthDFSFields(t *testing.T) {
	h := parseApplyHealth(dfsHealthFixture("DFS", 100))
	if got := h.RadioIfaces["radio1"]; len(got) != 1 || got[0] != "phy1-ap0" {
		t.Fatalf("radio1 interfaces: %v", got)
	}
	if got := h.HostapdState["hostapd.phy1-ap0"]; got != "DFS" {
		t.Fatalf("hostapd state: %q", got)
	}
	if !h.HostapdDisabled["hostapd.phy1-ap0"] || h.HostapdEnabled["hostapd.phy1-ap0"] {
		t.Fatalf("DFS must count as not enabled: enabled=%v disabled=%v", h.HostapdEnabled, h.HostapdDisabled)
	}
	if got := h.IfaceChannel["phy1-ap0"]; got != 100 {
		t.Fatalf("live channel: %d", got)
	}
	// The old fixtures have no @@chan and must still parse.
	old := parseApplyHealth("@@dnsmasq\n{}\n@@wireless\n{}\n@@hostapd\n== hostapd.phy0-ap0\n{\"status\":\"ENABLED\"}\n")
	if len(old.IfaceChannel) != 0 || old.HostapdState["hostapd.phy0-ap0"] != "ENABLED" {
		t.Fatalf("old fixture changed: %+v", old)
	}
}

func TestDFSApplyCheck(t *testing.T) {
	ifaces := []string{"phy1-ap0"}
	dfs := dfsApply{Radio: "radio1", Channel: 100}
	if msg := dfs.check(parseApplyHealth(dfsHealthFixture("DFS", 100)), ifaces); !strings.Contains(msg, "did not come up on channel 100") {
		t.Fatalf("DFS state not seen: %q", msg)
	}
	if msg := dfs.check(parseApplyHealth(dfsHealthFixture("ENABLED", 100)), ifaces); msg != "" {
		t.Fatalf("ENABLED on the requested channel refused: %q", msg)
	}
	// Radar moved the radio: the change is confirmed as it is, and the move is reported once.
	moved := 0
	dfs.Moved = func(ch int) { moved = ch }
	if msg := dfs.check(parseApplyHealth(dfsHealthFixture("ENABLED", 52)), ifaces); msg != "" {
		t.Fatalf("ENABLED on another channel refused: %q", msg)
	}
	if moved != 52 {
		t.Fatalf("move not reported: %d", moved)
	}
	dfs.check(parseApplyHealth(dfsHealthFixture("ENABLED", 52)), ifaces)
	if moved != 52 {
		t.Fatalf("move reported twice: %d", moved)
	}
	// Unreadable or unmappable state fails closed instead of confirming.
	if msg := dfs.check(parseApplyHealth(dfsHealthFixture("ENABLED", 100)), nil); !strings.Contains(msg, "could not tell") {
		t.Fatalf("unknown interfaces accepted: %q", msg)
	}
	if msg := dfs.check(parseApplyHealth("@@dnsmasq\n{}\n"), ifaces); !strings.Contains(msg, "could not read") {
		t.Fatalf("unknown hostapd state accepted: %q", msg)
	}
}

func TestDFSApplyCheckSlowReload(t *testing.T) {
	ifaces := []string{"phy1-ap0"}
	// A slow reload still shows the old channel as ENABLED. That is not a radar move.
	slow := dfsApply{Radio: "radio1", Channel: 100, FromChannel: 36}
	if msg := slow.check(parseApplyHealth(dfsHealthFixture("ENABLED", 36)), ifaces); !strings.Contains(msg, "still on channel 36") {
		t.Fatalf("old channel confirmed as a move: %q", msg)
	}
	if slow.moved {
		t.Fatal("old channel reported as a radar move")
	}
	// Once the radar check was seen, a different channel is a real move.
	seen := dfsApply{Radio: "radio1", Channel: 100, FromChannel: 36}
	if msg := seen.check(parseApplyHealth(dfsHealthFixture("DFS", 36)), ifaces); !strings.Contains(msg, "did not come up") {
		t.Fatalf("DFS state not seen: %q", msg)
	}
	moved := 0
	seen.Moved = func(ch int) { moved = ch }
	if msg := seen.check(parseApplyHealth(dfsHealthFixture("ENABLED", 52)), ifaces); msg != "" || moved != 52 {
		t.Fatalf("move after the radar check: %q %d", msg, moved)
	}
	// Without a known old channel, only a seen radar check makes a different channel a move.
	unknown := dfsApply{Radio: "radio1", Channel: 100}
	if msg := unknown.check(parseApplyHealth(dfsHealthFixture("ENABLED", 36)), ifaces); !strings.Contains(msg, "still on channel 36") {
		t.Fatalf("unknown old channel confirmed: %q", msg)
	}
}

func TestDFSApplyOtherRadiosStayUp(t *testing.T) {
	before := parseApplyHealth(dfsHealthFixture("ENABLED", 36))
	skipRadios := map[string]bool{"radio1": true}
	skipIfaces := map[string]bool{"hostapd.phy1-ap0": true}

	// The DFS radio being off is expected and must not be blamed on the change.
	dfsAfter := parseApplyHealth(dfsHealthFixture("DFS", 36))
	if msg := before.compareExcept(dfsAfter, true, true, skipRadios, skipIfaces); msg != "" {
		t.Fatalf("expected DFS radio outage blamed: %q", msg)
	}
	// Another radio dropping must roll back at once, even while the DFS radio is still checking.
	otherDown := parseApplyHealth(strings.Replace(dfsHealthFixture("DFS", 36), `"radio0":{"up":true`, `"radio0":{"up":false`, 1))
	if msg := before.compareExcept(otherDown, true, true, skipRadios, skipIfaces); !strings.Contains(msg, "radio0") {
		t.Fatalf("other radio down not seen: %q", msg)
	}
	// The same radio dropping, without the DFS skip, is still seen by the normal check.
	if msg := before.compare(dfsAfter, true, true); !strings.Contains(msg, "radio1") {
		t.Fatalf("normal check lost the radio: %q", msg)
	}
}

func TestDFSHealthCheck(t *testing.T) {
	before := parseApplyHealth(dfsHealthFixture("ENABLED", 36))
	targets := []dfsApply{{Radio: "radio1", Channel: 100}}
	if msg := dfsHealthCheck(before, parseApplyHealth(dfsHealthFixture("DFS", 36)), targets, true, true); !strings.Contains(msg, "did not come up on channel 100") {
		t.Fatalf("DFS state accepted: %q", msg)
	}
	if msg := dfsHealthCheck(before, parseApplyHealth(dfsHealthFixture("ENABLED", 100)), targets, true, true); msg != "" {
		t.Fatalf("ready radio refused: %q", msg)
	}
	// A radio that was already off before the change is not waited for.
	off := parseApplyHealth(dfsHealthFixture("DISABLED", 36))
	if msg := dfsHealthCheck(off, parseApplyHealth(dfsHealthFixture("DISABLED", 36)), targets, true, true); msg != "" {
		t.Fatalf("radio that was off before judged: %q", msg)
	}
	// A different radio dropping while the DFS radio checks still rolls back at once.
	otherDown := parseApplyHealth(strings.Replace(dfsHealthFixture("DFS", 36), `"radio0":{"up":true`, `"radio0":{"up":false`, 1))
	if msg := dfsHealthCheck(before, otherDown, targets, true, true); !strings.Contains(msg, "radio0") {
		t.Fatalf("other radio down not seen: %q", msg)
	}
}

func TestDFSSettleWaitsForRadarCheck(t *testing.T) {
	f := &settleFake{t: time.Unix(1000, 0), health: []string{"checking", "checking", "checking", ""}}
	s := f.steps(true)
	s.poll = dfsHealthPoll
	s.deadline = s.appliedAt.Add(time.Duration(dfsRollbackSeconds) * time.Second)
	if sess, reason := s.run(); reason != "" || sess == nil {
		t.Fatalf("radar check did not settle: %q", reason)
	}
	if want := 3 * dfsHealthPoll; f.t.Sub(s.appliedAt) != applySecondVerifyAfter+want {
		t.Fatalf("polled %v after apply, want %v", f.t.Sub(s.appliedAt), applySecondVerifyAfter+want)
	}
}

func TestDFSSettleGivesUpAtDeadline(t *testing.T) {
	f := &settleFake{t: time.Unix(1000, 0)}
	s := f.steps(true)
	s.poll = dfsHealthPoll
	s.deadline = s.appliedAt.Add(time.Duration(dfsRollbackSeconds)*time.Second - dfsConfirmMargin)
	s.health = func(*deviceSession) string { return "radio did not come up on channel 100" }
	sess, reason := s.run()
	if sess != nil || !strings.Contains(reason, "did not come up on channel 100") {
		t.Fatalf("got %v %q", sess, reason)
	}
	if f.t.After(s.deadline) {
		t.Fatalf("polled past the deadline: %v", f.t.Sub(s.appliedAt))
	}
}

func TestDFSSettleLosesSSH(t *testing.T) {
	// A DFS change whose fresh connection fails rolls back exactly like any other change:
	// the health step never runs, so it cannot confirm a radio it never checked.
	f := &settleFake{t: time.Unix(1000, 0), openErr: map[int]bool{1: true}, health: []string{""}}
	if sess, reason := f.steps(true).run(); sess != nil || reason != "reconnect failed" {
		t.Fatalf("lost SSH confirmed: %v %q", sess, reason)
	}
}

func TestDFSApplyTargetsGate(t *testing.T) {
	cfg := healthRadioCfg()
	cfg["wireless.radio1.channel"] = "36"
	items := []configBatchItem{{Setting: "wireless.radio1.channel", NewValue: "100"}}
	if got := dfsApplyTargets(cfg, items, false); got != nil {
		t.Fatalf("gate closed produced targets: %+v", got)
	}
	got := dfsApplyTargets(cfg, items, true)
	if len(got) != 1 || got[0].Radio != "radio1" || got[0].Channel != 100 || got[0].FromChannel != 36 {
		t.Fatalf("gate open targets: %+v", got)
	}
	if dfsRollback(got) != dfsRollbackSeconds || dfsRollback(nil) != 0 {
		t.Fatalf("rollback window: %d / %d", dfsRollback(got), dfsRollback(nil))
	}
	if !dfsNoHealth(cfg, items, false) {
		t.Fatal("gate closed must keep the old no-health rule")
	}
	if dfsNoHealth(cfg, items, true) {
		t.Fatal("gate open must judge the DFS radio")
	}
	nonDFS := []configBatchItem{{Setting: "wireless.radio1.channel", NewValue: "36"}}
	if len(dfsApplyTargets(cfg, nonDFS, true)) != 0 || dfsNoHealth(cfg, nonDFS, true) {
		t.Fatal("non-DFS channel treated as DFS")
	}
}

func TestDFSHealthRefusal(t *testing.T) {
	targets := []dfsApply{{Radio: "radio1", Channel: 100}}
	if msg := dfsHealthRefusal(true, targets); msg != "" {
		t.Fatalf("readable before state refused: %q", msg)
	}
	if msg := dfsHealthRefusal(false, nil); msg != "" {
		t.Fatalf("non-DFS batch refused: %q", msg)
	}
	if msg := dfsHealthRefusal(false, targets); !strings.Contains(msg, "could not read") {
		t.Fatalf("DFS batch with an unreadable before state accepted: %q", msg)
	}
}

func TestDFSWidthGuard(t *testing.T) {
	cfg := healthRadioCfg()
	cfg["wireless.radio1.channel"] = "100"
	cfg["wireless.radio1.htmode"] = "VHT20"
	on := dfsGuard{Unlocked: true, AllowDFS: true, ChannelList: dfsChannelInfo}
	width := func(mode string) []configBatchItem {
		return []configBatchItem{{Setting: "wireless.radio1.htmode", NewValue: mode}}
	}
	// 160 MHz on channel 100 is refused; the same channel at 20 MHz is fine, so the width the
	// batch sets is what is judged.
	if msg := dfsWidthGuard(cfg, width("VHT160"), on); msg == "" {
		t.Fatal("160 MHz over the weather range accepted")
	}
	if msg := dfsWidthGuard(cfg, width("VHT20"), on); msg != "" {
		t.Fatalf("20 MHz on channel 100 refused: %q", msg)
	}
	// While locked the editor behaves as before: no width guard.
	if msg := dfsWidthGuard(cfg, width("VHT160"), dfsGuard{}); msg != "" {
		t.Fatalf("locked width guard ran: %q", msg)
	}
	// A channel change uses the width the batch sets, not the old one.
	items := []configBatchItem{
		{Setting: "wireless.radio1.channel", NewValue: "100"},
		{Setting: "wireless.radio1.htmode", NewValue: "VHT160"},
	}
	if msg := dfsChannelGuard(cfg, items, on); msg == "" {
		t.Fatal("batch width not used for the channel check")
	}
	items[1].NewValue = "VHT20"
	if msg := dfsChannelGuard(cfg, items, on); msg != "" {
		t.Fatalf("20 MHz channel change refused: %q", msg)
	}
	// A channel change is judged against the new channel, not the old DFS one.
	items[0].NewValue = "116"
	if msg := dfsChannelGuard(cfg, items, on); msg != "" {
		t.Fatalf("channel 116 with 20 MHz refused against the old channel: %q", msg)
	}
}

func TestBatchApplyLimit(t *testing.T) {
	dfs := []configBatchItem{{Setting: "wireless.radio1.channel", NewValue: "100"}}
	if !batchWantsDFSWindow(dfs, true) || batchWantsDFSWindow(dfs, false) {
		t.Fatal("DFS window gate")
	}
	if batchWantsDFSWindow([]configBatchItem{{Setting: "wireless.radio1.channel", NewValue: "36"}}, true) {
		t.Fatal("non-DFS channel asked for the DFS window")
	}
	// The gate is open in this build, so the DFS window plus one minute is the limit; the
	// closed-gate limit is the normal response limit.
	if got := batchApplyLimitFor(dfs, false); got != configBatchApplyTimeout {
		t.Fatalf("closed gate limit = %v", got)
	}
	// With the gate open the DFS window plus one minute is the limit.
	if got := batchApplyLimitFor(dfs, true); got != time.Duration(dfsRollbackSeconds)*time.Second+time.Minute {
		t.Fatalf("open gate limit = %v", got)
	}
}

func TestDFSUplinkGuard(t *testing.T) {
	cfg := healthRadioCfg()
	cfg["wireless.wifinet1"] = "wifi-iface"
	cfg["wireless.wifinet1.device"] = "radio1"
	cfg["wireless.wifinet1.mode"] = "sta"
	if msg := dfsUplinkMessage(cfg, "radio1"); !strings.Contains(msg, "uplink") {
		t.Fatalf("uplink radio accepted: %q", msg)
	}
	// An access-point network on the same radio is fine.
	cfg["wireless.wifinet1.mode"] = "ap"
	if msg := dfsUplinkMessage(cfg, "radio1"); msg != "" {
		t.Fatalf("access-point radio refused: %q", msg)
	}
	// A disabled uplink is not a path.
	cfg["wireless.wifinet1.mode"] = "mesh"
	cfg["wireless.wifinet1.disabled"] = "1"
	if msg := dfsUplinkMessage(cfg, "radio1"); msg != "" {
		t.Fatalf("disabled uplink refused: %q", msg)
	}
	// The editor guard refuses it once the gate and switch are open.
	cfg["wireless.wifinet1.disabled"] = ""
	guard := dfsGuard{Unlocked: true, AllowDFS: true, ChannelList: dfsChannelInfo}
	if msg := dfsChannelGuard(cfg, []configBatchItem{{Setting: "wireless.radio1.channel", NewValue: "100"}}, guard); !strings.Contains(msg, "uplink") {
		t.Fatalf("guard accepted an uplink radio: %q", msg)
	}
}
