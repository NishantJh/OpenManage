package optimize

import (
	"strings"
	"testing"
)

func optStr(s string) *string { return &s }

func optEntry(device, name string, options ...string) RoamingEntry {
	e := RoamingEntry{DeviceName: name, Status: EntryReady}
	for _, option := range options {
		e.Sections = append(e.Sections, RoamingSection{Section: "default_radio0",
			Changes: []RoamingChange{{Option: option, After: optStr("1")}}})
	}
	return e
}

func TestNotice(t *testing.T) {
	cases := []struct {
		names []string
		want  string
	}{
		{nil, "Phones and laptops drop Wi-Fi for about 20 seconds, then reconnect."},
		{[]string{"Hall AP"}, "Phones and laptops on Hall AP drop Wi-Fi for about 20 seconds, then reconnect."},
		{[]string{"Hall AP", "Bedroom AP"}, "Phones and laptops on Hall AP and Bedroom AP drop Wi-Fi for about 20 seconds each, then reconnect."},
		{[]string{"C", "A", "B"}, "Phones and laptops on C, A and B drop Wi-Fi for about 20 seconds each, then reconnect."},
		{[]string{"A", "B", "C", "D"}, "Phones and laptops on A, B, C and 1 more drop Wi-Fi for about 20 seconds each, then reconnect."},
		{[]string{"Hall AP", " Hall AP "}, "Phones and laptops on Hall AP drop Wi-Fi for about 20 seconds, then reconnect."},
	}
	for _, c := range cases {
		if got := Notice(c.names); got != c.want {
			t.Fatalf("Notice(%v) = %q, want %q", c.names, got, c.want)
		}
	}
}

func TestRoamingChangesLabelsAndAllowlist(t *testing.T) {
	entry := optEntry("ap-a", "Living room AP", "ieee80211r", "key")
	entry.Sections[0].Band = "5g"
	entry.Sections[1].Band = "5g" // a future passphrase option must never be copied
	changes, names := RoamingChanges([]RoamingEntry{entry})
	if len(changes) != 1 || len(names) != 1 {
		t.Fatalf("changes = %+v, names = %v", changes, names)
	}
	if changes[0].Setting != "ieee80211r" || changes[0].Label != "Living room AP · 5 GHz · Fast roaming (802.11r)" {
		t.Fatalf("change = %+v", changes[0])
	}
	for _, change := range changes {
		if strings.Contains(strings.ToLower(change.Setting+change.Label), "key") {
			t.Fatalf("a disallowed option leaked: %+v", change)
		}
	}
}

func TestRoamingOutcome(t *testing.T) {
	ready := optEntry("ap-a", "Living room AP", "ieee80211r")
	prepared := RoamingRun{ID: 7, SSID: "Home", Status: "previewed", Entries: []RoamingEntry{ready}}
	item, skipped, note := RoamingOutcome(prepared)
	if item == nil || item.SSID != "Home" || item.RoamingRunID == nil || *item.RoamingRunID != 7 || len(skipped) != 0 || note != "" {
		t.Fatalf("ready outcome = %+v, %+v, %q", item, skipped, note)
	}

	unreadable := RoamingRun{ID: 8, SSID: "Home", Status: "previewed", Entries: []RoamingEntry{
		ready, {DeviceName: "Upstairs AP", Status: EntryUnreadable},
	}}
	item, skipped, note = RoamingOutcome(unreadable)
	if item != nil || len(skipped) != 1 || skipped[0].DeviceName != "Upstairs AP" || note == "" {
		t.Fatalf("unreadable outcome = %+v, %+v, %q", item, skipped, note)
	}

	withSkip := RoamingRun{ID: 9, SSID: "Home", Status: "previewed", Entries: []RoamingEntry{
		ready, {DeviceName: "Upstairs AP", Status: EntrySkipped, Reason: "It has no fast-roaming support."},
	}}
	item, skipped, note = RoamingOutcome(withSkip)
	if item == nil || len(skipped) != 1 || skipped[0].Reason != "It has no fast-roaming support." || note != "" {
		t.Fatalf("skipped outcome = %+v, %+v, %q", item, skipped, note)
	}

	empty := RoamingRun{ID: 10, SSID: "Home", Status: "nothing_to_do", Entries: []RoamingEntry{ready}}
	if item, _, note = RoamingOutcome(empty); item != nil || note != "" {
		t.Fatalf("nothing_to_do outcome = %+v, %q", item, note)
	}
}

