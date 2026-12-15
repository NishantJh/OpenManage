package main

import (
	"context"
	"sort"
	"strings"
	"time"
)

// Health check after a restore (settings-write audit W4). A restored device that boots and
// answers SSH can still have no Wi-Fi, no DHCP or no internet. A senior admin looks at what the
// restored configuration says should be running and at the line, then tells the person plainly.

var (
	restoreHealthWait     = 2 * time.Minute // radios, dnsmasq and PPPoE need a moment after boot
	restoreHealthInterval = 10 * time.Second
)

// restoreExpectOperation reads, from the restored configuration, which radios should be up
// (not disabled, with at least one Wi-Fi interface) and whether dnsmasq should be serving.
var restoreExpectOperation = operation{
	Name: "restore_expect", Label: "What the restored configuration expects", Class: operationRead, Roles: rolesAdmin,
	Timeout: changeStepTimeout, OutputLimit: 4 * 1024, Audit: auditBestEffort,
	command: `for r in $(uci -q show wireless | sed -n 's/^wireless\.\([^.=]*\)=wifi-device$/\1/p'); do ` +
		`[ "$(uci -q get wireless.$r.disabled)" = 1 ] && continue; ` +
		`uci -q show wireless | grep -q "^wireless\.[^.]*\.device='$r'$" && echo "radio=$r"; done; ` +
		`if [ -n "$(uci -q get dhcp.@dnsmasq[0])" ] && [ "$(uci -q get dhcp.lan.ignore)" != 1 ]; then echo dnsmasq=1; fi; true`,
}

type restoreExpect struct {
	Radios  []string
	Dnsmasq bool
}

func parseRestoreExpect(output string) restoreExpect {
	var e restoreExpect
	for _, line := range strings.Split(output, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		switch {
		case !ok:
		case k == "radio" && v != "":
			e.Radios = append(e.Radios, v)
		case k == "dnsmasq" && v == "1":
			e.Dnsmasq = true
		}
	}
	sort.Strings(e.Radios)
	return e
}

// restoreHealthProblem says what is wrong after the restore, or "". Internet reach is compared
// with the same probe taken before the restore, so a line that was already down is not blamed.
func restoreHealthProblem(exp restoreExpect, h applyHealth, wanBefore, wanAfter applyWANProbe) string {
	var problems []string
	if exp.Dnsmasq && h.DnsmasqKnown && !h.DnsmasqRunning {
		problems = append(problems, "DHCP and DNS (dnsmasq) is not running")
	}
	if h.RadiosKnown {
		var down []string
		for _, r := range exp.Radios {
			if up, present := h.RadiosUp[r]; present && !up {
				down = append(down, r)
			}
		}
		if len(down) > 0 {
			problems = append(problems, "Wi-Fi is not up ("+strings.Join(down, ", ")+")")
		}
	}
	if msg := wanBefore.compareWAN(wanAfter); msg != "" {
		problems = append(problems, msg)
	}
	return strings.Join(problems, "; ")
}

// restoreBaseline is the internet probe taken before the restore. Not known means no judgement.
func (a *app) restoreBaseline(ctx context.Context, deviceID string) applyWANProbe {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return applyWANProbe{}
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return applyWANProbe{}
	}
	defer session.Close()
	return readApplyWANProbe(session)
}

// waitRestoreHealth polls until the restored device is healthy or restoreHealthWait is over,
// and returns the last problem ("" when healthy or when nothing could be read).
func (a *app) waitRestoreHealth(ctx context.Context, deviceID string, wanBefore applyWANProbe) string {
	deadline := time.Now().Add(restoreHealthWait)
	last := ""
	for {
		last = a.readRestoreHealth(ctx, deviceID, wanBefore)
		if last == "" || time.Now().Add(restoreHealthInterval).After(deadline) {
			return last
		}
		select {
		case <-time.After(restoreHealthInterval):
		case <-ctx.Done():
			return last
		}
	}
}

func (a *app) readRestoreHealth(ctx context.Context, deviceID string, wanBefore applyWANProbe) string {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return ""
	}
	session, err := openDeviceSession(ctx, target, 15*time.Second)
	if err != nil {
		return ""
	}
	defer session.Close()
	res := session.run(restoreExpectOperation)
	h, ok := readApplyHealth(session)
	if res.Status != "ok" || !ok {
		return ""
	}
	return restoreHealthProblem(parseRestoreExpect(res.Output), h, wanBefore, readApplyWANProbe(session))
}
