package main

import (
	"encoding/binary"
	"net"
	"strconv"
	"strings"
)

// Typed safety guards that apply to every batch, including the ones internal runners build.

// apDHCPGuard rejects DHCP pool allocation on an access point that is not the DHCP host.
// Such a device can still switch its own DHCP off (ignore) and set DNS fields.
func apDHCPGuard(role string, dhcpHost bool, items []configBatchItem) string {
	if role == "router" || dhcpHost {
		return ""
	}
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "dhcp" {
			continue
		}
		switch f.Option {
		case "start", "limit", "dhcp_option":
			return "this device is an access point and does not hand out leases; change DHCP pools on the router"
		case "ignore":
			if item.NewValue == "0" || item.Remove {
				return "this device is an access point and must keep its DHCP server off; enable DHCP on the router"
			}
		}
	}
	return ""
}

// dhcpPoolRangeGuard keeps a changed pool inside its interface subnet and away from the
// interface's own address, so a bad start/limit cannot lock out the router.
func dhcpPoolRangeGuard(cfg uciConfig, items []configBatchItem) string {
	type pool struct {
		section, iface string
		start, limit   int
		hasStart       bool
		hasLimit       bool
	}
	pools := map[string]*pool{}
	changed := map[string]string{}
	for _, item := range items {
		changed[item.Setting] = item.NewValue
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "dhcp" {
			continue
		}
		if f.Option != "start" && f.Option != "limit" {
			continue
		}
		value, err := strconv.Atoi(item.NewValue)
		if err != nil {
			continue
		}
		p := pools[f.Section]
		if p == nil {
			p = &pool{section: f.Section, iface: cfg["dhcp."+f.Section+".interface"]}
			pools[f.Section] = p
		}
		if f.Option == "start" {
			p.start, p.hasStart = value, true
		} else {
			p.limit, p.hasLimit = value, true
		}
	}
	for _, p := range pools {
		if p.iface == "" {
			continue
		}
		ipValue := cfg["network."+p.iface+".ipaddr"]
		maskValue := cfg["network."+p.iface+".netmask"]
		if v, ok := changed["network."+p.iface+".ipaddr"]; ok {
			ipValue = v
		}
		if v, ok := changed["network."+p.iface+".netmask"]; ok {
			maskValue = v
		}
		// First address only; a CIDR address ("192.168.1.1/24") carries its own mask.
		subnet, ok := parseSubnet(firstAddressValue(ipValue), strings.TrimSpace(maskValue))
		if !ok {
			continue
		}
		ones, _ := subnet.network.Mask.Size()
		if ones >= 31 {
			continue
		}
		ip := net.ParseIP(subnet.Router).To4()
		mask := subnet.network.Mask
		// The pool is judged as start+limit together. A value not in this batch comes from
		// the device (an unset option uses the dnsmasq default), so a one-field change is
		// still checked against the other one.
		if !p.hasStart {
			value, ok := parseUCIInt(cfg["dhcp."+p.section+".start"], defaultPoolStart)
			if !ok {
				continue
			}
			p.start = value
		}
		if !p.hasLimit {
			value, ok := parseUCIInt(cfg["dhcp."+p.section+".limit"], defaultPoolLimit)
			if !ok {
				continue
			}
			p.limit = value
		}
		network := binary.BigEndian.Uint32(ip.Mask(mask))
		first := network + uint32(p.start)
		last := first + uint32(p.limit) - 1
		broadcast := network + (1 << uint(32-ones)) - 1
		router := binary.BigEndian.Uint32(ip)
		if p.start < 1 || p.limit < 1 || last >= broadcast || (router >= first && router <= last) {
			return "the DHCP pool must stay inside this interface's subnet and must not include the router's own address"
		}
	}
	return ""
}

// settingsGuardMessage runs every typed guard for a device.
func settingsGuardMessage(role string, dhcpHost bool, cfg uciConfig, items []configBatchItem) string {
	if msg := apDHCPGuard(role, dhcpHost, items); msg != "" {
		return msg
	}
	return dhcpPoolRangeGuard(cfg, items)
}
