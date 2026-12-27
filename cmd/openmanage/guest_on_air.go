package main

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"
)

// Whether each Wi-Fi network is on the air (docs/dev/design/guest-wifi.md). The client poll
// already reads the wireless status and the hostapd objects, so it stores which wifi-iface
// sections are broadcasting. A network that is on in the settings but missing from a fresh
// read is shown as a problem. No read, or an old one, says nothing: unknown is not "off".

const (
	entityOnAir   = "on air"
	onAirMaxAge   = 15 * time.Minute
	onAirKey      = "sections"
	wifiStatusTag = "@@ wifi"
	// A radar check takes 1 minute, or 10 on the weather radar channels.
	radarCheckMax = 11 * time.Minute
)

// radarSections lists the sections on a radio whose interface is in its radar check (the
// "##radar" lines of the client poll).
func radarSections(output string) []string {
	cac := map[string]bool{}
	in := false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "##") || strings.HasPrefix(line, "@@") {
			in = line == "##radar"
			continue
		}
		if in && line != "" {
			cac[line] = true
		}
	}
	idx := strings.Index(output, wifiStatusTag)
	if len(cac) == 0 || idx < 0 {
		return nil
	}
	status := []string{strings.TrimSpace(output[idx+len(wifiStatusTag):])}
	byName := parseSectionIfnames(status)
	var out []string
	for _, ifaces := range parseWirelessIfnames(status) {
		waiting := false
		for _, i := range ifaces {
			waiting = waiting || cac[i]
		}
		if !waiting {
			continue
		}
		for section, iface := range byName {
			if slices.Contains(ifaces, iface) {
				out = append(out, section)
			}
		}
	}
	sort.Strings(out)
	return out
}

// onAirSections lists the sections that have both an interface and a hostapd object in one
// client poll. ok is false when the wireless status did not answer.
func onAirSections(output string) (sections []string, ok bool) {
	idx := strings.Index(output, wifiStatusTag)
	if idx < 0 {
		return nil, false
	}
	byName := parseSectionIfnames([]string{strings.TrimSpace(output[idx+len(wifiStatusTag):])})
	if byName == nil {
		return nil, false
	}
	up := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		if name, found := strings.CutPrefix(strings.TrimSpace(line), "@@ hostapd."); found {
			up[name] = true
		}
	}
	sections = []string{}
	for section, iface := range byName {
		if up[iface] {
			sections = append(sections, section)
		}
	}
	sort.Strings(sections)
	return sections, true
}

func (a *app) storeOnAir(ctx context.Context, deviceID, output string) error {
	sections, ok := onAirSections(output)
	if !ok {
		return nil
	}
	radar, since := strings.Join(radarSections(output), "\n"), ""
	if radar != "" {
		// Keep the time the wait was first seen, so one that never ends becomes a fault.
		if err := a.db.QueryRow(ctx, `SELECT COALESCE(fields->>'radar_since','') FROM device_records
			WHERE device_id=$1 AND category='wifi' AND entity=$2 AND key=$3 AND read_at > $4`,
			deviceID, entityOnAir, onAirKey, time.Now().Add(-onAirMaxAge)).Scan(&since); err != nil || since == "" {
			since = time.Now().UTC().Format(time.RFC3339)
		}
	}
	return a.ingestRecords(ctx, ingestSourcePoll, deviceID, recordWrite{Records: []deviceRecord{{
		Category: "wifi", Entity: entityOnAir, Key: onAirKey,
		Fields: map[string]string{"sections": strings.Join(sections, "\n"), "radar": radar, "radar_since": since},
	}}})
}

// offAir is one network, or a whole radio (no section), that should broadcast and does not.
type offAir struct {
	DeviceID, DeviceName, Section, SSID, Band, Radio string
	ReadAt                                           time.Time
}

// waitingSections are the sections still inside a normal radar wait. After radarCheckMax
// they count as not broadcasting again.
func waitingSections(radar, since string, now time.Time) string {
	start, err := time.Parse(time.RFC3339, since)
	if err != nil || now.Sub(start) > radarCheckMax {
		return ""
	}
	return radar
}

