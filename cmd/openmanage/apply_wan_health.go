package main

import (
	"strings"
	"time"
)

// Internet check around a router or network apply (settings-write audit W1). The engine's
// read-back proves OpenManage can still SSH in over the LAN, which is also true when the line
// is dead: a wrong PPPoE login, a firewall zone that no longer forwards, a default route that
// points nowhere. A senior admin pings the gateway, a public address and a name before and after
// and undoes the change when something that worked stopped working. Something that was already
// down before the change is never blamed on it.

// wanWatchedConfigs are the configs whose change can stop the line or the forwarding.
var wanWatchedConfigs = map[string]bool{"network": true, "firewall": true, "sqm": true, "mwan3": true}

// watchesWAN says whether the change can touch internet reach. Empty means unknown: watch.
func watchesWAN(touched []string) bool {
	if len(touched) == 0 {
		return true
	}
	for _, c := range touched {
		if wanWatchedConfigs[c] {
			return true
		}
	}
	return false
}

// applyWANProbeOperation is one fixed, short read: the default gateway, two pings to it, two to
// a public address (a second public address only when the first fails) and one name lookup
// through the device's own resolver. About 10 s at the worst, so it fits the rollback window.
var applyWANProbeOperation = operation{
	Name: "apply_wan_probe", Label: "Internet reach", Class: operationRead, Roles: rolesAdmin,
	Timeout: 25 * time.Second, OutputLimit: 4 * 1024, Audit: auditBestEffort,
	command: `gw=$(route -n 2>/dev/null | awk '$1=="0.0.0.0"{print $2; exit}'); ` +
		`echo "gw=$gw"; ` +
		`if [ -n "$gw" ] && ping -c 2 -W 2 "$gw" >/dev/null 2>&1; then echo gwok=1; else echo gwok=0; fi; ` +
		`if ping -c 2 -W 2 1.1.1.1 >/dev/null 2>&1 || ping -c 2 -W 2 9.9.9.9 >/dev/null 2>&1; then echo netok=1; else echo netok=0; fi; ` +
		`if nslookup openwrt.org 2>&1 | awk '/^Name:/{f=1} f&&/^Address/{r=1} END{exit !r}'; then echo dnsok=1; else echo dnsok=0; fi; true`,
}

// applyWANProbe is the result of one probe.
type applyWANProbe struct {
	Known     bool   // the read answered and had a default route to judge
	Gateway   string // default gateway, empty when the device has no default route
	GatewayOK bool
	PublicOK  bool
	DNSOK     bool
}

func parseApplyWANProbe(output string) applyWANProbe {
	var p applyWANProbe
	seen := 0
	for _, line := range strings.Split(output, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "gw":
			p.Gateway = strings.TrimSpace(v)
			seen++
		case "gwok":
			p.GatewayOK = v == "1"
			seen++
		case "netok":
			p.PublicOK = v == "1"
			seen++
		case "dnsok":
			p.DNSOK = v == "1"
			seen++
		}
	}
	p.Known = seen == 4
	return p
}

func readApplyWANProbe(session *deviceSession) applyWANProbe {
	res := session.run(applyWANProbeOperation)
	if res.Status != "ok" {
		return applyWANProbe{}
	}
	return parseApplyWANProbe(res.Output)
}

// compareWAN returns why internet reach got worse after the apply, or "". Only what worked
// before counts. A device with no default route before has nothing to lose here.
func (before applyWANProbe) compareWAN(after applyWANProbe) string {
	if !before.Known || !after.Known {
		return ""
	}
	switch {
	case before.PublicOK && !after.PublicOK:
		return "the internet stopped working (no public address answers a ping)"
	case before.GatewayOK && !after.GatewayOK:
		return "the device can no longer reach its gateway"
	case before.DNSOK && !after.DNSOK && after.PublicOK:
		return "the internet answers pings but names no longer resolve"
	}
	return ""
}
