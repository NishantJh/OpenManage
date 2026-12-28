package main

import (
	"sort"
	"strconv"
	"time"
)

// "Who is that?" for address findings. A conflict names an address and a few MAC hints, which
// means little to a person. Holders say what each device behind it is and where it connects,
// from facts the store already has: lease and reservation names, the maker, the Wi-Fi client
// record (access point, network and band, signal) and the stored wired place (C8). Nothing here
// contacts a device.

const ipamHoldersMax = 6

// ipamPlace is what the store knows about where one device (by full MAC) connects.
type ipamPlace struct {
	Kind      string // wifi or wired
	Where     string // plain words, for example "Kitchen AP, HomeWiFi 5 GHz, signal -58 dBm"
	Connected bool
	LastSeen  *time.Time
	ClientID  string // keyed id, opens the client detail drawer (Wi-Fi only)
}

// ipamHolder is one device behind an address finding.
type ipamHolder struct {
	IP        string     `json:"ip"`
	Name      string     `json:"name,omitempty"`
	Guess     string     `json:"guess,omitempty"` // what the maker says it probably is
	Vendor    string     `json:"vendor,omitempty"`
	MACHint   string     `json:"mac_hint,omitempty"`
	Kind      string     `json:"kind"` // wifi, wired, managed or unknown
	Where     string     `json:"where,omitempty"`
	Connected bool       `json:"connected,omitempty"`
	LastSeen  *time.Time `json:"last_seen,omitempty"`
	ClientID  string     `json:"client_id,omitempty"`
	DeviceID  string     `json:"device_id,omitempty"` // an enrolled device: opens its page (admins)
}

// attachIPAMHolders fills Holders on every conflict. Holders follow the conflict's addresses;
// a conflict about one MAC (reserved twice) follows the addresses it lists.
func attachIPAMHolders(conflicts []ipamConflict, addrs []ipamAddress, places map[string]ipamPlace, attach map[string]string) {
	for ci := range conflicts {
		c := &conflicts[ci]
		ips := append([]string{}, c.IPs...)
		if c.IP != "" {
			ips = append([]string{c.IP}, ips...)
		}
		c.Holders = holdersAt(ips, addrs, places, attach)
	}
}

// holdersAt lists the devices behind some addresses, connected ones first.
func holdersAt(ips []string, addrs []ipamAddress, places map[string]ipamPlace, attach map[string]string) []ipamHolder {
	byIP := make(map[string]*ipamAddress, len(addrs))
	for i := range addrs {
		byIP[addrs[i].IP] = &addrs[i]
	}
	var out []ipamHolder
	seen := map[string]bool{}
	for _, ip := range ips {
		a := byIP[ip]
		if a == nil || seen[ip] {
			continue
		}
		seen[ip] = true
		if len(a.MACs) == 0 {
			// No MAC (an enrolled device or a name-only row): one holder for the row.
			if h := holderFor(a, "", ipamPlace{}, ""); h.Name != "" || h.DeviceID != "" || h.Guess != "" {
				out = append(out, h)
			}
			continue
		}
		for _, m := range a.MACs {
			out = append(out, holderFor(a, m, places[m], attach[m]))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Connected && !out[j].Connected })
	if len(out) > ipamHoldersMax {
		out = out[:ipamHoldersMax]
	}
	return out
}

func holderFor(a *ipamAddress, mac string, p ipamPlace, wired string) ipamHolder {
	h := ipamHolder{IP: a.IP, Name: a.Hostname, Guess: a.DeviceGuess, Kind: "unknown", LastSeen: a.LastSeen, DeviceID: a.ManagedDeviceID}
	if mac != "" {
		h.MACHint = maskMAC(mac)
	}
	if len(a.MACNames) == len(a.MACs) && len(a.MACs) > 1 {
		h.Name = "" // two devices share the row: only a name that belongs to this MAC
		for i, m := range a.MACs {
			if m == mac {
				h.Name = a.MACNames[i]
			}
		}
	}
	h.Vendor = vendorForClient(h.Name, mac)
	switch {
	case p.Kind == "wifi":
		h.Kind, h.Where, h.Connected, h.ClientID = "wifi", p.Where, p.Connected, p.ClientID
		if p.LastSeen != nil {
			h.LastSeen = p.LastSeen
		}
	case wired != "":
		h.Kind, h.Where, h.Connected = "wired", wired, true
	case a.ManagedDeviceID != "":
		h.Kind = "managed"
	}
	return h
}

// wifiPlace words a stored Wi-Fi client record: the access point, the network and band when
// known, and the signal while connected.
func wifiPlace(c wifiClientView, ap string) ipamPlace {
	if ap == "" {
		ap = "an access point"
	}
	where := ap
	if c.InterfaceLabel != "" {
		where += ", " + c.InterfaceLabel
	} else if c.Band != "" {
		where += ", " + c.Band
	}
	if c.Channel > 0 {
		where += ", channel " + strconv.Itoa(c.Channel)
	}
	if c.Connected && c.SignalDBM != nil {
		where += ", signal " + strconv.Itoa(*c.SignalDBM) + " dBm"
	}
	if !c.Connected {
		where = "Last on Wi-Fi at " + where
	} else {
		where = "On Wi-Fi at " + where
	}
	ls := c.LastSeen
	return ipamPlace{Kind: "wifi", Where: where, Connected: c.Connected, LastSeen: &ls, ClientID: c.ID}
}
