package main

import "strings"

// Role hints from lease hostnames (plan.md Section 11, phase I5). A hostname is often a reliable,
// offline signal of what a device is. OpenManage only *suggests* a role the administrator
// already defined; tagging stays a manual, audited action. A vendor/OUI lookup is not
// implemented: it would need a large table or a third party, and hostnames cover most homes.

type planRoleHint struct {
	token string
	words []string
}

var planRoleHints = []planRoleHint{
	{"infra", []string{"router", "gateway", "firewall", "switch", "openwrt", "unifi", "ubnt", "access-point", "accesspoint"}},
	{"server", []string{"server", "nas", "proxmox", "pve", "docker", "pihole", "pi-hole", "homeassistant", "home-assistant", "nuc"}},
	{"printer", []string{"printer", "print", "officejet", "deskjet", "epson", "brother", "canon"}},
	{"camera", []string{"camera", "cam", "doorbell", "reolink", "hikvision", "webcam"}},
	{"media", []string{"television", "roku", "appletv", "apple-tv", "chromecast", "firetv", "fire-tv", "soundbar", "sonos", "speaker", "playstation", "xbox", "console", "tv"}},
	{"phone", []string{"iphone", "ipad", "pixel", "galaxy", "android", "oneplus", "xiaomi", "redmi", "phone", "mobile"}},
	{"laptop", []string{"laptop", "notebook", "macbook", "thinkpad", "xps", "desktop", "computer"}},
	{"iot", []string{"esp", "tuya", "shelly", "sonoff", "tasmota", "wled", "plug", "bulb", "light", "lamp", "sensor", "thermostat", "vacuum", "robot"}},
}

// suggestPlanRole returns the name of one of the router's roles when a hostname looks like that
// kind of device. It never invents a role: an empty result means no suggestion.
func suggestPlanRole(hostname string, roles []planRole) string {
	h := strings.ToLower(strings.TrimSpace(hostname))
	if h == "" {
		return ""
	}
	for _, hint := range planRoleHints {
		matched := false
		for _, w := range hint.words {
			if strings.Contains(h, w) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		for _, r := range roles {
			name := strings.ToLower(r.Name)
			if name == hint.token || strings.Contains(name, hint.token) {
				return r.Name
			}
		}
		return ""
	}
	return ""
}
