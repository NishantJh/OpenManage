package advisor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

const (
	bandPowerGapDB  = 4 // how far below 5 GHz the 2.4 GHz power is set
	bandPowerMinDBM = 6 // never set a radio below this
)

// LoudRadio is a 2.4 GHz radio with a fixed power at or above that of a 5 GHz radio on the same
// access point that carries the same network.
type LoudRadio struct {
	Radio                  string
	Power, Against, Target int
}

// LoudLowBand reads only fixed powers: with automatic power (0 or unset) the real level is not
// in the configuration, so nothing is claimed.
func LoudLowBand(cfg ucicfg.Config, excluded map[string]bool) []LoudRadio {
	networks := map[string]map[string]bool{} // radio -> network names
	for path, typ := range cfg {
		if typ != "wifi-iface" || cfg[path+".disabled"] == "1" || (cfg[path+".mode"] != "" && cfg[path+".mode"] != "ap") {
			continue
		}
		radio, ssid := cfg[path+".device"], cfg[path+".ssid"]
		if ssid == "" || excluded[ssid] {
			continue
		}
		if networks[radio] == nil {
			networks[radio] = map[string]bool{}
		}
		networks[radio][ssid] = true
	}
	uplink := map[string]bool{} // turning these down would weaken the device's own link
	for path, typ := range cfg {
		if mode := cfg[path+".mode"]; typ == "wifi-iface" && cfg[path+".disabled"] != "1" &&
			(mode == "sta" || mode == "mesh" || cfg[path+".wds"] == "1") {
			uplink[cfg[path+".device"]] = true
		}
	}
	var low, high []string
	power := map[string]int{}
	for _, radio := range ucicfg.WirelessRadios(cfg) {
		p, err := strconv.Atoi(strings.TrimSpace(cfg["wireless."+radio+".txpower"]))
		if cfg["wireless."+radio+".disabled"] == "1" || err != nil || p <= 0 {
			continue
		}
		power[radio] = p
		switch cfg["wireless."+radio+".band"] {
		case "2g":
			if !uplink[radio] {
				low = append(low, radio)
			}
		case "5g":
			high = append(high, radio)
		}
	}
	var out []LoudRadio
	for _, l := range low {
		for _, h := range high {
			target := max(power[h]-bandPowerGapDB, bandPowerMinDBM)
			if power[l] >= power[h] && target < power[l] && shares(networks[l], networks[h]) {
				out = append(out, LoudRadio{Radio: l, Power: power[l], Against: power[h], Target: target})
				break
			}
		}
	}
	return out
}

func shares(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

func bandPower(in Input) []Suggestion {
	var out []Suggestion
	for _, d := range in.Devices {
		for _, l := range LoudLowBand(d.Cfg, in.RoamingExcluded) {
			name := in.name(d.ID)
			out = append(out, Suggestion{
				Code: "band_power", Kind: "setting", Severity: "note",
				Title: name + ": 2.4 GHz sends as strong as 5 GHz or stronger",
				Detail: fmt.Sprintf("2.4 GHz is set to %d dBm and 5 GHz to %d dBm. Devices tend to join the louder band, so they stay on 2.4 GHz. "+
					"Lowering 2.4 GHz can weaken far 2.4 GHz-only devices, such as smart plugs or cameras. You can undo it.", l.Power, l.Against),
				Setting:   fmt.Sprintf("Turn 2.4 GHz down from %d to %d dBm.", l.Power, l.Target),
				Devices:   []string{name},
				DeviceIDs: []string{d.ID},
			})
			break
		}
	}
	return out
}
