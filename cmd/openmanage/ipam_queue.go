package main

import (
	"net/http"
	"sort"
	"time"
)

// The single "Check my addresses" queue (docs/addresses.md Part 0, P1). It merges the three
// older lists, address conflicts, "Check my DHCP" cards and DHCP pool advice, into one list
// ordered by harm. It reads only the store and contacts no device. The old endpoints stay.

const (
	queueConflict = "conflict"
	queueDHCP     = "dhcp"
	queuePool     = "pool"

	// Rank bands, lower first: things that break devices, then things that may confuse,
	// then tidy-ups, then advice.
	queueRankProblem = 0
	queueRankWarning = 100
	queueRankCheck   = 200 // plus the card's position in its own check, which is already ordered
	queueRankPool    = 900
)

type queueItem struct {
	ID       string `json:"id"`
	Source   string `json:"source"` // conflict, dhcp or pool
	Rank     int    `json:"rank"`
	Severity string `json:"severity"` // problem, warning or advice
	Title    string `json:"title"`
	Message  string `json:"message"`
	DeviceID string `json:"device_id,omitempty"`

	Conflict *ipamConflict   `json:"conflict,omitempty"`
	Card     *dhcpCheckCard  `json:"card,omitempty"`
	Pool     *poolSuggestion `json:"pool,omitempty"`

	// Skipped marks an item the caller chose to hide. It is only set on entries in the
	// response's skipped list, never on the working items.
	Skipped        bool       `json:"skipped,omitempty"`
	DismissedUntil *time.Time `json:"dismissed_until,omitempty"`
}

type queueInput struct {
	Conflicts []ipamConflict
	// Cards holds each DHCP host's check cards in the host's own order.
	Cards []queueCards
	Pools []poolSuggestion
	// Key is the server encryption key. When set, a duplicate-MAC conflict's id carries a
	// keyed digest of its MAC so two conflicts for one dual-MAC pair stay separate. A queue
	// id never contains a full MAC.
	Key []byte
}

type queueCards struct {
	DeviceID string
	Cards    []dhcpCheckCard
}

// conflictQueueID is stable for the same conflict. It carries the whole address set of a
// multi-address conflict and, when a key is available, a keyed MAC digest, so two conflicts
// for one dual-MAC pair do not share a Skip choice. The id never contains a full MAC.
func conflictQueueID(c ipamConflict, key []byte) string {
	id := "conflict|" + c.Kind + "|" + c.IP + "|" + c.Subnet
	if len(c.IPs) > 0 {
		id += "|ips:" + boundedKey(c.IPs)
	}
	if len(key) > 0 && c.mac != "" {
		id += "|m:" + macSeenKey(key, c.mac)
	}
	return id
}

// buildCheckQueue merges and orders the queue. Notes (nothing to fix), pools that already fit
// and pools with no proposal are left out. A DHCP card about an address that already has a
// conflict item is dropped, so one problem shows once; the conflict item carries the guided fix.
func buildCheckQueue(in queueInput) []queueItem {
	items := []queueItem{}
	conflictIPs := map[string]bool{}
	for i := range in.Conflicts {
		c := in.Conflicts[i]
		if c.Severity == severityNote {
			continue
		}
		rank := queueRankProblem
		if c.Severity == severityWarning {
			rank = queueRankWarning
		}
		if c.IP != "" {
			conflictIPs[c.IP] = true
		}
		for _, ip := range c.IPs {
			conflictIPs[ip] = true
		}
		title := "Conflict"
		if c.Kind == conflictOneDeviceTwoLinks {
			title = "Two connections"
		}
		if c.IP != "" {
			title += ": " + c.IP
		}
		items = append(items, queueItem{ID: conflictQueueID(c, in.Key), Source: queueConflict, Rank: rank + i,
			Severity: c.Severity, Title: title, Message: c.Message, Conflict: &c})
	}
	for _, dc := range in.Cards {
		for i := range dc.Cards {
			c := dc.Cards[i]
			if c.IP != "" && conflictIPs[c.IP] {
				continue
			}
			sev := severityWarning
			if c.Kind == checkInPool || c.Kind == checkStale || c.Kind == checkNoName {
				sev = "advice"
			}
			key := c.Key
			if key == "" {
				key = "ip:" + c.IP
			}
			items = append(items, queueItem{ID: "dhcp|" + dc.DeviceID + "|" + c.Kind + "|" + key + "|" + c.IP, Source: queueDHCP,
				Rank: queueRankCheck + i, Severity: sev, Title: c.Title, Message: c.Message, DeviceID: dc.DeviceID, Card: &c})
		}
	}
	for i := range in.Pools {
		p := in.Pools[i]
		if p.Status != "suggest" || p.Suggested == nil {
			continue
		}
		items = append(items, queueItem{ID: "pool|" + p.DeviceID + "|" + p.Interface, Source: queuePool, Rank: queueRankPool + i,
			Severity: "advice", Title: "DHCP pool on " + p.DeviceName + " (" + p.CIDR + ")", Message: "A different pool would fit your devices better.",
			DeviceID: p.DeviceID, Pool: &p})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Rank < items[j].Rank })
	return items
}

// listIPAMQueue serves GET /api/ipam/queue. Everyone sees conflicts and pool advice; only
// administrators get DHCP check cards and the guided fix on a conflict (same as the old
// endpoints).
func (a *app) listIPAMQueue(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_ipam_queue") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	in, status, msg := a.loadIPAMInputs(ctx)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	v := buildIPAMView(in)
	pools, err := a.poolSuggestionsFor(ctx, v)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load address plan roles")
		return
	}
	qi := queueInput{Conflicts: ipamForRole(v, user.Role).Conflicts, Pools: pools}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	qi.Key = key
	if canDo(user.Role, "get_d_h_c_p_check") {
		for _, rt := range in.Routers {
			if rt.Cfg == nil {
				continue
			}
			cards, _, status, msg := a.dhcpCheckFor(ctx, in, rt, checkDefaultStaleDays)
			if status != 0 {
				writeError(w, status, msg)
				return
			}
			qi.Cards = append(qi.Cards, queueCards{DeviceID: rt.DeviceID, Cards: cards})
		}
	}
	items := buildCheckQueue(qi)
	dismissed, err := a.loadIPAMQueueDismissals(ctx, user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load hidden items")
		return
	}
	visible, hidden := filterIPAMQueue(items, dismissed, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"items": visible, "count": len(visible), "skipped": hidden})
}
