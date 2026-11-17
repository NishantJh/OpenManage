package main

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Fixture log text in BusyBox logread shape: hostapd radar lines mixed with everything else a
// device logs, including a kernel driver line that carries the same marker.
const radarFixture = `Mon Nov 17 20:15:01 2026 daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=5260 ht_enabled=1 chan_offset=0 chan_width=20 cf1=5260 cf2=0
Mon Nov 17 20:15:30 2026 daemon.notice hostapd: wlan1: DFS-PRE-CAC freq=5260
Mon Nov 17 20:16:02 2026 daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=5520 ht_enabled=1 chan_offset=0 chan_width=20 cf1=5520 cf2=0
Mon Nov 17 20:16:44 2026 daemon.info dnsmasq[1]: read /etc/hosts - 5 addresses
Mon Nov 17 20:17:10 2026 daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=2437 ht_enabled=1
Mon Nov 17 20:17:20 2026 daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED chan_width=20
Mon Nov 17 20:17:30 2026 kern.info kernel: [ 1234.567 ] ath10k_pci wlan1: DFS-RADAR-DETECTED freq=5260`

func TestParseRadarEvents(t *testing.T) {
	now := time.Date(2026, 11, 17, 20, 20, 0, 0, time.UTC)
	t.Run("two events on one channel give count 2 and the later last_seen", func(t *testing.T) {
		text := "daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=5260\n" +
			"daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=5260\n"
		events := parseRadarEvents(text, now)
		recs := radarRecords(events, nil)
		if len(recs) != 1 || recs[0].Entity != entityRadarEvent || recs[0].Key != "52" {
			t.Fatalf("records = %+v, want one radar event for channel 52", recs)
		}
		if recs[0].Fields["count"] != "2" {
			t.Fatalf("count = %q, want 2", recs[0].Fields["count"])
		}
		if got := recs[0].Fields["last_seen"]; got != now.Format(time.RFC3339) {
			t.Fatalf("last_seen = %q, want %q", got, now.Format(time.RFC3339))
		}
	})
	t.Run("fixture keeps only 5 GHz hostapd radar lines", func(t *testing.T) {
		events := parseRadarEvents(radarFixture, now)
		if len(events) != 2 {
			t.Fatalf("events = %+v, want 2 (5260 and 5520)", events)
		}
		if events[0].Channel != 52 || events[1].Channel != 104 {
			t.Fatalf("channels = %d, %d, want 52 and 104", events[0].Channel, events[1].Channel)
		}
		for _, e := range events {
			if !e.Seen.Equal(now) {
				t.Fatalf("event time = %v, want the read time %v", e.Seen, now)
			}
		}
	})
	t.Run("empty input", func(t *testing.T) {
		if got := parseRadarEvents("", now); got != nil {
			t.Fatalf("empty input gave %+v, want nil", got)
		}
	})
	t.Run("garbage input", func(t *testing.T) {
		if got := parseRadarEvents("\x00\xff not a log\n\n***\nfreq=5260", now); got != nil {
			t.Fatalf("garbage input gave %+v, want nil", got)
		}
	})
	t.Run("250 radar lines are capped", func(t *testing.T) {
		line := "daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=5260\n"
		events := parseRadarEvents(strings.Repeat(line, 250), now)
		if len(events) != maxRadarEvents {
			t.Fatalf("events = %d, want the cap %d", len(events), maxRadarEvents)
		}
	})
}

