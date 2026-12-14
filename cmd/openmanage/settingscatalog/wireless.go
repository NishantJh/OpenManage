package settingscatalog

import (
	"regexp"
	"strings"
)

// Wi-Fi settings belong to named or anonymous sections that differ per device, so the
// fields are built from the section name instead of a fixed list. The section's
// existence and type are checked against the live configuration before any write.
var WirelessKeyPattern = regexp.MustCompile(`^wireless\.(@?[A-Za-z0-9_-]{1,48}(?:\[[0-9]{1,3}\])?)\.([a-z0-9_]{1,24})$`)

func WirelessFieldByKey(key string) (Field, bool) {
	m := WirelessKeyPattern.FindStringSubmatch(key)
	if m == nil {
		return Field{}, false
	}
	return WirelessField(m[1], m[2])
}

func WirelessField(section, option string) (Field, bool) {
	key := "wireless." + section + "." + option
	var f Field
	switch option {
	case "ssid":
		f = SSIDField(key, "SSID", "wireless", section, option, RiskDisruptive, "Network name broadcast by this interface.")
		f.SectionType = "wifi-iface"
	case "encryption":
		f = RequireUnlock(EnumField(key, "Encryption", "wireless", section, option, RiskDisruptive, "Wireless security mode. WPA3 (SAE) and open encrypted (OWE) need a full wpad package and may not support older smart-home devices. Changing it makes every client rejoin.", "psk2", "psk2+ccmp", "psk-mixed", "sae", "sae-mixed", "owe"))
		f.SectionType = "wifi-iface"
	case "disabled":
		f = BoolField(key, "Wi-Fi", "wireless", section, option, RiskDisruptive, "Turn this Wi-Fi network on or off.")
		f.SectionType = "wifi-iface"
		f.Removable = true // a mesh-off fix undo restores "unset"
	case "wds":
		f = BoolField(key, "WDS (wireless bridging)", "wireless", section, option, RiskDisruptive, "1 lets other access points link to this one over Wi-Fi.")
		f.SectionType = "wifi-iface"
	case "hidden":
		f = BoolField(key, "Hidden network", "wireless", section, option, RiskDisruptive, "1 stops the SSID being broadcast.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "isolate":
		f = BoolField(key, "Client isolation", "wireless", section, option, RiskDisruptive, "1 stops clients on this network talking to each other.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "network":
		f = StringField(key, "Network", "wireless", section, option, RiskDisruptive, "The network interface this Wi-Fi network is attached to.")
		f.SectionType = "wifi-iface"
	case "wmm":
		f = BoolField(key, "WMM", "wireless", section, option, RiskDisruptive, "1 enables Wi-Fi multimedia quality-of-service.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "dtim_period":
		f = IntField(key, "DTIM period", "wireless", section, option, 1, 255, RiskDisruptive, "Beacon interval multiplier for power-saving clients.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "max_inactivity":
		f = IntField(key, "Maximum inactivity", "wireless", section, option, 0, 86400, RiskDisruptive, "Seconds before an idle client is disconnected; 0 uses the driver default.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "txpower":
		f = IntField(key, "Transmit power", "wireless", section, option, 0, 30, RiskDisruptive, "Radio transmit power in dBm; 0 uses the driver default.")
		f.SectionType = "wifi-device"
		f.Removable = true
	case "ieee80211w":
		f = EnumField(key, "Management frame protection (802.11w)", "wireless", section, option, RiskDisruptive, "0 off, 1 optional (older phones still join), 2 required.", "0", "1", "2")
		f.SectionType = "wifi-iface"
		f.Removable = true // a best-practice fix undo restores "unset"
	case "wpa_psk_file":
		f = NewField(key, "Guest key file", "wireless", section, option, KindString, RiskDisruptive,
			"Path to the hostapd WPA2 per-client key file under /etc/hostapd or /tmp.", func(v string) string {
				if !PSKFilePathPattern.MatchString(v) {
					return "guest key file must be under /etc/hostapd or /tmp with a safe filename"
				}
				return ""
			})
		f.SectionType = "wifi-iface"
		f.Removable = true
		f.PlainOption = true // file path only, not a secret
	case "channel":
		f = ChannelField(key, "Channel", "wireless", section, option, RiskDisruptive, "Radio channel, or 'auto'.")
		f.SectionType = "wifi-device"
	case "htmode":
		f = EnumField(key, "HT mode", "wireless", section, option, RiskDisruptive, "802.11 mode of the radio.", "HT20", "HT40", "VHT20", "VHT40", "VHT80", "HE20", "HE40", "HE80")
		f.SectionType = "wifi-device"
		f.Removable = true
	case "country":
		f = EnumField(key, "Country code", "wireless", section, option, RiskDisruptive,
			"Two-letter ISO country code for the radio.", CountryCodes...)
		f.SectionType = "wifi-device"
		f.Removable = true
	case "ieee80211r", "ieee80211k", "bss_transition", "ft_over_ds", "ft_psk_generate_local":
		f = roamingBoolField(key, option, section)
	case "mobility_domain":
		f = NewField(key, "Mobility domain", "wireless", section, option, KindString, RiskDisruptive,
			"Four hexadecimal characters; must be identical on every access point offering the network.", func(v string) string {
				if !MobilityDomainPattern.MatchString(v) {
					return "mobility domain must be exactly four hexadecimal characters"
				}
				return ""
			})
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "reassociation_deadline":
		f = IntField(key, "Reassociation deadline", "wireless", section, option, 1000, 65535, RiskDisruptive, "Fast-roaming reassociation window in time units (1000 is the default).")
		f.SectionType = "wifi-iface"
		f.Removable = true
	default:
		return Field{}, false
	}
	f.Group = section
	return f, true
}

var (
	MobilityDomainPattern = regexp.MustCompile(`^[0-9a-fA-F]{4}$`)
	PSKFilePathPattern    = regexp.MustCompile(`^/(etc/hostapd|tmp)/[A-Za-z0-9_.-]{1,40}$`)
)

var roamingBoolLabels = map[string]string{
	"ieee80211r": "Fast roaming (802.11r)", "ieee80211k": "Neighbour reports (802.11k)",
	"bss_transition": "Network steering (802.11v)", "ft_over_ds": "Fast roaming over the distribution system",
	"ft_psk_generate_local": "Derive fast-roaming keys locally",
}

// roamingBoolField is a UCI boolean on a wifi-iface. It accepts UCI's own spellings so an
// original value such as "true" can be restored exactly by an undo.
func roamingBoolField(key, option, section string) Field {
	label := roamingBoolLabels[option]
	f := NewField(key, label, "wireless", section, option, KindBool, RiskDisruptive, label+".", func(v string) string {
		if _, ok := UCIBool(v); !ok {
			return label + " must be 0 or 1"
		}
		return ""
	})
	f.SectionType = "wifi-iface"
	f.Removable = true
	f.PlainOption = option == "ft_psk_generate_local"
	return f
}

// UCIBool parses UCI boolean spellings.
func UCIBool(v string) (bool, bool) {
	switch strings.ToLower(v) {
	case "1", "true", "on", "yes", "enabled":
		return true, true
	case "0", "false", "off", "no", "disabled":
		return false, true
	}
	return false, false
}
