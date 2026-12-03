package main

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// What the automatic conflict rule decided on its latest pass, per router, in plain words, so
// the Addresses page can say why nothing has happened yet. Kept in memory only (like the poll
// cache it reads); after a restart the line is empty until the next poll. It carries counts
// and fixed text, never an address or a MAC.

type autoNote struct {
	At   time.Time
	Text string
}

type autoNoteStore struct {
	mu   sync.Mutex
	byID map[string]autoNote
}

func (s *autoNoteStore) set(deviceID string, at time.Time, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID == nil {
		s.byID = map[string]autoNote{}
	}
	s.byID[deviceID] = autoNote{At: at, Text: text}
}

func (s *autoNoteStore) get(deviceID string) (autoNote, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.byID[deviceID]
	return n, ok
}

const (
	autoNoteNoConfig   = "Waiting for OpenManage to read this router's saved settings."
	autoNoteNoPoll     = "Waiting for a recent check of this router (its last one is older than 15 minutes or missing)."
	autoNoteOtherHosts = "Waiting for a recent check of every other DHCP router, because their leases decide whether a change is safe."
	autoNoteTruncated  = "The router's client or lease list was too long to read completely, so nothing was changed."
	autoNotePending    = "Found a fixed-address device and confirmed it. One change is made per check, or a change was put off (the router was busy or its data unavailable), so it is tried again at the next check."
	autoNoteNone       = "Checked: no device with a fixed address was found inside the DHCP pool."
)

// autoNoteSightings describes candidates that still need more checks, with the time the next
// one is expected. every is the client poll interval.
// autoSkipText explains the devices the page lists as fixed that the rule leaves alone. Counts
// only. It is appended to every status once candidates are known.
func autoSkipText(k autoSkips) string {
	s := ""
	if k.ReservedElsewhere > 0 {
		s += fmt.Sprintf(" %d device(s) the page lists as fixed already have a reservation for another address on this router, so adding one would double-book them; fix the device's own network settings.", k.ReservedElsewhere)
	}
	if k.OnlyInOlderPoll > 0 {
		s += fmt.Sprintf(" %d more only appear in a check older than 15 minutes; the rule waits for a fresh one.", k.OnlyInOlderPoll)
	}
	return s
}

func autoNoteSightings(found, need int, every time.Duration) string {
	s := "device"
	if found != 1 {
		s = "devices"
	}
	return fmt.Sprintf("Found %d %s with a fixed address inside the DHCP pool. A change needs the same finding on %d separate checks (one about every %d minutes); nothing is changed before that.",
		found, s, need, int(every.Minutes()))
}

// clientPollEvery is how often each device is polled; 5 minutes when it cannot be read.
func (a *app) clientPollEvery(ctx context.Context) time.Duration {
	var secs int
	if err := a.db.QueryRow(ctx, `SELECT client_poll_interval_seconds FROM monitoring_settings WHERE id=TRUE`).Scan(&secs); err != nil || secs <= 0 {
		secs = 300
	}
	return time.Duration(secs) * time.Second
}
