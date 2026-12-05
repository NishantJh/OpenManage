package main

import (
	"strings"
	"sync"
	"testing"
)

const avahiSample = "[server]\nuse-ipv4=yes\n#allow-interfaces=eth0\nallow-interfaces=br-lan\n\n[reflector]\n#enable-reflector=no\n\n[rlimits]\nrlimit-core=0\n"

func TestAvahiINIEditAndRevert(t *testing.T) {
	t.Parallel()
	spec := avahiPlanFromState(avahiState{Status: avahiStatusDisabled, Content: avahiSample}, []string{"br-lan", "br-lan.30"})
	if !spec.PriorAllowSet || spec.PriorAllow != "br-lan" || spec.PriorReflectorSet || spec.WasEnabled {
		t.Fatalf("spec = %+v", spec)
	}
	on := avahiEnabledContent(avahiSample, spec)
	if v, _ := iniGet(on, "server", "allow-interfaces"); v != "br-lan,br-lan.30" {
		t.Fatalf("allow-interfaces = %q\n%s", v, on)
	}
	if v, _ := iniGet(on, "reflector", "enable-reflector"); v != "yes" {
		t.Fatalf("enable-reflector = %q\n%s", v, on)
	}
	if !strings.Contains(on, "rlimit-core=0") || !strings.Contains(on, "#enable-reflector=no") {
		t.Fatalf("unrelated lines lost:\n%s", on)
	}
	other := avahiPlanFromState(avahiState{Status: avahiStatusDisabled, Content: "[server]\nallow-interfaces=br-lan,eth9\n"}, []string{"br-lan", "br-lan.30"})
	if v, _ := iniGet(avahiEnabledContent("[server]\nallow-interfaces=br-lan,eth9\n", other), "server", "allow-interfaces"); v != "br-lan,br-lan.30" {
		t.Fatalf("other interfaces kept: %q", v)
	}
	if avahiEnabledContent(on, spec) != on {
		t.Fatal("enabling twice changed the file")
	}
	off := avahiRevertedContent(on, spec)
	if _, ok := iniGet(off, "reflector", "enable-reflector"); ok {
		t.Fatalf("revert left enable-reflector:\n%s", off)
	}
	if v, _ := iniGet(off, "server", "allow-interfaces"); v != "br-lan" {
		t.Fatalf("revert allow-interfaces = %q", v)
	}
}

func TestAvahiINIAddsMissingSections(t *testing.T) {
	t.Parallel()
	spec := avahiPlanFromState(avahiState{Status: avahiStatusDisabled, Content: ""}, []string{"br-lan", "br-lan.30"})
	on := avahiEnabledContent("", spec)
	if v, _ := iniGet(on, "server", "allow-interfaces"); v != "br-lan,br-lan.30" {
		t.Fatalf("got %q\n%s", v, on)
	}
	if v, _ := iniGet(on, "reflector", "enable-reflector"); v != "yes" {
		t.Fatalf("got %q", v)
	}
	if got := avahiRevertedContent(on, spec); strings.Contains(got, "=") {
		t.Fatalf("revert should leave no keys:\n%s", got)
	}
}

func TestAvahiInterfaceValidation(t *testing.T) {
	t.Parallel()
	for _, bad := range [][]string{nil, {"br-lan", "x;reboot"}, {"a,b"}, {"has space"}} {
		if validAvahiInterfaces(bad) {
			t.Fatalf("%v accepted", bad)
		}
	}
	if !validAvahiInterfaces([]string{"br-lan", "br-lan.30"}) {
		t.Fatal("good names refused")
	}
}

// fakeAvahi models the device: conf file, init-script state, backup and restore timer.
type fakeAvahi struct {
	mu                 sync.Mutex
	installed, enabled bool
	conf, backup       string
	hasBackup, timer   bool
	savedEnabled       bool
	failOp             string
	corruptWrite       bool
}

func (f *fakeAvahi) handle(cmd string, stdin []byte) (string, uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := ""
	for _, op := range avahiOperations {
		if op.command == cmd {
			name = op.Name
		}
	}
	if name == "" {
		return "", 127
	}
	if f.failOp == name {
		return "", 1
	}
	switch name {
	case opAvahiRead.Name:
		if !f.installed {
			return "missing\n", 0
		}
		state := "disabled"
		if f.enabled {
			state = "enabled"
		}
		return state + "\n" + f.conf, 0
	case opAvahiArm.Name:
		f.backup, f.hasBackup, f.timer, f.savedEnabled = f.conf, true, true, f.enabled
	case opAvahiWrite.Name:
		f.conf = string(stdin)
		if f.corruptWrite {
			f.conf += "# tampered\n"
		}
	case opAvahiStart.Name:
		f.enabled = true
	case opAvahiStop.Name:
		f.enabled = false
	case opAvahiRestore.Name:
		f.fireTimerLocked()
	case opAvahiDisarm.Name:
		f.timer, f.hasBackup = false, false
	}
	return "", 0
}

