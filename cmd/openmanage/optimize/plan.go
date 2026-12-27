// Package optimize is the pure Wi-Fi optimize planner (code review D5): no database, no SSH.
package optimize

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// The entry statuses match the roaming preview run.
const (
	EntryReady      = "ready"
	EntrySkipped    = "skipped"
	EntryUnreadable = "unreadable"
)

type RadioItem struct {
	Setting  string `json:"setting"`
	Label    string `json:"label"`
	OldValue string `json:"old_value"`
	NewValue string `json:"new_value"`
}

type Skip struct {
	DeviceName string `json:"device_name"`
	Item       string `json:"item"`
	Reason     string `json:"reason"`
}

type Batch struct {
	DeviceID   string
	DeviceName string
	Role       string
	Items      []RadioItem
}

type ItemView struct {
	ID         int64       `json:"id"`
	Kind       string      `json:"kind"`
	Title      string      `json:"title"`
	Notice     string      `json:"notice"`
	DeviceName string      `json:"device_name"`
	SSID       string      `json:"ssid,omitempty"`
	DeviceID   string      `json:"device_id,omitempty"`
	Changes    []RadioItem `json:"changes"`
	Risk       string      `json:"risk"`
	Selected   bool        `json:"selected"`
	Status     string      `json:"status"`
	Detail     string      `json:"detail,omitempty"`
}