func TestPlanItemsOrder(t *testing.T) {
	home, _, _ := RoamingOutcome(RoamingRun{ID: 7, SSID: "Home", Status: "previewed", Entries: []RoamingEntry{
		optEntry("ap-b", "Upstairs AP", "ieee80211r", "ieee80211k"),
		optEntry("ap-a", "Living room AP", "ieee80211r"),
	}})
	guest, _, _ := RoamingOutcome(RoamingRun{ID: 8, SSID: "Guest", Status: "previewed", Entries: []RoamingEntry{
		optEntry("ap-a", "Living room AP", "ieee80211r"),
	}})
	batches := []Batch{
		{DeviceID: "router", DeviceName: "Main router", Role: "router", Items: []RadioItem{
			{Setting: "wireless.radio0.channel", Label: "Channel (2.4 GHz)", OldValue: "6", NewValue: "11"},
		}},
		{DeviceID: "ap-b", DeviceName: "Upstairs AP", Role: "access_point", Items: []RadioItem{
			{Setting: "wireless.radio0.channel", Label: "Channel (5 GHz)", OldValue: "36", NewValue: "44"},
			{Setting: "wireless.radio0.txpower", Label: "Transmit power (5 GHz)", OldValue: "20", NewValue: "17"},
		}},
		{DeviceID: "ap-a", DeviceName: "Living room AP", Role: "access_point", Items: []RadioItem{
			{Setting: "wireless.radio1.txpower", Label: "Transmit power (2.4 GHz)", OldValue: "18", NewValue: "15"},
		}},
	}
	items := PlanItems([]PlannedItem{*home, *guest}, batches)
	want := []struct {
		kind, device, ssid string
		changes            int
	}{
		{"roaming", "", "Guest", 1},
		{"roaming", "", "Home", 3},
		{"power", "ap-a", "", 1},
		{"channel", "ap-b", "", 1},
		{"power", "ap-b", "", 1},
		{"channel", "router", "", 1},
	}
	if len(items) != len(want) {
		t.Fatalf("items = %d, want %d: %+v", len(items), len(want), items)
	}
	for i, w := range want {
		if items[i].Kind != w.kind || items[i].DeviceID != w.device || items[i].SSID != w.ssid || len(items[i].Changes) != w.changes {
			t.Fatalf("item %d = %+v, want %+v", i, items[i], w)
		}
	}
	if items[0].Notice != "Phones and laptops on Living room AP drop Wi-Fi for about 20 seconds, then reconnect." {
		t.Fatalf("Guest notice = %q", items[0].Notice)
	}
	if items[1].Notice != "Phones and laptops on Upstairs AP and Living room AP drop Wi-Fi for about 20 seconds each, then reconnect." {
		t.Fatalf("Home notice = %q", items[1].Notice)
	}
}

func TestItemTitle(t *testing.T) {
	if got := ItemTitle("roaming", "", "Home"); got != "Improve roaming for Home" {
		t.Fatalf("roaming title = %q", got)
	}
	if got := ItemTitle("channel", "Hall AP", ""); got != "Change the channel on Hall AP" {
		t.Fatalf("channel title = %q", got)
	}
	if got := ItemTitle("power", "", ""); got != "Lower the transmit power on an access point" {
		t.Fatalf("power title = %q", got)
	}
}
