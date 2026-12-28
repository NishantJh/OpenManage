package main

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/advisor"
	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
	"github.com/NishantJh/OpenManage/cmd/openmanage/optimize"
	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// Combined advisor apply plan (plan.md Section 12, R5). The roaming profile already covers
// fast roaming, neighbour reports and steering per network. This file adds the two radio
// settings the advisor also names: transmit power and channels.
//
// The plan is pure and built from the newest stored snapshots, like the advisor itself. It
// contacts no device. Apply still goes through the ordinary settings-batch engine, which
// re-reads the live value, validates it again and applies with a backup and a 60 s rollback.
//
// Transmit power: the AP a sticky client clings to, or one of two overlapping APs, loses 3 dB
// on every active radio. The target is clamped to advisorMinTXPowerDBM. A radio on automatic
// power (0 or unset) is skipped, because there is no known current value to lower.
//
// Channels: for a clash, the later AP in the sorted pair is moved to the lowest-numbered
// allowed channel whose whole width is free of every other fleet radio in that band. DFS and
// weather-radar channels are not used. If nothing is safe the clash is skipped with a reason.

const advisorMinTXPowerDBM = 6

type advisorRadioItem = optimize.RadioItem

type advisorRadioBatch struct {
	DeviceID   string             `json:"device_id"`
	DeviceName string             `json:"device_name"`
	Role       string             `json:"role"`
	Changes    []configBatchInput `json:"changes"`
	Items      []advisorRadioItem `json:"items"`
}

type advisorRadioSkip = optimize.Skip

type advisorRadioPlan struct {
	GeneratedAt time.Time           `json:"generated_at"`
	Batches     []advisorRadioBatch `json:"batches"`
	Skipped     []advisorRadioSkip  `json:"skipped"`
	Physical    []string            `json:"physical"`
	Notes       []string            `json:"notes"`
}

// wifiAdvisorRadioPlan serves GET /api/wifi/advisor/radio-plan. Admin-only: the next step can
// change radios. It is read-only and never contacts a device.
func (a *app) wifiAdvisorRadioPlan(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "wifi_advisor_radio_plan") {
		return
	}
	now := time.Now()
	in, err := a.loadAdvisorInput(r.Context(), now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not build the radio plan")
		return
	}
	roles := map[string]string{}
	rows, err := a.db.Query(r.Context(), `SELECT id::text, role FROM devices`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read device roles")
		return
	}
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read device roles")
			return
		}
		roles[id] = role
	}
	rows.Close()
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read device roles")
		return
	}
	rep := analyzeAdvisor(in, now)
	writeJSON(w, http.StatusOK, buildAdvisorRadioPlan(rep, in.Devices, roles, now, in.RoamingExcluded))
}