type RunView struct {
	ID        int64      `json:"id"`
	Status    string     `json:"status"`
	Detail    string     `json:"detail,omitempty"`
	ExpiresAt time.Time  `json:"expires_at"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	Items     []ItemView `json:"items"`
	Skipped   []Skip     `json:"skipped"`
	Notes     []string   `json:"notes"`
}

type PlannedItem struct {
	Kind         string
	DeviceID     string
	SSID         string
	RoamingRunID *int64
	Changes      []RadioItem
	Notice       string
}

type RoamingChange struct {
	Option string
	Before *string
	After  *string
}

type RoamingSection struct {
	Section string
	Band    string
	Changes []RoamingChange
}

type RoamingEntry struct {
	DeviceName string
	Status     string
	Reason     string
	Detail     string
	Sections   []RoamingSection
}

type RoamingRun struct {
	ID      int64
	SSID    string
	Status  string
	Entries []RoamingEntry
}

// Notice uses the S8d wording: say what people will feel, not what changes.
func Notice(names []string) string {
	names = dedupe(NonEmpty(names))
	switch len(names) {
	case 0:
		return "Phones and laptops drop Wi-Fi for about 20 seconds, then reconnect."
	case 1:
		return "Phones and laptops on " + names[0] + " drop Wi-Fi for about 20 seconds, then reconnect."
	}
	where := JoinNames(names)
	if len(names) > 3 {
		where = strings.Join(names[:3], ", ") + " and " + strconv.Itoa(len(names)-3) + " more"
	}
	return "Phones and laptops on " + where + " drop Wi-Fi for about 20 seconds each, then reconnect."
}

func NonEmpty(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func JoinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	default:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
}

func dedupe(in []string) []string {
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

func BandLabel(band string) string {
	switch band {
	case "2g":
		return "2.4 GHz"
	case "5g":
		return "5 GHz"
	case "6g":
		return "6 GHz"
	}
	return band
}

// RoamingOptionLabel names the only roaming options the plan may carry. Anything else is
// ignored, so a future value-bearing option can never be copied into a stored view.
func RoamingOptionLabel(option string) (string, bool) {
	switch option {
	case "ieee80211r":
		return "Fast roaming (802.11r)", true
	case "ieee80211k":
		return "Neighbour reports (802.11k)", true
	case "bss_transition":
		return "Network steering (802.11v)", true
	case "mobility_domain":
		return "Mobility domain", true
	case "ft_over_ds":
		return "Fast roaming over DS", true
	case "ft_psk_generate_local":
		return "Local fast-roaming keys", true
	case "reassociation_deadline":
		return "Reassociation deadline", true
	}
	return "", false
}

func Deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// RoamingChanges flattens the per-AP roaming plan into display changes. The access point and
// band stay in the label so the list says which radio restarts.
func RoamingChanges(entries []RoamingEntry) (changes []RadioItem, names []string) {
	for _, e := range entries {
		if e.Status != EntryReady {
			continue
		}
		var entryChanges []RadioItem
		for _, section := range e.Sections {
			band := BandLabel(section.Band)
			for _, change := range section.Changes {
				label, ok := RoamingOptionLabel(change.Option)
				if !ok {
					continue
				}
				full := e.DeviceName + " · "
				if band != "" {
					full += band + " · "
				}
				entryChanges = append(entryChanges, RadioItem{
					Setting:  change.Option,
					Label:    full + label,
					OldValue: Deref(change.Before),
					NewValue: Deref(change.After),
				})
			}
		}
		if len(entryChanges) == 0 {
			continue
		}
		names = append(names, e.DeviceName)
		changes = append(changes, entryChanges...)
	}
	return changes, names
}

// RoamingOutcome turns one prepared roaming run into an optimize item, or explains why there
// is none. A run with an unreadable access point is not offered: the existing apply path
// refuses such a run, so an applyable item must not include it.
func RoamingOutcome(prepared RoamingRun) (*PlannedItem, []Skip, string) {
	skipped := []Skip{}
	blocked := false
	for _, e := range prepared.Entries {
		switch e.Status {
		case EntryUnreadable:
			blocked = true
			skipped = append(skipped, Skip{DeviceName: e.DeviceName, Item: "Fast roaming for " + prepared.SSID,
				Reason: "It could not be read; preview again after it is reachable."})
		case EntrySkipped:
			reason := strings.TrimSpace(e.Reason)
			if reason == "" {
				reason = strings.TrimSpace(e.Detail)
			}
			if reason == "" {
				reason = "The access point was skipped."
			}
			skipped = append(skipped, Skip{DeviceName: e.DeviceName, Item: "Fast roaming for " + prepared.SSID, Reason: reason})
		}
	}
	if blocked {
		return nil, skipped, "Fast roaming for " + prepared.SSID + " was skipped because an access point could not be read."
	}
	changes, names := RoamingChanges(prepared.Entries)
	if prepared.Status == "nothing_to_do" || len(changes) == 0 {
		return nil, skipped, ""
	}
	runID := prepared.ID
	return &PlannedItem{Kind: "roaming", SSID: prepared.SSID, RoamingRunID: &runID,
		Changes: changes, Notice: Notice(names)}, skipped, ""
}

// PlanItems orders what to change: roaming first (per SSID, alphabetical), then channels and
// power per access point, access points before the router, channel before power. Every item
// disconnects and starts unselected: the administrator ticks each one.
func PlanItems(roaming []PlannedItem, batches []Batch) []PlannedItem {
	items := append([]PlannedItem(nil), roaming...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].SSID < items[j].SSID })

	sorted := append([]Batch(nil), batches...)
	sort.SliceStable(sorted, func(i, j int) bool {
		ri, rj := roleOrder(sorted[i].Role), roleOrder(sorted[j].Role)
		if ri != rj {
			return ri < rj
		}
		if sorted[i].DeviceName != sorted[j].DeviceName {
			return sorted[i].DeviceName < sorted[j].DeviceName
		}
		return sorted[i].DeviceID < sorted[j].DeviceID
	})
	for _, b := range sorted {
		var channels, powers []RadioItem
		for _, change := range b.Items {
			switch {
			case strings.HasSuffix(change.Setting, ".channel"):
				channels = append(channels, change)
			case strings.HasSuffix(change.Setting, ".txpower"):
				powers = append(powers, change)
			}
		}
		notice := Notice([]string{b.DeviceName})
		if len(channels) > 0 {
			items = append(items, PlannedItem{Kind: "channel", DeviceID: b.DeviceID, Changes: channels, Notice: notice})
		}
		if len(powers) > 0 {
			items = append(items, PlannedItem{Kind: "power", DeviceID: b.DeviceID, Changes: powers, Notice: notice})
		}
	}
	return items
}

func roleOrder(role string) int {
	switch role {
	case "router":
		return 1
	case "access_point":
		return 0
	}
	return 2
}

func ItemTitle(kind, deviceName, ssid string) string {
	if deviceName == "" {
		deviceName = "an access point"
	}
	switch kind {
	case "roaming":
		return "Improve roaming for " + ssid
	case "channel":
		return "Change the channel on " + deviceName
	case "power":
		return "Lower the transmit power on " + deviceName
	}
	return "Change " + deviceName
}