func TestRadarRecords(t *testing.T) {
	t1 := time.Date(2026, 11, 17, 20, 15, 0, 0, time.UTC)
	t2 := t1.Add(2 * time.Minute)
	t.Run("fields are exact and sorted by channel", func(t *testing.T) {
		events := []radarEvent{
			{Channel: 104, Freq: 5520, Seen: t1},
			{Channel: 36, Freq: 5180, Seen: t1},
			{Channel: 52, Freq: 5260, Seen: t1},
			{Channel: 52, Freq: 5260, Seen: t2},
		}
		dfs := map[int]string{52: "usable", 100: "unavailable"}
		recs := radarRecords(events, dfs)
		if len(recs) != 5 {
			t.Fatalf("records = %+v, want 3 radar events and 2 DFS channels", recs)
		}
		// Radar events first, in channel order.
		for i, want := range []string{"36", "52", "104"} {
			r := recs[i]
			if r.Category != "wifi" || r.Entity != entityRadarEvent || r.Key != want {
				t.Fatalf("radar record %d = %+v, want channel %s", i, r, want)
			}
			if r.Fields["channel"] != want {
				t.Fatalf("channel field = %q, want %q", r.Fields["channel"], want)
			}
		}
		if recs[1].Fields["count"] != "2" {
			t.Fatalf("count = %q, want 2", recs[1].Fields["count"])
		}
		if got := recs[1].Fields["last_seen"]; got != t2.UTC().Format(time.RFC3339) {
			t.Fatalf("last_seen = %q, want the later event time %q", got, t2.UTC().Format(time.RFC3339))
		}
		if recs[0].Fields["count"] != "1" || recs[0].Fields["last_seen"] != t1.UTC().Format(time.RFC3339) {
			t.Fatalf("single event fields wrong: %+v", recs[0].Fields)
		}
		// DFS channels after them, in channel order.
		for i, want := range []struct{ key, state string }{{"52", "usable"}, {"100", "unavailable"}} {
			r := recs[3+i]
			if r.Category != "wifi" || r.Entity != entityDFSChannel || r.Key != want.key || r.Fields["state"] != want.state {
				t.Fatalf("DFS record %d = %+v, want channel %s state %s", i, r, want.key, want.state)
			}
		}
	})
	t.Run("empty input gives nothing", func(t *testing.T) {
		if got := radarRecords(nil, nil); got != nil {
			t.Fatalf("empty input gave %+v, want nil", got)
		}
		if got := radarRecords(nil, map[int]string{}); got != nil {
			t.Fatalf("empty dfs gave %+v, want nil", got)
		}
	})
}

func TestPreserveRadarLastSeen(t *testing.T) {
	t1 := "2026-11-17T20:15:00Z"
	t2 := "2026-11-17T21:15:00Z"
	prev := []deviceRecord{
		{Category: "wifi", Entity: entityRadarEvent, Key: "52", Fields: map[string]string{"channel": "52", "count": "2", "last_seen": t1}},
		{Category: "wifi", Entity: entityRadarEvent, Key: "100", Fields: map[string]string{"channel": "100", "count": "1", "last_seen": t1}},
	}
	recs := []deviceRecord{
		{Category: "wifi", Entity: entityRadarEvent, Key: "52", Fields: map[string]string{"channel": "52", "count": "2", "last_seen": t2}},
		{Category: "wifi", Entity: entityRadarEvent, Key: "100", Fields: map[string]string{"channel": "100", "count": "2", "last_seen": t2}},
		{Category: "wifi", Entity: entityRadarEvent, Key: "104", Fields: map[string]string{"channel": "104", "count": "1", "last_seen": t2}},
		{Category: "wifi", Entity: entityDFSChannel, Key: "52", Fields: map[string]string{"state": "usable"}},
	}
	preserveRadarLastSeen(recs, prev)
	if got := recs[0].Fields["last_seen"]; got != t1 {
		t.Fatalf("unchanged count moved last_seen to %q, want %q", got, t1)
	}
	if got := recs[1].Fields["last_seen"]; got != t2 {
		t.Fatalf("grown count kept last_seen %q, want %q", got, t2)
	}
	if got := recs[2].Fields["last_seen"]; got != t2 {
		t.Fatalf("new channel last_seen = %q, want %q", got, t2)
	}
}

func TestRadarLogCommandUsesOnlyStockTools(t *testing.T) {
	allowed := map[string]bool{"logread": true, "grep": true, "tail": true, "DFS-RADAR": true,
		"n": true, "dev": true, "null": true}
	for _, word := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(radarLogOperation.command, -1) {
		if !allowed[word] {
			t.Errorf("radar command uses %q; stock OpenWrt may not have it", word)
		}
	}
}

