package settingscatalog

import (
	"regexp"
)

// Firewall zones are found by their type and shown by their name, never by position: the
// order of zones differs between devices and changes when a zone is added.
var firewallKeyPattern = regexp.MustCompile(`^firewall\.(@zone\[[0-9]{1,3}\]|[A-Za-z0-9_-]{1,48})\.(input|output|forward)$`)

func FirewallFieldByKey(key string) (Field, bool) {
	m := firewallKeyPattern.FindStringSubmatch(key)
	if m == nil {
		return Field{}, false
	}
	return FirewallZoneField(m[1], m[2], ""), true
}

// FirewallZoneField builds one policy field of a zone. The section must be a zone on the
// device before the field is read or written.
func FirewallZoneField(section, option, zoneName string) Field {
	label, risk := "Zone "+option, RiskManagement
	if zoneName != "" {
		label = zoneName + " zone " + option
	}
	help := map[string]string{
		"input":   "Default policy for traffic entering this zone.",
		"output":  "Default policy for traffic leaving this zone.",
		"forward": "Default policy for traffic forwarded through this zone.",
	}[option]
	if option == "forward" {
		risk = RiskDisruptive
	}
	f := EnumField("firewall."+section+"."+option, label, "firewall", section, option, risk, help, "ACCEPT", "REJECT", "DROP")
	f.SectionType = "zone"
	return f
}
