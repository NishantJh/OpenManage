package ucicfg

import (
	"sort"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
)

// WirelessRadios lists the wifi-device sections of a configuration in natural order.
func WirelessRadios(cfg Config) []string {
	var radios []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "wireless" && typ == "wifi-device" {
			radios = append(radios, parts[1])
		}
	}
	sort.Slice(radios, func(i, j int) bool { return settingscatalog.NaturalLess(radios[i], radios[j]) })
	return radios
}

// BandLabel is the human name of a band value.
func BandLabel(b string) string {
	switch b {
	case "2g":
		return "2.4 GHz"
	case "5g":
		return "5 GHz"
	case "6g":
		return "6 GHz"
	}
	return b
}

// RadioBand names the band of a radio: the explicit option, else the legacy hwmode.
func RadioBand(cfg Config, radio string) string {
	if b := cfg[radio+".band"]; b != "" {
		return b
	}
	switch cfg[radio+".hwmode"] {
	case "11a":
		return "5g"
	case "11g", "11b":
		return "2g"
	}
	return ""
}
