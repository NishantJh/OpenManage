package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Pillar 11 S7c (docs/updateplan-build.md): the fixed, server-owned checks behind the
// runbooks. Every command is a constant with its own timeout and output limit; nothing from
// the browser or the device ever becomes command text, and no raw output is kept.

const triageCheckTimeout = 10 * time.Second

// triageDevice is the read side of a device session, narrowed so a test can fake it.
type triageDevice interface {
	run(op operation) operationResult
}

func triageOperation(name, label, command string) operation {
	return operation{
		Name: name, Label: label, Class: operationRead, Roles: []string{"admin"},
		Timeout: triageCheckTimeout, OutputLimit: 32 * 1024, Audit: auditBestEffort,
		command: command,
	}
}

var (
	opTriageRouteDump = triageOperation("triage_route_dump", "Internet route",
		"ubus call network.interface dump")
	opTriagePing = triageOperation("triage_ping", "Reach a public address",
		"ping -c 3 -W 2 1.1.1.1")
	opTriageDNS = triageOperation("triage_dns", "Look up a name",
		"nslookup one.one.one.one")
)

// triageRoute is the part of one network.interface dump entry the check needs.
type triageRoute struct {
	Interface string `json:"interface"`
	Up        bool   `json:"up"`
	Route     []struct {
		Target string `json:"target"`
		Mask   int    `json:"mask"`
	} `json:"route"`
}

type triageRouteDump struct {
	Interface []triageRoute `json:"interface"`
}

// triageDefaultRoute reports whether any interface carries an IPv4 default route, and on
// which interface. A22: this is the interface the router would send internet traffic out.
type triageDefaultRoute struct {
	Checked bool
	Found   bool
	Iface   string
}

func parseDefaultRoute(output string) (triageDefaultRoute, error) {
	var dump triageRouteDump
	if err := json.Unmarshal([]byte(output), &dump); err != nil {
		return triageDefaultRoute{}, err
	}
	for _, iface := range dump.Interface {
		for _, route := range iface.Route {
			if route.Mask == 0 && (route.Target == "0.0.0.0" || route.Target == "") && iface.Up {
				name := iface.Interface
				if name == "" {
					name = "the internet"
				}
				return triageDefaultRoute{Checked: true, Found: true, Iface: name}, nil
			}
		}
	}
	return triageDefaultRoute{Checked: true}, nil
}

// zeroPacketLoss reads ping's summary line instead of trusting the exit status, because
// some builds exit zero after a partial loss.
func zeroPacketLoss(output string) bool {
	lower := strings.ToLower(output)
	i := strings.Index(lower, "% packet loss")
	if i < 0 {
		return false
	}
	fields := strings.Fields(lower[:i])
	if len(fields) == 0 {
		return false
	}
	loss, err := strconv.ParseFloat(strings.TrimSuffix(fields[len(fields)-1], ","), 64)
	return err == nil && loss == 0
}

// dnsAnswered reports whether the device resolver returned an address for the fixed name.
// BusyBox prints the resolver's own "Server:" / "Address:" header before it queries, so an
// "address" anywhere is not enough: the answer must follow the Name line.
func dnsAnswered(res operationResult) bool {
	if res.Status != "ok" {
		return false
	}
	lower := strings.ToLower(res.Output)
	for _, bad := range []string{"can't resolve", "cannot resolve", "nxdomain", "server can't find",
		"unknown host", "not found", "connection timed out", "no servers could be reached",
		"connection refused", "communications error"} {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	lines := strings.Split(lower, "\n")
	nameAt := -1
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "name:") && strings.TrimSpace(strings.TrimPrefix(line, "name:")) != "" {
			nameAt = i
			break
		}
	}
	if nameAt < 0 {
		return false
	}
	for _, line := range lines[nameAt+1:] {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "address") {
			continue
		}
		value := line
		if i := strings.Index(value, ":"); i >= 0 {
			value = strings.TrimSpace(value[i+1:])
		}
		if net.ParseIP(strings.TrimSuffix(value, ".")) != nil {
			return true
		}
	}
	return false
}

