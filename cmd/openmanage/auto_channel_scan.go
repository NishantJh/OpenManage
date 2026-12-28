package main

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

// Two fixed, read-only operations back auto channel. The first only lists: wireless
// interfaces, their info and client counts, and the channels each radio chip allows. It never
// scans. The second scans one interface that the planner already decided is eligible (a
// 5 GHz or 6 GHz access-point radio with few devices connected); a scan briefly moves the
// radio off its channel, which is part of what the administrator accepted when turning the
// feature on. Only fixed grep patterns are applied, so neighbouring SSIDs never leave the device.
var acInfoOperation = operation{
	Name: "wifi_channel_info", Label: "Wi-Fi radio list", Class: operationRead, Roles: rolesAdmin,
	Timeout: 30 * time.Second, OutputLimit: 128 * 1024, Audit: auditBestEffort,
	command: `echo "@@wireless"; ubus call network.wireless status 2>/dev/null | head -c 65536; ` +
		`for i in $(iw dev 2>/dev/null | awk '$1=="Interface"{print $2}' | head -n 16); do ` +
		`echo "@@if $i"; iw dev "$i" info 2>/dev/null | head -n 20; ` +
		`echo "@@clients $i"; if c=$(iw dev "$i" station dump 2>/dev/null); then echo "$c" | grep -c '^Station '; else echo "?"; fi; done; ` +
		`for p in $(ls /sys/class/ieee80211 2>/dev/null | head -n 8); do echo "@@phyidx $p"; cat "/sys/class/ieee80211/$p/index" 2>/dev/null; echo "@@phy $p"; ` +
		`iw phy "$p" info 2>/dev/null | grep -E '^[[:space:]]*\* [0-9.]+ MHz \[[0-9]+\]' | head -n 200; ` +
		`echo "@@dfs $p"; iw phy "$p" channels 2>/dev/null | grep -E '^[[:space:]]*\* [0-9.]+ MHz \[[0-9]+\]|DFS state:' | head -n 400; done; ` +
		`echo "@@reg"; iw reg get 2>/dev/null | head -c 16384`,
}

// acScanOperationFor builds the scan operation for one interface. The name must pass
// acIfaceName, so the command text is only ever assembled from a short, checked token.
func acScanOperationFor(iface string) (operation, bool) {
	if !acIfaceName.MatchString(iface) {
		return operation{}, false
	}
	return operation{
		Name: "wifi_channel_scan", Label: "Wi-Fi channel scan", Class: operationRead, Roles: rolesAdmin,
		Timeout: 60 * time.Second, OutputLimit: 256 * 1024, Audit: auditBestEffort,
		command: `echo "@@survey ` + iface + `"; iw dev ` + iface + ` survey dump 2>/dev/null | head -n 400; ` +
			`if o=$(iw dev ` + iface + ` scan ap-force 2>&1); then echo "@@scan ` + iface + `"; echo "$o" | ` +
			`grep -E '^BSS |^	freq: |^	signal: |^[[:space:]]+\* (secondary channel offset|channel width): ' | head -n 1800; ` +
			`else echo "@@scanfailed ` + iface + `"; echo "$o" | head -n 1; fi`,
	}, true
}

// acReadOperation picks how to look at one radio: a scan, or only its counters when more
// devices are connected than this check may disturb.
func acReadOperation(iface string, clients, maxActive int) (operation, bool) {
	if clients > maxActive {
		return acSurveyOperationFor(iface)
	}
	return acScanOperationFor(iface)
}

// acSurveyOperationFor reads only the survey counters of one interface: passive, no
// off-channel scan, so connected devices see no lag.
func acSurveyOperationFor(iface string) (operation, bool) {
	if !acIfaceName.MatchString(iface) {
		return operation{}, false
	}
	return operation{
		Name: "wifi_channel_survey", Label: "Wi-Fi channel survey", Class: operationRead, Roles: rolesAdmin,
		Timeout: 30 * time.Second, OutputLimit: 64 * 1024, Audit: auditBestEffort,
		command: `echo "@@survey ` + iface + `"; iw dev ` + iface + ` survey dump 2>/dev/null | head -n 400`,
	}, true
}

type acIface struct {
	Name    string
	Phy     string
	Addr    string
	Channel int
	Width   int
	Clients int // -1 until a count was read; a failed count stays -1 (unknown)
}