// buildAdvisorRadioPlan turns the setting suggestions into one batch per device. It never
// writes anything; the caller stores the batches at apply time through the normal engine.
func buildAdvisorRadioPlan(rep advisorReport, devices []roamingDevice, roles map[string]string, now time.Time, excluded ...map[string]bool) advisorRadioPlan {
	plan := advisorRadioPlan{GeneratedAt: now, Batches: []advisorRadioBatch{}, Skipped: []advisorRadioSkip{},
		Physical: []string{}, Notes: []string{}}
	cfgByID := map[string]uciConfig{}
	nameByID := map[string]string{}
	for _, d := range devices {
		nameByID[d.ID] = d.Name
		if d.Cfg != nil {
			cfgByID[d.ID] = d.Cfg
		}
	}
	batches := map[string]*advisorRadioBatch{}
	order := []string{}
	seenSetting := map[string]bool{}
	get := func(id string) *advisorRadioBatch {
		b := batches[id]
		if b == nil {
			b = &advisorRadioBatch{DeviceID: id, DeviceName: nameByID[id], Role: roles[id],
				Changes: []configBatchInput{}, Items: []advisorRadioItem{}}
			if b.DeviceName == "" {
				b.DeviceName = "an access point"
			}
			batches[id] = b
			order = append(order, id)
		}
		return b
	}
	add := func(id, setting, label, old, value string) {
		key := id + "\x00" + setting
		if seenSetting[key] {
			return
		}
		seenSetting[key] = true
		b := get(id)
		b.Changes = append(b.Changes, configBatchInput{Setting: setting, Value: value})
		b.Items = append(b.Items, advisorRadioItem{Setting: setting, Label: label, OldValue: old, NewValue: value})
	}
	skip := func(device, item, reason string) {
		plan.Skipped = append(plan.Skipped, advisorRadioSkip{DeviceName: device, Item: item, Reason: reason})
	}

	// fixes collects, per finding, the changes its card offers. rep.Suggestions shares its
	// array with the caller, so the cards get them.
	for i := range rep.Suggestions {
		if rep.Suggestions[i].Kind == "setting" {
			rep.Suggestions[i].Fix = &advisorFix{Items: []advisorFixItem{}}
		}
	}
	// Transmit power: the weak AP for a sticky client, and one of the two overlapping/bouncing
	// APs. An AP that another finding needs to stay loud is never lowered.
	hasFixedPowerAboveMin := func(devID string) bool {
		cfg := cfgByID[devID]
		if cfg == nil {
			return false
		}
		for _, radio := range wirelessRadios(cfg) {
			if cfg["wireless."+radio+".disabled"] == "1" {
				continue
			}
			cur, err := strconv.Atoi(strings.TrimSpace(cfg["wireless."+radio+".txpower"]))
			if err == nil && cur > advisorMinTXPowerDBM {
				return true
			}
		}
		return false
	}
	keepLoud := map[string]string{}
	for _, s := range rep.Suggestions {
		switch s.Code {
		case "sticky_clients":
			for _, id := range s.StrongerIDs {
				keepLoud[id] = "devices need to move to it (see \u201c" + s.Title + "\u201d)"
			}
		case "weak_coverage":
			for _, id := range s.DeviceIDs {
				if keepLoud[id] == "" {
					keepLoud[id] = "the signal around it is already weak (see \u201c" + s.Title + "\u201d)"
				}
			}
		}
	}
	leftAlone := func(id string) string {
		name := nameByID[id]
		if name == "" {
			name = "That access point"
		}
		return name + " is not turned down because " + keepLoud[id] + "."
	}
	powerTargets := map[string]bool{}
	powerFor := map[int]string{}
	blocked := map[int]string{}
	// Clinging findings first, so a bouncing pair reuses their target.
	for _, code := range []string{"sticky_clients", "ap_overlap", "ping_pong"} {
		for i, s := range rep.Suggestions {
			if s.Code != code || len(s.DeviceIDs) == 0 {
				continue
			}
			ids := s.DeviceIDs
			if code == "sticky_clients" {
				ids = ids[:1]
			}
			free := []string{}
			why := []string{}
			for _, id := range ids {
				if keepLoud[id] == "" {
					free = append(free, id)
				} else {
					why = append(why, leftAlone(id))
				}
			}
			if len(free) == 0 {
				if s.Fix != nil {
					s.Fix.Why = strings.Join(why, " ")
				}
				continue
			}
			// Prefer an AP already being lowered, then one with a lowerable fixed power.
			chosen := free[0]
			for _, id := range free {
				if hasFixedPowerAboveMin(id) {
					chosen = id
					break
				}
			}
			for _, id := range free {
				if powerTargets[id] {
					chosen = id
					break
				}
			}
			powerTargets[chosen] = true
			powerFor[i] = chosen
			blocked[i] = strings.Join(why, " ")
		}
	}
	for _, id := range advisorKeys(powerTargets) {
		cfg := cfgByID[id]
		name := nameByID[id]
		if name == "" {
			name = "an access point"
		}
		if cfg == nil {
			skip(name, "Transmit power", "There is no stored configuration snapshot, so the current power is unknown.")
			continue
		}
		for _, radio := range wirelessRadios(cfg) {
			if cfg["wireless."+radio+".disabled"] == "1" {
				continue
			}
			raw := strings.TrimSpace(cfg["wireless."+radio+".txpower"])
			cur, err := strconv.Atoi(raw)
			if err != nil || cur <= 0 {
				skip(name, "Transmit power ("+radio+")", "The radio uses the driver's automatic power (0 or unset), so there is no current value to lower. Set a fixed power on the device first.")
				continue
			}
			target := cur - 3
			if target < advisorMinTXPowerDBM {
				target = advisorMinTXPowerDBM
			}
			if target >= cur {
				skip(name, "Transmit power ("+radio+")", "It is already at the safe minimum of "+strconv.Itoa(advisorMinTXPowerDBM)+" dBm.")
				continue
			}
			f, ok := wirelessField(radio, "txpower")
			if !ok || f.Validate(strconv.Itoa(target)) != "" {
				skip(name, "Transmit power ("+radio+")", "The lower value is not accepted by the field validator.")
				continue
			}
			add(id, "wireless."+radio+".txpower", "Transmit power ("+radio+", dBm)", raw, strconv.Itoa(target))
		}
	}

	fixes := func(f *advisorFix, kind, id string) {
		if f != nil {
			f.Items = append(f.Items, advisorFixItem{Kind: kind, DeviceID: id})
		}
	}
	// 2.4 GHz louder than 5 GHz: only the 2.4 GHz radios are turned down.
	for _, s := range rep.Suggestions {
		if s.Code != "band_power" || len(s.DeviceIDs) == 0 {
			continue
		}
		id := s.DeviceIDs[0]
		if keepLoud[id] != "" {
			if s.Fix != nil {
				s.Fix.Why = leftAlone(id)
			}
			continue
		}
		cfg := cfgByID[id]
		for _, l := range advisor.LoudLowBand(cfg, first(excluded)) {
			f, ok := wirelessField(l.Radio, "txpower")
			if value := strconv.Itoa(l.Target); ok && f.Validate(value) == "" {
				add(id, "wireless."+l.Radio+".txpower", "Transmit power ("+l.Radio+", 2.4 GHz, dBm)", strconv.Itoa(l.Power), value)
				fixes(s.Fix, "power", id)
			}
		}
	}
	// Channels: move the later AP of a clashing pair when a whole free channel exists.
	fleet := advisorFleetRadios(cfgByID)
	updateFleet := func(id, radio, band string, target int) {
		cfg := cfgByID[id]
		width := 0
		if cfg != nil {
			width = autochannel.Width(cfg["wireless."+radio+".htmode"])
		}
		cov := autochannel.Covered(band, target, width)
		if cov == nil {
			cov = []int{target}
		}
		for i := range fleet {
			if fleet[i].DeviceID == id && fleet[i].Radio == radio {
				fleet[i].Channel = target
				fleet[i].Covered = cov
				return
			}
		}
		fleet = append(fleet, advisorFleetRadio{DeviceID: id, Radio: radio, Band: band, Channel: target, WidthMHz: width, Covered: cov})
	}
	plannedChannel := map[string]bool{}
	for _, s := range rep.Suggestions {
		if s.Code != "channel_clash" || s.RadioPair == nil {
			continue
		}
		pair := *s.RadioPair
		// A clash that an earlier change already solves offers that same change.
		solved := ""
		for _, r := range []advisorRadio{pair.B, pair.A} {
			if cfg := cfgByID[r.DeviceID]; cfg != nil && solved == "" && plannedChannel[r.DeviceID+"\x00"+advisorRadioSection(cfg, r)] {
				solved = r.DeviceID
			}
		}
		if solved != "" {
			fixes(s.Fix, "channel", solved)
			continue
		}
		id, radio, target, why := advisorChannelTarget(pair.B, cfgByID, fleet, plannedChannel)
		if target == 0 {
			id, radio, target, why = advisorChannelTarget(pair.A, cfgByID, fleet, plannedChannel)
		}
		if target == 0 {
			deviceName := "a radio"
			if len(s.Devices) > 0 {
				deviceName = s.Devices[0]
			}
			skip(deviceName, "Channel ("+bandName(pair.B.Band)+")", why)
			if s.Fix != nil {
				s.Fix.Why = why
			}
			continue
		}
		cfg := cfgByID[id]
		f, ok := wirelessField(radio, "channel")
		if !ok || f.Validate(strconv.Itoa(target)) != "" {
			skip(nameByID[id], "Channel ("+bandName(pair.B.Band)+")", "The new channel is not accepted by the field validator.")
			continue
		}
		add(id, "wireless."+radio+".channel", "Channel ("+radio+", "+bandName(pair.B.Band)+")", cfg["wireless."+radio+".channel"], strconv.Itoa(target))
		plannedChannel[id+"\x00"+radio] = true
		updateFleet(id, radio, pair.B.Band, target)
		fixes(s.Fix, "channel", id)
	}

	// DFS radar hits: move a 5 GHz radio with repeated hits off DFS onto a free non-DFS channel.
	skippedRadar := map[string]bool{}
	for _, s := range rep.Suggestions {
		if s.Code != "dfs_radar" {
			continue
		}
		devID := ""
		if len(s.DeviceIDs) > 0 {
			devID = s.DeviceIDs[0]
		} else if s.RadarRadio != nil {
			devID = s.RadarRadio.DeviceID
		}
		deviceName := nameByID[devID]
		if deviceName == "" && len(s.Devices) > 0 {
			deviceName = s.Devices[0]
		}
		if deviceName == "" {
			deviceName = "an access point"
		}
		if s.RadarRadio == nil {
			if !skippedRadar[devID] {
				skippedRadar[devID] = true
				skip(deviceName, "Channel (5 GHz)", "There is no stored configuration snapshot for this radio; move it to a non-DFS channel on the device page.")
			}
			continue
		}
		if cfg := cfgByID[s.RadarRadio.DeviceID]; cfg != nil {
			if radio := advisorRadioSection(cfg, *s.RadarRadio); radio != "" && plannedChannel[s.RadarRadio.DeviceID+"\x00"+radio] {
				fixes(s.Fix, "channel", s.RadarRadio.DeviceID)
				continue
			}
		}
		id, radio, target, why := advisorChannelTarget(*s.RadarRadio, cfgByID, fleet, plannedChannel)
		if target == 0 {
			skipKey := s.RadarRadio.DeviceID + "\x00" + s.RadarRadio.Radio
			if !skippedRadar[skipKey] {
				skippedRadar[skipKey] = true
				skip(deviceName, "Channel (5 GHz)", why)
			}
			if s.Fix != nil {
				s.Fix.Why = why
			}
			continue
		}
		cfg := cfgByID[id]
		f, ok := wirelessField(radio, "channel")
		if !ok || f.Validate(strconv.Itoa(target)) != "" {
			skipKey := id + "\x00" + radio
			if !skippedRadar[skipKey] {
				skippedRadar[skipKey] = true
				skip(deviceName, "Channel (5 GHz)", "The new channel is not accepted by the field validator.")
			}
			continue
		}
		add(id, "wireless."+radio+".channel", "Channel ("+radio+", 5 GHz)", cfg["wireless."+radio+".channel"], strconv.Itoa(target))
		plannedChannel[id+"\x00"+radio] = true
		updateFleet(id, radio, "5g", target)
		fixes(s.Fix, "channel", id)
	}

	// Each card gets its own power change and the roaming options its access points miss.
	for i, s := range rep.Suggestions {
		if s.Fix == nil {
			continue
		}
		if s.Code == "sticky_clients" || s.Code == "ap_overlap" || s.Code == "ping_pong" {
			for _, ssid := range advisor.GapSSIDs(advisorInput{Devices: devices, RoamingExcluded: first(excluded)}, append(append([]string{}, s.DeviceIDs...), s.StrongerIDs...)) {
				s.Fix.Items = append(s.Fix.Items, advisorFixItem{Kind: "roaming", SSID: ssid})
			}
		}
		if id, ok := powerFor[i]; ok {
			power := []string{}
			if b := batches[id]; b != nil {
				for _, it := range b.Items {
					if strings.HasSuffix(it.Setting, ".txpower") {
						power = append(power, strings.Split(it.Setting, ".")[1]+" "+it.OldValue+" \u2192 "+it.NewValue)
					}
				}
			}
			name := nameByID[id]
			if len(power) > 0 {
				fixes(s.Fix, "power", id)
				rep.Suggestions[i].Setting = "Turn down " + name + " by 3 dB (" + strings.Join(power, ", ") + " dBm)."
			} else {
				rep.Suggestions[i].Setting = ""
				s.Fix.Why = name + " chooses its transmit power by itself, or is already at the lowest safe value. To turn it down, set a fixed power on " + name + "\u2019s device page."
				if blocked[i] != "" {
					s.Fix.Why += " " + blocked[i]
				}
			}
		} else if s.Code == "sticky_clients" || s.Code == "ap_overlap" || s.Code == "ping_pong" {
			rep.Suggestions[i].Setting = ""
		}
	}

	// Batch engine limits, and router last so its Wi-Fi (if any) is changed after the APs.
	for _, id := range order {
		b := batches[id]
		if len(b.Changes) == 0 {
			continue
		}
		sections := map[string]bool{}
		for _, c := range b.Changes {
			parts := strings.SplitN(c.Setting, ".", 3)
			sections[parts[0]+"."+parts[1]] = true
		}
		if len(b.Changes) > configBatchMaxItems || len(sections) > configBatchMaxGroups {
			skip(b.DeviceName, "Radio settings", "It needs more settings than one batch may change; apply the remaining changes from the device page.")
			continue
		}
		plan.Batches = append(plan.Batches, *b)
	}
	sort.SliceStable(plan.Batches, func(i, j int) bool {
		ri, rj := roleOrder(plan.Batches[i].Role), roleOrder(plan.Batches[j].Role)
		if ri != rj {
			return ri < rj
		}
		return plan.Batches[i].DeviceName < plan.Batches[j].DeviceName
	})
	for _, s := range rep.Suggestions {
		if s.Kind == "physical" {
			plan.Physical = append(plan.Physical, s.Title)
		}
	}
	plan.Physical = dedupeStrings(plan.Physical)
	if len(plan.Batches) == 0 && len(plan.Skipped) == 0 {
		plan.Notes = append(plan.Notes, "No transmit-power or channel change is needed from the current snapshots.")
	}
	return plan
}