// runInternetDownChecks asks the router for its internet route, reaches a fixed public
// address and looks up a fixed name. Results never include the raw output.
func runInternetDownChecks(ctx context.Context, session triageDevice, report func(key, status, detail string)) diagVerdict {
	report("route", "running", "")
	route := triageDefaultRoute{}
	if ctx.Err() != nil {
		report("route", "failed", "The check ran out of time before it could ask the router.")
	} else if res := session.run(opTriageRouteDump); res.Status != "ok" {
		report("route", "failed", "The router did not answer when asked for its internet route.")
	} else if parsed, err := parseDefaultRoute(res.Output); err != nil {
		report("route", "failed", "The router's route table could not be read.")
	} else {
		route = parsed
		if parsed.Found {
			report("route", "ok", "The router sends internet traffic out through "+parsed.Iface+".")
		} else {
			report("route", "failed", "The router has no internet route: it does not know where to send traffic.")
		}
	}

	report("ping", "running", "")
	pingOK := false
	if ctx.Err() != nil {
		report("ping", "failed", "The check ran out of time before it could reach a public address.")
	} else if res := session.run(opTriagePing); res.Status == "ok" && zeroPacketLoss(res.Output) {
		pingOK = true
		report("ping", "ok", "The router reached a public address.")
	} else {
		report("ping", "failed", "The router could not reach a public address.")
	}

	report("dns", "running", "")
	dnsOK := false
	if ctx.Err() != nil {
		report("dns", "failed", "The check ran out of time before it could look up a name.")
	} else if res := session.run(opTriageDNS); dnsAnswered(res) {
		dnsOK = true
		report("dns", "ok", "The router looked up a name.")
	} else {
		report("dns", "failed", "The router could not look up a name.")
	}
	if ctx.Err() != nil {
		return inconclusiveVerdict()
	}
	return internetDownVerdict(route, pingOK, dnsOK)
}

// internetDownVerdict uses the public ping and the name lookup together. A missing route is
// a useful extra fact, but a gateway that drops ping is normal, so nothing here pings it.
// Working internet always wins over an unreadable or empty route table.
func internetDownVerdict(route triageDefaultRoute, pingOK, dnsOK bool) diagVerdict {
	if pingOK && dnsOK {
		return diagVerdict{
			Code: "internet_ok", Severity: "note",
			Text:     "The router can reach the internet and look up names. If one device is still offline, run the check for that device.",
			Evidence: attentionEvidence{Figures: []attentionFigure{{Label: "Public address reached", Value: 1}, {Label: "Name looked up", Value: 1}}},
		}
	}
	action := &attentionAction{Kind: "navigate", Path: "/devices", Label: "Open devices"}
	if !pingOK && !dnsOK {
		if route.Checked && !route.Found {
			return diagVerdict{
				Code: "no_route", Severity: "warning",
				Text: "The router does not have an internet route and cannot reach the internet. Check the cable between the router and the modem, and that the modem's internet light is on, then run the check again.",
				Evidence: attentionEvidence{
					Figures: []attentionFigure{{Label: "Default route found", Value: 0}},
				},
				Action: action,
			}
		}
		return diagVerdict{
			Code: "no_internet", Severity: "warning",
			Text: "The router cannot reach the internet. Check that the modem has power and that the cable to the router is plugged in at both ends, then run the check again. If the modem shows an error light, restart it and wait two minutes.",
			Evidence: attentionEvidence{
				Figures: []attentionFigure{{Label: "Public address reached", Value: 0}, {Label: "Name looked up", Value: 0}},
			},
			Action: action,
		}
	}
	if pingOK {
		return diagVerdict{
			Code: "dns_failing", Severity: "warning",
			Text: "The internet works, but the router could not look up a name. Set the router's DNS server to 1.1.1.1 (or the one your provider gave you), then run the check again.",
			Evidence: attentionEvidence{
				Figures: []attentionFigure{{Label: "Public address reached", Value: 1}, {Label: "Name looked up", Value: 0}},
			},
			Action: action,
		}
	}
	return diagVerdict{
		Code: "partial_internet", Severity: "note",
		Text: "The router looked up a name but could not reach a public address. A filter, firewall or provider setting may be blocking some traffic.",
		Evidence: attentionEvidence{
			Figures: []attentionFigure{{Label: "Public address reached", Value: 0}, {Label: "Name looked up", Value: 1}},
		},
		Action: action,
	}
}

// routerUnreachableVerdict is what an internet check can say when SSH never connects.
func routerUnreachableVerdict() diagVerdict {
	return diagVerdict{
		Code: "router_unreachable", Severity: "problem",
		Text:   "OpenManage could not reach the router. Check that it has power, then run the check again. If it stays unreachable, the router may have restarted or changed address.",
		Action: &attentionAction{Kind: "navigate", Path: "/devices", Label: "Open devices"},
	}
}

// inconclusiveVerdict speaks up when the check ran out of time instead of guessing.
func inconclusiveVerdict() diagVerdict {
	return diagVerdict{
		Code: "inconclusive", Severity: "note",
		Text: "The check could not finish in time, so there is no answer yet. Run it again in a moment.",
	}
}