// offAirNetworks is the pure check for one device. It lists each network that is on in the
// settings and not among the broadcasting ones; a radio with none on the air is listed once,
// without a section. A network with a schedule or pause is meant to go off.
func offAirNetworks(cfg uciConfig, broadcasting string, scheduled map[string]bool) []offAir {
	on := map[string]bool{}
	for _, s := range strings.Split(broadcasting, "\n") {
		on[s] = true
	}
	var out []offAir
	for _, r := range guestRadios(cfg) { // the enabled radios
		var missing []offAir
		expected := 0
		for _, section := range uciSections(cfg, "wireless", "wifi-iface") {
			p := "wireless." + section + "."
			// An anonymous section has another name on the device than in the export, so it
			// cannot be matched: unknown.
			if strings.HasPrefix(section, "@") || cfg[p+"device"] != r.Radio || cfg[p+"disabled"] == "1" || (cfg[p+"mode"] != "" && cfg[p+"mode"] != "ap") || scheduled[cfg[p+"ssid"]] {
				continue
			}
			expected++
			if !on[section] {
				missing = append(missing, offAir{Section: section, SSID: cfg[p+"ssid"], Band: r.Band, Radio: r.Radio})
			}
		}
		if expected > 0 && len(missing) == expected {
			missing = append([]offAir{{Band: r.Band, Radio: r.Radio}}, missing...)
		}
		out = append(out, missing...)
	}
	return out
}

// scheduledSSIDs are the names a schedule or pause may switch off.
func (a *app) scheduledSSIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := a.db.Query(ctx, `SELECT ssid FROM wifi_schedules WHERE enabled OR paused_until > NOW()`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var ssid string
		if err := rows.Scan(&ssid); err != nil {
			return nil, err
		}
		out[ssid] = true
	}
	return out, rows.Err()
}

// networksOffAir checks every answering device that has a fresh broadcasting read.
func (a *app) networksOffAir(ctx context.Context, now time.Time) ([]offAir, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, COALESCE(r.fields->>'sections',''),
			COALESCE(r.fields->>'radar',''), COALESCE(r.fields->>'radar_since',''), r.read_at
		FROM devices d JOIN device_records r ON r.device_id=d.id AND r.category='wifi' AND r.entity=$1 AND r.key=$2
		WHERE d.status IN ('online','degraded') AND r.read_at > $3 ORDER BY d.name, d.id`,
		entityOnAir, onAirKey, now.Add(-onAirMaxAge))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type read struct {
		id, name, on, radar, since string
		at                         time.Time
	}
	var reads []read
	for rows.Next() {
		var r read
		if err := rows.Scan(&r.id, &r.name, &r.on, &r.radar, &r.since, &r.at); err != nil {
			return nil, err
		}
		reads = append(reads, r)
	}
	if err := rows.Err(); err != nil || len(reads) == 0 {
		return nil, err
	}
	scheduled, err := a.scheduledSSIDs(ctx)
	if err != nil {
		return nil, err
	}
	var out []offAir
	for _, r := range reads {
		cfg, _, found, err := a.latestSnapshotConfig(ctx, r.id)
		if err != nil || !found {
			continue // unknown
		}
		for _, o := range offAirNetworks(cfg, r.on+"\n"+waitingSections(r.radar, r.since, now), scheduled) {
			o.DeviceID, o.DeviceName, o.ReadAt = r.id, r.name, r.at
			out = append(out, o)
		}
	}
	return out, nil
}

// attentionOffAirItems: one card per silent radio, else one per network and device.
func (a *app) attentionOffAirItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	off, err := a.networksOffAir(ctx, now)
	if err != nil {
		return nil, err
	}
	items := offAirItems(off)
	for i := range items {
		if a.repair.count(items[i].Devices[0].ID+"|"+items[i].Action.Radio) >= repairMaxTries {
			items[i].Detail += " OpenManage restarted this radio twice and it is still off. Check its channel."
		}
	}
	return items, nil
}

func offAirItems(off []offAir) []attentionItem {
	out := []attentionItem{}
	silent, at := map[string]bool{}, map[string]int{}
	for _, o := range off {
		radio := o.DeviceID + "|" + o.Band
		item := attentionItem{
			Severity: "warning", Source: "devices",
			Devices:  []attentionDevice{{ID: o.DeviceID, Name: o.DeviceName}},
			Evidence: attentionEvidence{To: attentionTime(o.ReadAt)},
			Action:   attentionAction{Kind: "repair", Path: "/devices/" + o.DeviceID, Label: "Repair", Radio: o.Radio},
			Since:    o.ReadAt, Dismissible: true,
		}
		if o.Section == "" {
			silent[radio] = true
			item.Key = "radio_off_air:" + radio
			item.Title = bandLabel(o.Band) + " Wi-Fi is not broadcasting on " + o.DeviceName
			item.Detail = "The radio is on in the settings, but none of its networks is on the air."
			out = append(out, item)
			continue
		}
		if silent[radio] {
			continue
		}
		key := o.DeviceID + "|" + o.SSID
		if i, seen := at[key]; seen {
			out[i].Detail += " Also off on " + bandLabel(o.Band) + "."
			continue
		}
		at[key] = len(out)
		item.Key = "off_air:" + key
		item.Title = o.SSID + " is not broadcasting on " + o.DeviceName
		item.Detail = "The network is on in the settings but not on the air on " + bandLabel(o.Band) + "."
		out = append(out, item)
	}
	return out
}