// TestIngestRadarStoresRecordsQuietly checks the store write: both entities stored, volatile
// (no state-version move, no change rows), replaced wholesale on the next read, and quiet when
// there is nothing to store. Needs OPENMANAGE_TEST_DATABASE_URL; skips otherwise.
func TestIngestRadarStoresRecordsQuietly(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	version := func() int64 {
		var v int64
		if err := db.QueryRow(ctx, `SELECT state_version FROM device_state_meta WHERE id=1`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	stored := func() (events, dfs int) {
		rows, err := db.Query(ctx, `SELECT entity, count(*) FROM device_records
			WHERE device_id=$1 AND entity IN ($2,$3) GROUP BY entity`, deviceID, entityRadarEvent, entityDFSChannel)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var e string
			var n int
			if err := rows.Scan(&e, &n); err != nil {
				t.Fatal(err)
			}
			if e == entityRadarEvent {
				events = n
			} else {
				dfs = n
			}
		}
		return events, dfs
	}
	before := version()
	eventsBefore, dfsBefore := stored()

	// Quiet: a log with no radar lines stores nothing and is not an error.
	a.ingestRadar(ctx, ingestSourcePoll, deviceID,
		"Mon Nov 17 20:16:44 2026 daemon.info dnsmasq-dhcp[1]: DHCPACK(br-lan) 192.168.1.42 aa:bb:cc:dd:ee:ff", nil)
	if events, dfs := stored(); events != eventsBefore || dfs != dfsBefore {
		t.Fatal("a log with no radar lines stored something")
	}

	a.ingestRadar(ctx, ingestSourcePoll, deviceID, radarFixture, map[int]string{52: "usable"})
	events, dfs := stored()
	if events != 2 || dfs != 1 {
		t.Fatalf("stored %d radar events and %d DFS channels, want 2 and 1", events, dfs)
	}
	var count, lastSeen, state string
	if err := db.QueryRow(ctx, `SELECT fields->>'count', fields->>'last_seen' FROM device_records
		WHERE device_id=$1 AND entity=$2 AND key='52'`, deviceID, entityRadarEvent).Scan(&count, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if count != "1" {
		t.Fatalf("stored count = %q, want 1 (one 5260 line in the fixture; the other event is channel 104)", count)
	}
	if err := db.QueryRow(ctx, `SELECT fields->>'state' FROM device_records
		WHERE device_id=$1 AND entity=$2 AND key='52'`, deviceID, entityDFSChannel).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "usable" {
		t.Fatalf("stored state = %q, want usable", state)
	}
	// Volatile: no state-version move and no change row.
	if v := version(); v != before {
		t.Fatalf("state version moved from %d to %d; radar records must be volatile", before, v)
	}
	var changes int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&changes); err != nil {
		t.Fatal(err)
	}
	if changes != 0 {
		t.Fatalf("radar records wrote %d change rows; they must be quiet", changes)
	}

	// Replaced wholesale: a later read without channel 104 or the DFS state removes their rows,
	// while channel 52 stays at count 1 and keeps its earlier last_seen.
	t1 := time.Now().UTC().Truncate(time.Second).Add(10 * time.Minute)
	t2 := t1.Add(30 * time.Minute)
	t3 := t2.Add(30 * time.Minute)
	oneLine := "daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=5260"
	a.ingestRadarAt(ctx, ingestSourcePoll, deviceID, oneLine, nil, t1)
	events, dfs = stored()
	if events != 1 || dfs != 0 {
		t.Fatalf("after the second read: %d radar events and %d DFS channels, want 1 and 0", events, dfs)
	}
	var kept string
	if err := db.QueryRow(ctx, `SELECT fields->>'last_seen' FROM device_records
		WHERE device_id=$1 AND entity=$2 AND key='52'`, deviceID, entityRadarEvent).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != lastSeen {
		t.Fatalf("unchanged count moved last_seen from %q to %q", lastSeen, kept)
	}

	// Same log read twice, later: last_seen must stay unchanged when the count did not rise.
	a.ingestRadarAt(ctx, ingestSourcePoll, deviceID, oneLine, nil, t2)
	if err := db.QueryRow(ctx, `SELECT fields->>'last_seen' FROM device_records
		WHERE device_id=$1 AND entity=$2 AND key='52'`, deviceID, entityRadarEvent).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != lastSeen {
		t.Fatalf("same log read twice moved last_seen to %q, want %q", kept, lastSeen)
	}

	// Once the count grows, last_seen updates to the newer read time.
	a.ingestRadarAt(ctx, ingestSourcePoll, deviceID, oneLine+"\n"+oneLine, nil, t3)
	if err := db.QueryRow(ctx, `SELECT fields->>'count', fields->>'last_seen' FROM device_records
		WHERE device_id=$1 AND entity=$2 AND key='52'`, deviceID, entityRadarEvent).Scan(&count, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if count != "2" || lastSeen != t3.Format(time.RFC3339) {
		t.Fatalf("grown count gave (%q, %q), want (2, %q)", count, lastSeen, t3.Format(time.RFC3339))
	}

	// Empty log and no DFS state: rotated-out events are replaced with an empty set so old rows vanish.
	a.ingestRadarAt(ctx, ingestSourcePoll, deviceID, "", nil, t3.Add(time.Minute))
	events, dfs = stored()
	if events != 0 || dfs != 0 {
		t.Fatalf("empty read left %d radar events and %d DFS channels, want 0 and 0", events, dfs)
	}
}
