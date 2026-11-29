package vlanplan

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// PlanAccessPort moves chosen free wired bridge ports onto vlanID untagged with PVID
// (phase V6, opt-in only). It mutates cfg in place and records findings on blockers:
// missing disconnect acknowledgement, unknown/non-bridge ports, trunk/uplink ports, or
// stripping the last management port from VLAN 1.
func PlanAccessPort(t Target, vlanID int, trunkPorts map[string]bool, accessPorts []string, ackDisconnect bool, d *Device, findings *[]Finding) {
	if len(accessPorts) == 0 {
		return
	}
	addBlocker := func(code, text string) {
		*findings = append(*findings, Finding{
			Severity:   "blocker",
			Code:       code,
			DeviceID:   d.DeviceID,
			DeviceName: d.DeviceName,
			Text:       text,
		})
	}
	if !ackDisconnect {
		addBlocker("access_port_ack_required", "Tick the disconnect acknowledgement before moving wired ports to this VLAN.")
		return
	}

	bridgeSet := make(map[string]bool, len(t.Net.BridgePorts))
	for _, p := range t.Net.BridgePorts {
		bridgeSet[p] = true
	}

	seen := map[string]bool{}
	var valid []string
	for _, raw := range accessPorts {
		port := strings.TrimSpace(raw)
		if port == "" || seen[port] {
			continue
		}
		seen[port] = true
		if !bridgeSet[port] {
			addBlocker("access_port_unknown", fmt.Sprintf("Port %q is not part of bridge %s.", port, t.Bridge))
			continue
		}
		if trunkPorts[port] {
			addBlocker("access_port_uplink", fmt.Sprintf("Port %s carries a trunk or uplink connection and cannot be made a VLAN access port.", port))
			continue
		}
		valid = append(valid, port)
	}
	if len(valid) == 0 {
		return
	}
	sort.Strings(valid)
	chosen := make(map[string]bool, len(valid))
	for _, p := range valid {
		chosen[p] = true
	}

	// Find VLAN 1 bridge-vlan section on t.Bridge so chosen ports can be taken off VLAN 1
	// without leaving the router with zero untagged VLAN 1 management ports.
	vlan1Sec := ""
	targetSec := ""
	wantVLAN := strconv.Itoa(vlanID)
	for _, sec := range ucicfg.Sections(t.Cfg, "network", "bridge-vlan") {
		if t.Cfg["network."+sec+".device"] != t.Bridge {
			continue
		}
		switch t.Cfg["network."+sec+".vlan"] {
		case "1":
			if vlan1Sec == "" {
				vlan1Sec = sec
			}
		case wantVLAN:
			if targetSec == "" {
				targetSec = sec
			}
		}
	}
	if targetSec == "" {
		addBlocker("access_port_no_vlan", fmt.Sprintf("Bridge VLAN %d is not present on %s.", vlanID, t.Bridge))
		return
	}

	if vlan1Sec != "" {
		existingV1 := ParseBridgeVLANPorts(t.Cfg["network."+vlan1Sec+".ports"])
		kept := make([]string, 0, len(existingV1))
		untaggedLeft := 0
		for _, mode := range existingV1 {
			if chosen[mode.Port] {
				continue
			}
			kept = append(kept, bridgeVLANPortToken(mode))
			if !mode.Tagged {
				untaggedLeft++
			}
		}
		if untaggedLeft == 0 {
			addBlocker("access_port_management", "At least one wired port must stay on VLAN 1 so management access is not cut off.")
			return
		}
		sort.Strings(kept)
		t.Cfg["network."+vlan1Sec+".ports"] = strings.Join(kept, "\n")
	}

	targetByPort := map[string]string{}
	for _, mode := range ParseBridgeVLANPorts(t.Cfg["network."+targetSec+".ports"]) {
		targetByPort[mode.Port] = bridgeVLANPortToken(mode)
	}
	for _, port := range valid {
		targetByPort[port] = port + ":u*"
	}
	targetList := make([]string, 0, len(targetByPort))
	for _, tok := range targetByPort {
		targetList = append(targetList, tok)
	}
	sort.Strings(targetList)
	t.Cfg["network."+targetSec+".ports"] = strings.Join(targetList, "\n")

	d.Summary = append(d.Summary, fmt.Sprintf("Set wired port(s) %s untagged with PVID on VLAN %d.", strings.Join(valid, ", "), vlanID))
}
