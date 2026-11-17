package main

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Radar events and DFS state (docs/wifi.md R12, read-only). hostapd logs every radar detection
// it saw on a DFS channel; the log ring buffer keeps only the recent past, so counts are "at
// least". Stored as volatile facts: no change rows, no state-version move. Nothing here writes
// to a device, moves a channel or feeds the advisor (that is a later, user-started slice).

// radarLogOperation reads the hostapd radar lines from the system log. BusyBox `logread` has no
// regex option, so the filter runs in the pipeline; `tail` bounds the answer (store review R1:
// every word must be a stock BusyBox applet, checked by the word-list test).
var radarLogOperation = operation{
	Name: "wifi_radar_log", Label: "Wi-Fi radar log", Class: operationRead, Roles: rolesAdmin,
	Timeout: 30 * time.Second, OutputLimit: 64 * 1024, Audit: auditBestEffort,
	command: `logread 2>/dev/null | grep DFS-RADAR | tail -n 200`,
}

// radarEvent is one radar detection: the channel hostapd was on and when OpenManage read it.
type radarEvent struct {
	Channel int
	Freq    int
	Seen    time.Time
}

var radarFreqPattern = regexp.MustCompile(`\bfreq=([0-9]+)\b`)

// parseRadarEvents reads the output of radarLogOperation. A radar line is a hostapd line
// carrying DFS-RADAR-DETECTED and a freq=<MHz> value; every other line is ignored, as are
// lines with no frequency and frequencies outside the 5 GHz band (radar detection exists only
// there). Requiring hostapd keeps kernel driver lines out: some drivers print the same marker
// for the same detection, which would double the count. Every event is stamped with the read
// time: the log's own timestamps are device-local and OpenManage has no reason to trust them.
// Capped at maxRadarEvents, matching the command's tail cap.
func parseRadarEvents(logText string, now time.Time) []radarEvent {
	var out []radarEvent
	for _, line := range strings.Split(logText, "\n") {
		if !strings.Contains(line, "hostapd") || !strings.Contains(line, "DFS-RADAR-DETECTED") {
			continue
		}
		m := radarFreqPattern.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		freq, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		ch, band := freqToChannel(freq)
		if band != "5g" || ch == 0 {
			continue
		}
		out = append(out, radarEvent{Channel: ch, Freq: freq, Seen: now})
		if len(out) >= maxRadarEvents {
			break
		}
	}
	return out
}

// radarRecords turns radar events and the DFS state `iw phy` reported into records: one
// wifi / radar event row per channel (count is "at least": the log is a ring buffer, and
// last_seen is the newest event OpenManage read) and one wifi / DFS channel row per channel
// the state named. Both sorted by channel.
func radarRecords(events []radarEvent, dfs map[int]string) []deviceRecord {
	counts := map[int]int{}
	last := map[int]time.Time{}
	for _, e := range events {
		counts[e.Channel]++
		if t, ok := last[e.Channel]; !ok || e.Seen.After(t) {
			last[e.Channel] = e.Seen
		}
	}
	channels := make([]int, 0, len(counts)+len(dfs))
	seen := map[int]bool{}
	for ch := range counts {
		channels = append(channels, ch)
		seen[ch] = true
	}
	for ch := range dfs {
		if !seen[ch] {
			channels = append(channels, ch)
			seen[ch] = true
		}
	}
	sort.Ints(channels)
	var out []deviceRecord
	for _, ch := range channels {
		if counts[ch] > 0 {
			out = append(out, deviceRecord{Category: "wifi", Entity: entityRadarEvent, Key: strconv.Itoa(ch), Fields: map[string]string{
				"channel": strconv.Itoa(ch), "count": strconv.Itoa(counts[ch]),
				"last_seen": last[ch].UTC().Format(time.RFC3339),
			}})
		}
	}
	for _, ch := range channels {
		if state, ok := dfs[ch]; ok && state != "" {
			out = append(out, deviceRecord{Category: "wifi", Entity: entityDFSChannel, Key: strconv.Itoa(ch), Fields: map[string]string{
				"state": state,
			}})
		}
	}
	return out
}

// ingestRadar stores radar detections and the DFS channel state an auto channel read saw.
// Both entities are replaced wholesale (even when empty, so rotated-out events disappear).
// Quiet by design: nothing to store is not an error.
func (a *app) ingestRadar(ctx context.Context, source, deviceID, logText string, dfs map[int]string) {
	a.ingestRadarAt(ctx, source, deviceID, logText, dfs, time.Now())
}

// preserveRadarLastSeen keeps a channel's stored last_seen while its count has not grown since
// the previous read, so re-reading the same ring-buffer lines on later polls does not advance
// last_seen. Once the count rises, the newer read time stands.
func preserveRadarLastSeen(recs, prev []deviceRecord) {
	type prior struct {
		count    int
		lastSeen string
	}
	byKey := map[string]prior{}
	for _, r := range prev {
		if r.Category != "wifi" || r.Entity != entityRadarEvent {
			continue
		}
		n, err := strconv.Atoi(r.Fields["count"])
		if err != nil || r.Fields["last_seen"] == "" {
			continue
		}
		byKey[r.Key] = prior{count: n, lastSeen: r.Fields["last_seen"]}
	}
	for i := range recs {
		if recs[i].Category != "wifi" || recs[i].Entity != entityRadarEvent {
			continue
		}
		p, ok := byKey[recs[i].Key]
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(recs[i].Fields["count"]); err == nil && n <= p.count {
			recs[i].Fields["last_seen"] = p.lastSeen
		}
	}
}

func (a *app) ingestRadarAt(ctx context.Context, source, deviceID, logText string, dfs map[int]string, now time.Time) {
	recs := radarRecords(parseRadarEvents(logText, now), dfs)
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	if len(recs) > 0 {
		if tx, err := a.db.Begin(ictx); err == nil {
			prev, lerr := loadDeviceRecords(ictx, tx, deviceID, func(c, e string) bool {
				return c == "wifi" && e == entityRadarEvent
			})
			_ = tx.Rollback(ictx)
			if lerr == nil {
				preserveRadarLastSeen(recs, prev)
			}
		}
	}
	w := recordWrite{Records: recs, Replace: func(c, e string) bool {
		return c == "wifi" && (e == entityRadarEvent || e == entityDFSChannel)
	}}
	if err := a.ingestRecords(ictx, source, deviceID, w); err != nil {
		logStoreFail("radar read", deviceID)
	}
}
