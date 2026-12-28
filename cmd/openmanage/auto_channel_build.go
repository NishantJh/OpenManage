package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

// acDevice is one access point's live configuration and scan output.
type acDevice struct {
	ID, Name string
	Cfg      uciConfig
	Scan     acScanData
	Err      string // non-empty: the device could not be read
}

// bssidFamily reduces a BSSID to the part shared by the virtual interfaces of one radio:
// OpenWrt derives extra BSSIDs by flagging the locally-administered bit and varying the
// last octet, so the first five octets with that bit cleared identify the radio.
func bssidFamily(mac string) string {
	parts := strings.Split(mac, ":")
	if len(parts) != 6 {
		return ""
	}
	b, err := strconv.ParseUint(parts[0], 16, 8)
	if err != nil {
		return ""
	}
	parts[0] = fmt.Sprintf("%02x", b&^0x02)
	return strings.Join(parts[:5], ":")
}

// acHasWifi reports whether a configuration has any wireless radio at all. A router without
// Wi-Fi (or with no wireless config) is passed over before anything is run on it.
func acHasWifi(cfg uciConfig) bool {
	for path, typ := range cfg {
		if typ == "wifi-device" && strings.HasPrefix(path, "wireless.") && strings.Count(path, ".") == 1 {
			return true
		}
	}
	return false
}

// withoutDFSChannels copies a radio's allowed-channel map and marks every DFS channel
// unavailable, so the planner never picks one even when the administrator allowed DFS.
func withoutDFSChannels(band string, allowed map[int]autochannel.Channel) map[int]autochannel.Channel {
	if len(allowed) == 0 {
		return allowed
	}
	out := make(map[int]autochannel.Channel, len(allowed))
	for ch, info := range allowed {
		if info.DFS || autochannel.StaticDFS(band, ch) {
			info.Unavailable = true
		}
		out[ch] = info
	}
	return out
}

// acScanFailedReason says in plain words why a radio could not look around. errno is what iw
// reported (16 busy, 95 not supported), 0 when it gave none or the command did not finish.
func acScanFailedReason(errno int, dfs bool) string {
	switch {
	case errno == 95:
		return "This Wi-Fi driver cannot scan while the network is on, so nearby networks are unknown."
	case errno == 16 && dfs:
		return "This radio is on a radar (DFS) channel and refused to scan, so nearby networks are unknown. It can be checked on a non-radar channel."
	case errno == 16:
		return "The radio was busy and did not scan. Try Check now again in a minute."
	}
	return "The scan did not finish, so nearby networks are unknown. Try Check now again."
}