func (f *fakeAvahi) fireTimerLocked() {
	if f.hasBackup {
		f.conf, f.hasBackup = f.backup, false
	}
	f.enabled, f.timer = f.savedEnabled, false
}

func avahiTestSpec(f *fakeAvahi) avahiSpec {
	return avahiPlanFromState(avahiState{Status: avahiStatusDisabled, Content: f.conf}, []string{"br-lan", "br-lan.30"})
}

func TestAvahiApplyAndUndoOverFakeRouter(t *testing.T) {
	t.Parallel()
	f := &fakeAvahi{installed: true, conf: avahiSample}
	deps := avahiDeps{open: startFakeSSH(t, f.handle)}
	spec := avahiTestSpec(f)
	res := updateAvahiConf(deps, spec.BeforeHash, func(c string) string { return avahiEnabledContent(c, spec) }, true)
	if res.Status != avahiApplied {
		t.Fatalf("apply: %+v", res)
	}
	if !f.enabled || f.timer || !strings.Contains(f.conf, "enable-reflector=yes") {
		t.Fatalf("device after apply: %+v", f)
	}
	res = updateAvahiConf(deps, "", func(c string) string { return avahiRevertedContent(c, spec) }, false)
	if res.Status != avahiApplied || f.enabled || f.conf != avahiSample {
		t.Fatalf("undo: %+v\n%+v", res, f)
	}
}

func TestAvahiRefusesWhenMissingOrChanged(t *testing.T) {
	t.Parallel()
	f := &fakeAvahi{conf: avahiSample}
	deps := avahiDeps{open: startFakeSSH(t, f.handle)}
	id := func(c string) string { return c }
	if r := updateAvahiConf(deps, "", id, true); r.Status != avahiRefused || !strings.Contains(r.Detail, "not installed") {
		t.Fatalf("missing: %+v", r)
	}
	f.installed = true
	if r := updateAvahiConf(deps, "stale", id, true); r.Status != avahiRefused || f.timer {
		t.Fatalf("changed: %+v", r)
	}
}

func TestAvahiFailuresRollBack(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, fail string }{
		{"write", opAvahiWrite.Name}, {"start", opAvahiStart.Name}, {"running", opAvahiRunning.Name}, {"disarm", opAvahiDisarm.Name},
	} {
		f := &fakeAvahi{installed: true, conf: avahiSample}
		deps := avahiDeps{open: startFakeSSH(t, f.handle)}
		spec := avahiTestSpec(f)
		f.failOp = tc.fail
		res := updateAvahiConf(deps, spec.BeforeHash, func(c string) string { return avahiEnabledContent(c, spec) }, true)
		if res.Status != avahiRolledBack || f.conf != avahiSample || f.enabled {
			t.Fatalf("%s: %+v device %+v", tc.name, res, f)
		}
	}
	// read-back mismatch
	f := &fakeAvahi{installed: true, conf: avahiSample, corruptWrite: true}
	deps := avahiDeps{open: startFakeSSH(t, f.handle)}
	spec := avahiTestSpec(f)
	res := updateAvahiConf(deps, spec.BeforeHash, func(c string) string { return avahiEnabledContent(c, spec) }, true)
	if res.Status != avahiRolledBack || f.conf != avahiSample {
		t.Fatalf("corrupt: %+v", res)
	}
}

func TestAvahiTimerRestoresWhenLinkLost(t *testing.T) {
	t.Parallel()
	f := &fakeAvahi{installed: true, conf: avahiSample}
	deps := avahiDeps{open: startFakeSSH(t, f.handle)}
	spec := avahiTestSpec(f)
	s, err := deps.open()
	if err != nil {
		t.Fatal(err)
	}
	s.execute(opAvahiArm, []byte("60\n"))
	s.runWriteRaw(opAvahiWrite, []byte(avahiEnabledContent(f.conf, spec)))
	s.Close()
	f.mu.Lock()
	f.fireTimerLocked()
	f.mu.Unlock()
	if f.conf != avahiSample || f.enabled {
		t.Fatalf("timer did not restore: %+v", f)
	}
}

func TestDeviceGateCoversVLAN2Runs(t *testing.T) {
	found := false
	for _, c := range deviceBusyChecks {
		if c.kind == busyVLAN && strings.Contains(c.sql, "vlan2_runs") && strings.Contains(c.sql, "'undoing'") {
			found = true
		}
	}
	if !found {
		t.Fatal("a running VLAN phase 2 apply or undo must block other jobs on the same device")
	}
}
