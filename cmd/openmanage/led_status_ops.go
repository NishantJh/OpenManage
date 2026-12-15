package main

import (
	"strconv"
	"strings"
	"time"
)

// Status light device operations (docs/dev/design/led-status.md). All three write only
// /sys/class/leds at run time. Nothing reaches flash. Each LED name and value is checked twice:
// in Go and in a fixed shell case pattern.

// ledProbeOperation reads what the status light needs to judge: the default route, its driver
// (a USB or mobile modem shows as one), gateway reach and internet reach. Read-only.
var ledProbeOperation = operation{
	Name: "led_status_probe", Label: "Status light check", Class: operationRead, Roles: readOnlyRoles,
	Timeout: 15 * time.Second, OutputLimit: 1024, Audit: auditBestEffort,
	command: `r=$(route -n 2>/dev/null | awk '$1=="0.0.0.0"{print $2, $8; exit}'); gw=${r% *}; dev=${r#* }; ` +
		`echo "gw=$gw"; echo "dev=$dev"; ` +
		`[ -n "$dev" ] && { drv=$(readlink "/sys/class/net/$dev/device/driver" 2>/dev/null); echo "drv=${drv##*/}"; }; ` +
		`[ -n "$gw" ] && { ping -c 2 -W 2 "$gw" >/dev/null 2>&1 && echo gwok=1 || echo gwok=0; }; ` +
		`for f in /etc/rc.d/S*; do [ -e "$f" ] || continue; n=${f##*/S[0-9][0-9]}; case "$n" in led) ;; *led*) echo "ledsvc=$n" ;; esac; done; ` +
		`ping -c 2 -W 2 1.1.1.1 >/dev/null 2>&1 && echo net=1 || echo net=0; true`,
}

// ledApplyOperation sets one LED: trigger none, timer or pattern, with its values.
var ledApplyOperation = operation{
	Name: "led_status_apply", Label: "Set the status light", Class: operationWrite, Roles: rolesOperate,
	Timeout: 10 * time.Second, OutputLimit: 512, Audit: auditTransactional,
	command: `read -r p; f() { printf '%s' "$p" | jsonfilter -e "@.$1" 2>/dev/null; }; ` +
		`l=$(f led); t=$(f trigger); b=$(f brightness); on=$(f delay_on); off=$(f delay_off); i=$(f intensity); pt=$(f pattern); ` +
		`[ -n "$l" ] && case "$l$t$b$on$off" in *[!A-Za-z0-9_.:-]*) exit 2 ;; esac && case "$i$pt" in *[!0-9\ ]*) exit 2 ;; esac && ` +
		`case "$t" in none|timer|pattern) ;; *) exit 2 ;; esac && d="/sys/class/leds/$l" && [ -d "$d" ] || exit 2; ` +
		`echo none > "$d/trigger" || exit 1; ` +
		`[ -n "$i" ] && [ -e "$d/multi_intensity" ] && { echo "$i" > "$d/multi_intensity" || exit 1; }; ` +
		`echo "${b:-0}" > "$d/brightness" || exit 1; ` +
		`case "$t" in timer) echo timer > "$d/trigger" && echo "$on" > "$d/delay_on" && echo "$off" > "$d/delay_off" || exit 1 ;; ` +
		`pattern) echo pattern > "$d/trigger" && echo "$pt" > "$d/pattern" || exit 1 ;; esac; echo ok`,
}

// ledRestoreOperation puts one LED back to the trigger and brightness it had before.
var ledRestoreOperation = operation{
	Name: "led_status_restore", Label: "Restore the status light", Class: operationWrite, Roles: rolesOperate,
	Timeout: 10 * time.Second, OutputLimit: 512, Audit: auditTransactional,
	command: `read -r p; f() { printf '%s' "$p" | jsonfilter -e "@.$1" 2>/dev/null; }; l=$(f led); t=$(f trigger); b=$(f brightness); ` +
		`[ -n "$l" ] && [ -n "$t" ] && case "$l$t$b" in *[!A-Za-z0-9_.:-]*) exit 2 ;; esac && d="/sys/class/leds/$l" && [ -d "$d" ] || exit 2; ` +
		`echo "$t" > "$d/trigger" || exit 1; if [ "$t" = none ]; then echo "${b:-0}" > "$d/brightness" || exit 1; fi; echo ok`,
}

// ledReloadOperation lets the stock led script re-apply the device's own system.led settings.
// Without the script (a minimal image) it does nothing.
var ledReloadOperation = operation{
	Name: "led_status_reload", Label: "Re-apply the device's own lights", Class: operationWrite, Roles: rolesOperate,
	Timeout: 15 * time.Second, OutputLimit: 512, Audit: auditTransactional,
	command: `[ -x /etc/init.d/led ] && /etc/init.d/led restart >/dev/null 2>&1; echo ok`,
}

// ledProbe is what the probe printed.
type ledProbe struct {
	Gateway, Dev, Driver string
	// OtherService names a boot service with "led" in its name (other than the stock led
	// script). Such a service often rewrites the same lights.
	OtherService     string
	GatewayOK, NetOK bool
	Known            bool
}

func parseLEDProbe(out string) ledProbe {
	var p ledProbe
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "gw":
			p.Gateway = ledToken(v)
		case "dev":
			p.Dev = ledToken(v)
		case "drv":
			p.Driver = ledToken(v)
		case "ledsvc":
			if p.OtherService == "" {
				p.OtherService = ledToken(v)
			}
		case "gwok":
			p.GatewayOK = v == "1"
		case "net":
			p.NetOK, p.Known = v == "1", true
		}
	}
	return p
}

// ledToken keeps a short device or driver name and drops anything odd.
func ledToken(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 40 || strings.ContainsAny(s, " \t\"'\\;|&$\x60<>") {
		return ""
	}
	return s
}

var ledTetherDrivers = map[string]bool{"rndis_host": true, "cdc_ether": true, "cdc_ncm": true, "cdc_mbim": true, "cdc_eem": true,
	"qmi_wwan": true, "ipheth": true, "huawei_cdc_ncm": true, "sierra_net": true}

// ledStateFrom judges the state from the probe and the device status ("online" or "degraded").
// judge "gateway" ignores the internet reach (an IoT or guest device that is walled off).
func ledStateFrom(p ledProbe, status, judge string) string {
	switch {
	case !p.Known:
		return ""
	case p.Gateway == "" || !p.GatewayOK:
		return ledLinkDown
	case judge != "gateway" && !p.NetOK:
		return ledNoInternet
	case status == "degraded":
		return ledAttention
	case ledTetherDrivers[p.Driver] || strings.HasPrefix(p.Dev, "wwan") || strings.HasPrefix(p.Dev, "usb"):
		return ledTether
	}
	return ledOK
}

func ledApplyInput(a ledAction) map[string]string {
	m := map[string]string{"led": a.LED, "trigger": a.Trigger, "brightness": strconv.Itoa(a.Brightness)}
	if a.Trigger == "timer" {
		m["delay_on"], m["delay_off"] = strconv.Itoa(a.DelayOn), strconv.Itoa(a.DelayOff)
	}
	if a.Intensity != "" {
		m["intensity"] = a.Intensity
	}
	if a.Pattern != "" {
		m["pattern"] = a.Pattern
	}
	return m
}