// buildACRadios lists the 5 GHz and 6 GHz radios of the given devices that auto channel
// may consider, with reasons for the ones it must leave alone.
func buildACRadios(devs []acDevice) []autochannel.Radio {
	var radios []autochannel.Radio
	owner := map[string]string{} // band+family -> radio key
	for _, d := range devs {
		if d.Err != "" || d.Cfg == nil {
			continue
		}
		var names []string
		for path, typ := range d.Cfg {
			parts := strings.Split(path, ".")
			if len(parts) == 2 && parts[0] == "wireless" && typ == "wifi-device" {
				names = append(names, parts[1])
			}
		}
		sort.Strings(names)
		for _, name := range names {
			base := "wireless." + name
			band := radioBand(d.Cfg, base)
			if band != "5g" && band != "6g" {
				continue
			}
			r := autochannel.Radio{DeviceID: d.ID, DeviceName: d.Name, Radio: name, Band: band, WidthMHz: autochannel.Width(d.Cfg[base+".htmode"])}
			ifaces := d.Scan.RadioIfaces[name]
			apCount, otherMode := 0, ""
			for path, typ := range d.Cfg {
				parts := strings.Split(path, ".")
				if len(parts) != 2 || typ != "wifi-iface" || d.Cfg[path+".device"] != name || d.Cfg[path+".disabled"] == "1" {
					continue
				}
				if mode := d.Cfg[path+".mode"]; mode == "" || mode == "ap" {
					apCount++
				} else {
					otherMode = mode
				}
			}
			// A radio that is turned off, or that carries no enabled access-point network, is
			// simply not part of this feature: it is left out, not listed as a problem.
			if d.Cfg[base+".disabled"] == "1" || (apCount == 0 && otherMode == "") {
				continue
			}
			switch {
			case otherMode != "":
				r.Skip = "This radio also carries a " + otherMode + " link (uplink or mesh); moving it could cut the access point off."
			case len(ifaces) == 0:
				r.Skip = "The radio is not running right now."
			case r.WidthMHz > 160:
				r.Skip = "Channel widths above 160 MHz are not handled yet."
			}
			var phyName string
			clientsUnknown := false
			for _, in := range ifaces {
				i := d.Scan.Ifaces[in]
				if i == nil {
					continue
				}
				if i.Clients < 0 {
					clientsUnknown = true
				} else {
					r.Clients += i.Clients
				}
				if phyName == "" {
					phyName = i.Phy
				}
				if r.Channel == 0 && i.Channel > 0 {
					r.Channel = i.Channel
				}
				if i.Addr != "" {
					if f := bssidFamily(i.Addr); f != "" {
						owner[band+"|"+f] = r.Key()
					}
				}
			}
			if cfgCh := d.Cfg[base+".channel"]; cfgCh == "auto" || cfgCh == "" {
				r.CurrentWasAuto = true
			} else if n, err := strconv.Atoi(cfgCh); err == nil && n > 0 {
				r.Channel = n
			} else {
				r.Skip = "The configured channel value is not auto or a channel number, so it was left alone."
			}
			r.Allowed = d.Scan.Phy[phyName]
			if reg := d.Scan.regFor(phyName); dfsRegionBlocks(reg.DFS, dfsUnlocked) {
				// The country has no radar rules, so a DFS channel cannot start. Mark them
				// unavailable so the planner skips them even when the admin allowed DFS, and
				// keep a plain line for the Channels card.
				r.Allowed = withoutDFSChannels(r.Band, r.Allowed)
				r.DFSRegion, r.Country = reg.DFS, reg.Country
				if r.Band == "5g" { // 6 GHz has no radar rules to explain
					r.DFSNote = dfsRegionNote(reg)
				}
			} else {
				r.DFSRegion, r.Country = reg.DFS, reg.Country
			}
			if r.Skip == "" && (r.Channel == 0 || len(r.Allowed) == 0) {
				r.Skip = "The device did not report this radio's channel or allowed channels."
			}
			if r.Skip == "" {
				if _, ok := r.Allowed[r.Channel]; !ok {
					r.Skip = "The current channel is not in the radio's allowed list."
				}
			}
			if clientsUnknown {
				r.Clients = autochannel.ScanMaxClients + 1 // cannot prove the radio is quiet, so treat it as busy
			}
			scanned := false
			for _, in := range ifaces {
				if sv, ok := d.Scan.Survey[in]; ok && r.Busy == nil {
					r.Busy = sv
				}
				if sc, ok := d.Scan.Scan[in]; ok && !scanned {
					scanned = true
					r.Neighbours = append([]autochannel.Neighbour(nil), sc...)
				}
			}
			failed, errno := false, 0
			for _, in := range ifaces {
				failed = failed || d.Scan.ScanFailed[in]
				if n := d.Scan.ScanError[in]; n != 0 {
					errno = n
				}
			}
			if r.Skip == "" && !scanned && failed {
				r.Skip = acScanFailedReason(errno, r.Allowed[r.Channel].DFS || autochannel.StaticDFS(band, r.Channel))
			} else if r.Skip == "" && !scanned {
				r.NeedsScan = true
				if clientsUnknown {
					r.Skip = "The number of connected devices could not be read; not scanning."
				} else if r.Clients > autochannel.ScanMaxClients {
					r.Skip = fmt.Sprintf("%d devices are connected; not scanning a busy radio.", r.Clients)
				} else {
					r.Skip = "Not scanned."
				}
			} else if r.Skip == "" && len(r.Neighbours) == 0 && len(r.Busy) == 0 {
				r.Skip = "The scan returned nothing for this radio."
			}
			radios = append(radios, r)
		}
	}
	for i := range radios {
		self := radios[i].Key()
		kept := make([]autochannel.Neighbour, 0, len(radios[i].Neighbours))
		for _, n := range radios[i].Neighbours {
			if o, ok := owner[radios[i].Band+"|"+bssidFamily(n.BSSID)]; ok {
				if o == self {
					continue // our own network on this radio
				}
				n.Owner = o
			}
			kept = append(kept, n)
		}
		radios[i].Neighbours = kept
	}
	return radios
}