// acRegDomain is the regulatory domain `iw reg get` reports for one phy. DFS is the radar
// region word (ETSI, FCC, JP, UNSET or unknown); a country with no region tag prints UNSET,
// which means the kernel has no radar rules and a DFS channel cannot start.
type acRegDomain struct {
	Country string // two-letter code, "00" for the world domain, "" when unreadable
	DFS     string // ETSI, FCC, JP, UNSET, unknown
}

type acScanData struct {
	RadioIfaces map[string][]string // UCI radio name -> interface names
	Ifaces      map[string]*acIface
	Survey      map[string]map[int]float64 // iface -> channel -> external busy %
	Scan        map[string][]autochannel.Neighbour
	ScanFailed  map[string]bool // asked to scan and could not: neighbours unknown
	ScanError   map[string]int  // errno iw gave for a failed scan, when it gave one
	Phy         map[string]map[int]autochannel.Channel
	phyBand     map[string]string         // phy -> band ("5g" or "6g")
	dfsState    map[string]map[int]string // phy -> channel -> DFS state word
	dfsSeen     map[string]bool
	Reg         map[string]acRegDomain // phy -> regulatory domain; "" is the global block
	Truncated   bool
}

var (
	acIfaceName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,16}$`)
	acBSSLine   = regexp.MustCompile(`^BSS ([0-9a-fA-F]{2}(?::[0-9a-fA-F]{2}){5})`)
	acPhyLine   = regexp.MustCompile(`^\s+\* ([0-9.]+) MHz \[([0-9]+)\] \(([^)]*)\)(.*)$`)
	acInfoChan  = regexp.MustCompile(`^\s*channel ([0-9]+) \(([0-9]+) MHz\), width: ([0-9]+) MHz`)
	acWidthLine = regexp.MustCompile(`^\* channel width: ([0-9]+)( \()?`)
	acDFSFreq   = regexp.MustCompile(`^\* [0-9.]+ MHz \[([0-9]+)\]`)
	acDFSState  = regexp.MustCompile(`^DFS state: ([A-Za-z]+)`)
	acRegPhy    = regexp.MustCompile(`^phy#([0-9]+)( \(.*\))?$`)
	acRegLine   = regexp.MustCompile(`^country ([A-Z0-9]{2}): DFS-([A-Za-z]+)$`)
	acErrno     = regexp.MustCompile(`\(-([0-9]+)\)\s*$`)
	acNumber    = regexp.MustCompile(`-?[0-9]+(?:\.[0-9]+)?`)
)

// freqToChannel maps a centre frequency in MHz to its channel number and band.
func freqToChannel(freq int) (int, string) {
	switch {
	case freq >= 2412 && freq <= 2484:
		if freq == 2484 {
			return 14, "2g"
		}
		return (freq - 2407) / 5, "2g"
	case freq >= 5160 && freq <= 5885:
		return (freq - 5000) / 5, "5g"
	case freq >= 5955 && freq <= 7115:
		return (freq - 5950) / 5, "6g"
	}
	return 0, ""
}