func historyUnavailableVerdict() diagVerdict {
	return diagVerdict{
		Code: "history_unavailable", Severity: "note",
		Text: "OpenManage could not read the Wi-Fi history just now. Try the check again in a moment.",
	}
}

func trackingOffVerdict() diagVerdict {
	return diagVerdict{
		Code: "tracking_off", Severity: "note",
		Text:   "Client tracking is off, so OpenManage cannot see Wi-Fi drops. Turn it on in Settings, let it collect for a day, then run this check again.",
		Action: &attentionAction{Kind: "navigate", Path: "/preferences", Label: "Open settings"},
	}
}

func notEnoughHistoryVerdict() diagVerdict {
	return diagVerdict{
		Code: "not_enough_history", Severity: "note",
		Text:   "Client tracking is on, but there is less than a day of Wi-Fi history yet. Try this check again tomorrow.",
		Action: &attentionAction{Kind: "navigate", Path: "/preferences", Label: "Open settings"},
	}
}

// deviceMissingVerdict turns one reachability result into plain words.
func deviceMissingVerdict(name string, reachable bool) diagVerdict {
	if reachable {
		return diagVerdict{
			Code: "device_reachable", Severity: "note",
			Text: name + " answers on your network. If an app still cannot reach it, the problem is probably in the app or in the address it uses.",
		}
	}
	return diagVerdict{
		Code: "device_unreachable", Severity: "problem",
		Text: name + " did not answer on the connection OpenManage uses to manage it. Check that it has power, that its network cable is plugged in at both ends, and that its light is on. For a Wi-Fi device, move it closer to an access point. Then run the check again. Only devices added to OpenManage can be checked this way.",
	}
}

// homeWifiTrouble is one client that failed at least one of the S7a rules.
type homeWifiTrouble struct {
	Label    string
	Verdicts []diagVerdict
}

func troublePhrase(code string) string {
	switch code {
	case "far_ap":
		return "stayed on a weak access point while a stronger one was in range"
	case "weak_signal":
		return "had weak signal for hours"
	case "many_drops":
		return "dropped and reconnected often"
	case "ping_pong":
		return "moved back and forth between access points"
	}
	return ""
}

// wifiDropsVerdict summarizes the S7a rules across every tracked client.
func wifiDropsVerdict(findings []homeWifiTrouble, now time.Time) diagVerdict {
	if len(findings) == 0 {
		return diagVerdict{
			Code: "wifi_ok", Severity: "note",
			Text:     "No device dropped, moved back and forth or sat on a weak access point for long in the last day.",
			Evidence: attentionEvidence{From: attentionTime(now.Add(-diagWindow)), To: attentionTime(now)},
		}
	}
	names := make([]string, 0, 3)
	worst := 2
	for _, f := range findings {
		for _, v := range f.Verdicts {
			if r := attentionSeverityRank(v.Severity); r < worst {
				worst = r
			}
		}
	}
	severity := []string{"problem", "warning", "note"}[min(worst, 2)]
	maxPhrases := 2
	if len(findings) > 2 {
		maxPhrases = 1
	}
	for _, f := range findings[:min(len(findings), 3)] {
		phrases := []string{}
		for _, v := range f.Verdicts {
			if p := troublePhrase(v.Code); p != "" && len(phrases) < maxPhrases {
				phrases = append(phrases, p)
			}
		}
		label := f.Label
		if label == "" {
			label = "A device"
		}
		if len(phrases) > 0 {
			names = append(names, label+" ("+strings.Join(phrases, " and ")+")")
		} else {
			names = append(names, label)
		}
	}
	text := ""
	switch len(findings) {
	case 1:
		text = names[0] + " had trouble in the last day."
	case 2:
		text = names[0] + " and " + names[1] + " had trouble in the last day."
	default:
		text = strings.Join(names, ", ")
		if more := len(findings) - len(names); more > 0 {
			text += " and " + fmt.Sprintf("%d more", more)
		}
		text += " had trouble in the last day."
	}
	text += " Open Wi-Fi advice for what to change."
	return diagVerdict{
		Code: "wifi_trouble", Severity: severity, Text: text,
		Evidence: attentionEvidence{From: attentionTime(now.Add(-diagWindow)), To: attentionTime(now),
			Figures: []attentionFigure{{Label: "Devices with trouble", Value: float64(len(findings))}}},
		Action: &attentionAction{Kind: "navigate", Path: "/configuration", Label: "Open Wi-Fi advice"},
	}
}

// defaultTriageReach dials the device's management port from the server. The address is an
// inventory address that the caller has already checked is private.
func defaultTriageReach(ctx context.Context, address string) error {
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(address, "22"))
	if err != nil {
		return err
	}
	return conn.Close()
}