func first(m []map[string]bool) map[string]bool {
	if len(m) == 0 {
		return nil
	}
	return m[0]
}

func roleOrder(role string) int {
	if role == "router" {
		return 1
	}
	return 0
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func wirelessRadios(cfg uciConfig) []string { return ucicfg.WirelessRadios(cfg) }

type advisorFleetRadio struct {
	DeviceID string
	Radio    string
	Band     string
	Channel  int
	WidthMHz int
	Covered  []int
}

// advisorFleetRadios lists every radio that is on a fixed channel, for conflict checks.
func advisorFleetRadios(cfgByID map[string]uciConfig) []advisorFleetRadio {
	var out []advisorFleetRadio
	for _, id := range advisorKeys(cfgByID) {
		cfg := cfgByID[id]
		for _, radio := range wirelessRadios(cfg) {
			if cfg["wireless."+radio+".disabled"] == "1" {
				continue
			}
			band := radioBand(cfg, "wireless."+radio)
			if band == "" {
				continue
			}
			ch, err := strconv.Atoi(cfg["wireless."+radio+".channel"])
			if err != nil || ch <= 0 {
				continue
			}
			width := autochannel.Width(cfg["wireless."+radio+".htmode"])
			cov := autochannel.Covered(band, ch, width)
			if cov == nil {
				cov = []int{ch}
			}
			out = append(out, advisorFleetRadio{DeviceID: id, Radio: radio, Band: band, Channel: ch, WidthMHz: width, Covered: cov})
		}
	}
	return out
}

// advisorChannelTarget returns the lowest safe channel for one radio and the radio it chose.
func advisorChannelTarget(r advisorRadio, cfgByID map[string]uciConfig, fleet []advisorFleetRadio, planned map[string]bool) (id, radio string, ch int, reason string) {
	cfg := cfgByID[r.DeviceID]
	if cfg == nil {
		return "", "", 0, "There is no stored configuration snapshot, so the radio cannot be planned."
	}
	radio = advisorRadioSection(cfg, r)
	if radio == "" {
		return "", "", 0, "The radio could not be matched to the stored configuration."
	}
	if planned[r.DeviceID+"\x00"+radio] {
		return "", "", 0, "Another clash on this radio is already planned."
	}
	band := radioBand(cfg, "wireless."+radio)
	width := autochannel.Width(cfg["wireless."+radio+".htmode"])
	pr := autochannel.Radio{DeviceID: r.DeviceID, Radio: radio, Band: band, Channel: r.Channel, WidthMHz: width,
		Allowed: advisorAllowedChannels(cfg, radio, band)}
	cands := make([]int, 0, len(pr.Allowed))
	for c := range pr.Allowed {
		cands = append(cands, c)
	}
	sort.Ints(cands)
	for _, c := range cands {
		if c == r.Channel || (band == "2g" && c != 1 && c != 6 && c != 11) {
			continue
		}
		cov, ok := autochannel.Usable(pr, c, autochannel.Settings{AllowDFS: false})
		if !ok {
			continue
		}
		taken := false
		for _, used := range fleet {
			if used.Band != band || (used.DeviceID == r.DeviceID && used.Radio == radio) {
				continue
			}
			if channelsIntersect(cov, used.Covered) || (band == "2g" && advisor.ChannelsOverlap(band, c, used.Channel)) {
				taken = true
				break
			}
		}
		if taken {
			continue
		}
		return r.DeviceID, radio, c, ""
	}
	reason = "No non-overlapping channel of " + strconv.Itoa(width) + " MHz is free in this band; DFS channels are left alone. Choose a channel on the device page."
	return "", "", 0, reason
}

func advisorRadioSection(cfg uciConfig, r advisorRadio) string {
	if r.Radio != "" && cfg["wireless."+r.Radio] == "wifi-device" {
		return r.Radio
	}
	for _, radio := range wirelessRadios(cfg) {
		if cfg["wireless."+radio+".disabled"] == "1" {
			continue
		}
		if radioBand(cfg, "wireless."+radio) == r.Band && cfg["wireless."+radio+".channel"] == strconv.Itoa(r.Channel) {
			return radio
		}
	}
	return ""
}

func channelsIntersect(a, b []int) bool {
	in := map[int]bool{}
	for _, c := range a {
		in[c] = true
	}
	for _, c := range b {
		if in[c] {
			return true
		}
	}
	return false
}

// advisorAllowedChannels is the regulatory list the radio advertises, else a conservative
// per-band default. DFS channels are marked so the planner can avoid them.
func advisorAllowedChannels(cfg uciConfig, radio, band string) map[int]autochannel.Channel {
	add := func(m map[int]autochannel.Channel, ch int) {
		m[ch] = autochannel.Channel{DFS: advisorDFSChannel(band, ch), Unavailable: autochannel.Weather(ch)}
	}
	out := map[int]autochannel.Channel{}
	for _, field := range strings.Fields(cfg["wireless."+radio+".channels"]) {
		if n, err := strconv.Atoi(field); err == nil && n > 0 {
			add(out, n)
		}
	}
	if len(out) > 0 {
		return out
	}
	switch band {
	case "2g":
		for ch := 1; ch <= 13; ch++ {
			add(out, ch)
		}
	case "5g":
		for ch := 36; ch <= 64; ch += 4 {
			add(out, ch)
		}
		for ch := 100; ch <= 144; ch += 4 {
			add(out, ch)
		}
		for ch := 149; ch <= 177; ch += 4 {
			add(out, ch)
		}
	case "6g":
		for ch := 1; ch <= 233; ch += 4 {
			add(out, ch)
		}
	}
	return out
}

func advisorDFSChannel(band string, ch int) bool { return advisor.DFSChannel(band, ch) }
