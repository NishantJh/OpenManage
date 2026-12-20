package main

import (
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/advisor"
)

// Device types for the roaming advisor (plan.md Section 12, R5 gap). OpenManage stores no
// vendor or fingerprint data, so the type is a guess from the name the user gave the device,
// else the hostname its DHCP server knows. Nothing is stored: the guess is made each time, so
// renaming a device fixes a wrong guess. A name that matches nothing is "other".
const (
	clientTypePhone  = advisor.TypePhone
	clientTypeTablet = advisor.TypeTablet
	clientTypeLaptop = advisor.TypeLaptop
	clientTypeTV     = advisor.TypeTV
	clientTypeSmart  = advisor.TypeSmart
	clientTypeOther  = advisor.TypeOther
)

// clientTypeWords are matched as substrings of the lowercased name, first match wins, so
// "ipad" must come before "pad"-like shorter words and tablets before phones.
var clientTypeWords = []struct {
	Type  string
	Words []string
}{
	{clientTypeTablet, []string{"ipad", "tablet", "galaxy-tab", "galaxytab", "sm-t", "kindle", "fire-hd"}},
	{clientTypePhone, []string{"iphone", "android", "galaxy", "pixel", "phone", "oneplus", "xiaomi", "redmi", "huawei", "motorola"}},
	{clientTypeLaptop, []string{"macbook", "laptop", "thinkpad", "notebook", "surface", "xps", "latitude", "elitebook", "chromebook", "desktop", "-pc", "imac"}},
	{clientTypeTV, []string{"tv", "roku", "chromecast", "firetv", "fire-tv", "appletv", "apple-tv", "shield", "playstation", "xbox", "nintendo"}},
	{clientTypeSmart, []string{"echo", "alexa", "homepod", "sonos", "nest", "esp32", "esp8266", "espressif", "shelly", "tasmota", "camera", "cam-", "printer", "plug", "bulb", "sensor", "thermostat", "doorbell", "ring-", "vacuum", "roomba"}},
}

// isMobileClientType reports whether a guessed device type is a mobile device that naturally
// roams between access points. Phones, tablets and laptops are mobile; TVs, smart-home devices
// and other fixed equipment are static.
func isMobileClientType(t string) bool {
	switch t {
	case clientTypePhone, clientTypeTablet, clientTypeLaptop:
		return true
	}
	return false
}

// classifyClientType guesses a device's type from a name. Empty names are "other".
func classifyClientType(name string) string {
	n := strings.NewReplacer(" ", "-", "_", "-").Replace(strings.ToLower(strings.TrimSpace(name)))
	if n == "" {
		return clientTypeOther
	}
	for _, g := range clientTypeWords {
		for _, w := range g.Words {
			if strings.Contains(n, w) {
				return g.Type
			}
		}
	}
	return clientTypeOther
}