// parseACScan turns the output of acScanOperation into structured data. Unknown lines are
// ignored, and every value is range-checked, since the text comes from the device.
func parseACScan(output string) acScanData {
	d := acScanData{
		RadioIfaces: map[string][]string{}, Ifaces: map[string]*acIface{},
		Survey: map[string]map[int]float64{}, Scan: map[string][]autochannel.Neighbour{}, ScanFailed: map[string]bool{}, ScanError: map[string]int{},
		Phy: map[string]map[int]autochannel.Channel{}, phyBand: map[string]string{}, dfsState: map[string]map[int]string{}, dfsSeen: map[string]bool{},
		Reg: map[string]acRegDomain{},
	}
	section, name := "", ""
	var wireless strings.Builder
	var cur *acIface
	var scanBSS string
	dfsCh := 0
	regKey := ""
	phyIdx := map[string]string{} // wiphy index ("phy#N" in iw reg get) -> phy name
	var scanFreq int
	var scanSig *float64
	scanWidth := 20
	flush := func() {
		if scanBSS != "" && scanFreq > 0 && scanSig != nil {
			if ch, band := freqToChannel(scanFreq); ch > 0 && band != "2g" {
				d.Scan[name] = append(d.Scan[name], autochannel.Neighbour{BSSID: strings.ToLower(scanBSS), Channel: ch, Signal: *scanSig, Width: scanWidth})
			}
		}
		scanBSS, scanFreq, scanSig, scanWidth = "", 0, nil, 20
	}
	var surveyFreq, active, busy, tx float64
	surveyOK := false
	flushSurvey := func() {
		if surveyOK && active > 0 {
			ch, _ := freqToChannel(int(surveyFreq))
			ext := (busy - tx) / active * 100
			if ext < 0 {
				ext = 0
			}
			if ext > 100 {
				ext = 100
			}
			if ch > 0 {
				if d.Survey[name] == nil {
					d.Survey[name] = map[int]float64{}
				}
				d.Survey[name][ch] = ext
			}
		}
		surveyFreq, active, busy, tx, surveyOK = 0, 0, 0, 0, false
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "@@") {
			flush()
			flushSurvey()
			f := strings.Fields(line[2:])
			section, name, cur = "", "", nil
			if len(f) == 0 {
				continue
			}
			section = f[0]
			if len(f) > 1 {
				name = f[1]
			}
			if section == "if" || section == "clients" || section == "survey" || section == "scan" || section == "scanfailed" {
				if !acIfaceName.MatchString(name) {
					section = ""
					continue
				}
			}
			if section == "scanfailed" {
				d.ScanFailed[name] = true
			}
			if section == "scan" {
				d.Scan[name] = []autochannel.Neighbour{}
			}
			if section == "if" {
				cur = &acIface{Name: name, Clients: -1}
				d.Ifaces[name] = cur
			}
			if section == "dfs" {
				if !acIfaceName.MatchString(name) {
					section = ""
					continue
				}
				d.dfsState[name] = map[int]string{}
			}
			if section == "phy" {
				if !acIfaceName.MatchString(name) {
					section = ""
					continue
				}
				d.Phy[name] = map[int]autochannel.Channel{}
			}
			if section == "reg" {
				regKey = ""
			}
			continue
		}
		switch section {
		case "scanfailed":
			if m := acErrno.FindStringSubmatch(line); m != nil {
				d.ScanError[name], _ = strconv.Atoi(m[1])
			}
		case "wireless":
			wireless.WriteString(line)
			wireless.WriteByte('\n')
		case "if":
			t := strings.TrimSpace(line)
			if cur == nil {
				break
			}
			if m := acInfoChan.FindStringSubmatch(line); m != nil {
				cur.Channel, _ = strconv.Atoi(m[1])
				cur.Width, _ = strconv.Atoi(m[3])
			} else if strings.HasPrefix(t, "wiphy ") {
				if n, err := strconv.Atoi(strings.TrimSpace(t[6:])); err == nil && n >= 0 && n < 100 {
					cur.Phy = "phy" + strconv.Itoa(n)
				}
			} else if strings.HasPrefix(t, "addr ") {
				if mac, ok := normalizeMAC(strings.TrimSpace(t[5:])); ok {
					cur.Addr = mac
				}
			}
		case "clients":
			if i, ok := d.Ifaces[name]; ok {
				if n, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && n >= 0 && n < 10000 {
					i.Clients = n
				}
			}
		case "survey":
			t := strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(t, "frequency:"):
				flushSurvey()
				if m := acNumber.FindString(t[len("frequency:"):]); m != "" {
					surveyFreq, _ = strconv.ParseFloat(m, 64)
					surveyOK = true
				}
			case strings.HasPrefix(t, "channel active time:"):
				active = firstNumber(t)
			case strings.HasPrefix(t, "channel busy time:"):
				busy = firstNumber(t)
			case strings.HasPrefix(t, "channel transmit time:"):
				tx = firstNumber(t)
			}
		case "scan":
			if m := acBSSLine.FindStringSubmatch(line); m != nil {
				flush()
				scanBSS = m[1]
				continue
			}
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "* secondary channel offset:") {
				if !strings.Contains(t, "no secondary") && scanWidth < 40 {
					scanWidth = 40
				}
			} else if m := acWidthLine.FindStringSubmatch(t); m != nil {
				n, _ := strconv.Atoi(m[1])
				if m[2] != "" { // VHT code: 1 is 80 MHz, 2 is 160 MHz, 3 is 80+80
					switch n {
					case 1, 3:
						n = 80
					case 2:
						n = 160
					default:
						n = 0
					}
				}
				if n == 20 || n == 40 || n == 80 || n == 160 {
					if n > scanWidth {
						scanWidth = n
					}
				}
			} else if strings.HasPrefix(t, "freq:") {
				scanFreq = int(firstNumber(t))
			} else if strings.HasPrefix(t, "signal:") {
				v := firstNumber(t)
				if v < 0 && v > -130 {
					scanSig = &v
				}
			}
		case "dfs":
			t := strings.TrimSpace(line)
			if m := acDFSFreq.FindStringSubmatch(t); m != nil {
				dfsCh, _ = strconv.Atoi(m[1])
			} else if m := acDFSState.FindStringSubmatch(t); m != nil && dfsCh > 0 {
				d.dfsState[name][dfsCh] = m[1]
				d.dfsSeen[name] = true
			}
		case "phy":
			if m := acPhyLine.FindStringSubmatch(line); m != nil {
				freq, _ := strconv.ParseFloat(m[1], 64)
				ch, _ := strconv.Atoi(m[2])
				rest := m[3] + m[4]
				if ch <= 0 || strings.Contains(rest, "disabled") || strings.Contains(rest, "no IR") {
					continue
				}
				if _, band := freqToChannel(int(freq)); band == "5g" || band == "6g" {
					d.Phy[name][ch] = autochannel.Channel{DFS: strings.Contains(rest, "radar")}
					d.phyBand[name] = band
				}
			}
		case "phyidx":
			if t := strings.TrimSpace(line); t != "" && name != "" && acNumber.FindString(t) == t && acIfaceName.MatchString(name) {
				phyIdx[t] = name
			}
		case "reg":
			t := strings.TrimSpace(line)
			switch {
			case t == "global":
				regKey = ""
			case acRegPhy.MatchString(t):
				if m := acRegPhy.FindStringSubmatch(t); m != nil {
					regKey = "phy" + m[1]
					if n, ok := phyIdx[m[1]]; ok {
						regKey = n // the block names the wiphy index; phys may be renamed
					}
				}
			case acRegLine.MatchString(t):
				if m := acRegLine.FindStringSubmatch(t); m != nil {
					dfs := m[2]
					switch dfs {
					case "ETSI", "FCC", "JP", "UNSET":
					default:
						dfs = "unknown"
					}
					d.Reg[regKey] = acRegDomain{Country: m[1], DFS: dfs}
				}
			}
		}
	}
	flush()
	flushSurvey()
	// A DFS channel is only usable when the device says so: one in its non-occupancy period
	// after radar is "unavailable", and when the state cannot be read at all, DFS channels
	// are treated as unavailable too. The 52-144 range counts even when the device's radar
	// flag is missing (lab AX23 showed 52 unflagged).
	for phy, chans := range d.Phy {
		band := d.phyBand[phy]
		for ch, info := range chans {
			if (info.DFS || autochannel.StaticDFS(band, ch)) && (!d.dfsSeen[phy] || d.dfsState[phy][ch] == "unavailable") {
				info.Unavailable = true
				chans[ch] = info
			}
		}
	}
	var ubus map[string]struct {
		Interfaces []struct {
			Ifname string `json:"ifname"`
		} `json:"interfaces"`
	}
	if json.Unmarshal([]byte(wireless.String()), &ubus) == nil {
		for radio, v := range ubus {
			for _, i := range v.Interfaces {
				if acIfaceName.MatchString(i.Ifname) && d.Ifaces[i.Ifname] != nil {
					d.RadioIfaces[radio] = append(d.RadioIfaces[radio], i.Ifname)
				}
			}
		}
	}
	return d
}

// regFor returns the regulatory domain of one phy, falling back to the global block when the
// phy has no block of its own. An unreadable answer is "unknown", which fails closed.
func (d acScanData) regFor(phy string) acRegDomain {
	if r, ok := d.Reg[phy]; ok && r.DFS != "" {
		return r
	}
	if r, ok := d.Reg[""]; ok && r.DFS != "" {
		return r
	}
	return acRegDomain{DFS: "unknown"}
}

func firstNumber(s string) float64 {
	if i := strings.Index(s, ":"); i >= 0 {
		s = s[i+1:]
	}
	m := acNumber.FindString(s)
	v, _ := strconv.ParseFloat(m, 64)
	return v
}
