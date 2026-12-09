package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

func TestValidateSectionBatchInputsAndRefusals(t *testing.T) {
	t.Parallel()
	versions := map[string]string{"firewall": "v1"}
	badCases := []struct {
		name string
		in   configBatchInput
		want string
	}{
		{"malformed target", configBatchInput{Op: "delete_section", Config: "firewall", Section: "@rule[one]"}, "section ID"},
		{"malformed order", configBatchInput{Op: "reorder", Config: "firewall", SectionType: "rule", Order: []string{"@rule[0]", "@rule"}}, "section IDs"},
		{"positional add", configBatchInput{Op: "add_section", Config: "firewall", SectionType: "rule", Section: "@rule[0]", Values: map[string]string{"name": "x"}}, "section ID"},
		{"owner host add", configBatchInput{Op: "add_section", Config: "dhcp", SectionType: "host", Values: map[string]string{"name": "x"}}, "cannot be added"},
		{"wireless add", configBatchInput{Op: "add_section", Config: "wireless", SectionType: "wifi-iface", Values: map[string]string{"ssid": "x"}}, "cannot be added"},
		{"secret option", configBatchInput{Op: "add_section", Config: "firewall", SectionType: "rule", Values: map[string]string{"secret_token": "abc"}}, "sealed secret path"},
		{"radius option", configBatchInput{Op: "add_section", Config: "firewall", SectionType: "rule", Values: map[string]string{"auth_server": "10.0.0.2"}}, "RADIUS"},
		{"newline injection", configBatchInput{Op: "add_section", Config: "firewall", SectionType: "rule", Values: map[string]string{"name": "ok\nrm -rf /"}}, "newlines"},
		{"duplicate reorder", configBatchInput{Op: "reorder", Config: "firewall", SectionType: "rule", Order: []string{"cfg01", "cfg01"}}, "must not repeat"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			_, msg := validateConfigBatch(configBatchRequest{BaseVersions: versions, Changes: []configBatchInput{tc.in}})
			if !strings.Contains(msg, tc.want) {
				t.Fatalf("got %q, want substring %q", msg, tc.want)
			}
		})
	}
}

func TestSectionBatchMiddleDeleteAndInverse(t *testing.T) {
	t.Parallel()
	live := map[string][]uciConfigSection{
		"firewall": {
			{ID: "cfg111111", Type: "rule", Anonymous: true, Index: 0, Values: map[string]any{"name": "first", "proto": "tcp"}},
			{ID: "cfg222222", Type: "rule", Anonymous: true, Index: 1, Values: map[string]any{"name": "middle", "proto": "udp", "dest_port": "5353"}},
			{ID: "cfg333333", Type: "rule", Anonymous: true, Index: 2, Values: map[string]any{"name": "third", "proto": "icmp"}},
		},
	}

	// Stale/missing ID refused cleanly with 409.
	if _, status, _ := buildConfigBatchItemsWithSections(nil, live, []configBatchInput{
		{Op: "delete_section", Config: "firewall", Section: "cfg999999"},
	}); status != http.StatusConflict {
		t.Fatalf("missing section status = %d, want 409", status)
	}

	// Plan deleting middle rule of 3 anonymous rules + add, then invert both.
	addIn := configBatchInput{
		Op: "add_section", Config: "firewall", SectionType: "rule",
		Values: map[string]string{"name": "Allow-HTTP", "proto": "tcp", "dest_port": "80"},
	}
	delIn := configBatchInput{Op: "delete_section", Config: "firewall", Section: "cfg222222"}
	items, status, msg := buildConfigBatchItemsWithSections(nil, live, []configBatchInput{addIn, delIn})
	if status != 0 {
		t.Fatalf("buildConfigBatchItemsWithSections failed: %d %s", status, msg)
	}
	items[0].CreatedSection = "cfg444444"
	if !batchItemsRestorable(items) {
		t.Fatal("expected section-op batch items to be restorable")
	}

	// Simulate post-apply state for undoInputsWithSections.
	postLive := map[string][]uciConfigSection{
		"firewall": {
			{ID: "cfg111111", Type: "rule", Anonymous: true, Index: 0, Values: map[string]any{"name": "first", "proto": "tcp"}},
			{ID: "cfg333333", Type: "rule", Anonymous: true, Index: 1, Values: map[string]any{"name": "third", "proto": "icmp"}},
			{ID: "cfg444444", Type: "rule", Anonymous: true, Index: 2, Values: map[string]any{"name": "Allow-HTTP", "proto": "tcp", "dest_port": "80"}},
		},
	}
	undoIn, _, why := undoInputsWithSections(nil, postLive, items)
	if why != "" || len(undoIn) != 2 {
		t.Fatalf("undoInputsWithSections = (%+v, %q)", undoIn, why)
	}
	if undoIn[0].Op != "add_section" || undoIn[0].Section != "" || undoIn[0].Values["name"] != "middle" || undoIn[0].Values["dest_port"] != "5353" {
		t.Fatalf("unexpected undo[0] (delete inverse): %+v", undoIn[0])
	}
	if undoIn[1].Op != "delete_section" || undoIn[1].Section != "cfg444444" {
		t.Fatalf("unexpected undo[1] (add inverse): %+v", undoIn[1])
	}

	// Plan reorder independently and verify its inverse restores the exact prior order.
	ordIn := configBatchInput{
		Op: "reorder", Config: "firewall", SectionType: "rule",
		Order: []string{"cfg333333", "cfg111111", "cfg222222"},
	}
	ordItems, status, msg := buildConfigBatchItemsWithSections(nil, live, []configBatchInput{ordIn})
	if status != 0 || !batchItemsRestorable(ordItems) {
		t.Fatalf("reorder plan failed: %d %s", status, msg)
	}
	reorderedLive := map[string][]uciConfigSection{
		"firewall": {live["firewall"][2], live["firewall"][0], live["firewall"][1]},
	}
	ordUndo, _, why := undoInputsWithSections(nil, reorderedLive, ordItems)
	if why != "" || len(ordUndo) != 1 || ordUndo[0].Op != "reorder" || !slices.Equal(ordUndo[0].Order, []string{"cfg111111", "cfg222222", "cfg333333"}) {
		t.Fatalf("reorder undo = (%+v, %q)", ordUndo, why)
	}
}

func TestSectionOpsFakeRouterAddMiddleDeleteAndUndo(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	nextSeq := 4
	secs := []uciConfigSection{
		{ID: "cfg010001", Type: "rule", Anonymous: true, Index: 0, Values: map[string]any{"name": "rule-a", "proto": "tcp"}},
		{ID: "cfg010002", Type: "rule", Anonymous: true, Index: 1, Values: map[string]any{"name": "rule-b", "proto": "udp"}},
		{ID: "cfg010003", Type: "rule", Anonymous: true, Index: 2, Values: map[string]any{"name": "rule-c", "proto": "icmp"}},
	}
	staged := append([]uciConfigSection(nil), secs...)

	open := startFakeSSH(t, func(cmd string, stdin []byte) (string, uint32) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case cmd == opUCIGetConfig.command:
			vals := map[string]map[string]any{}
			for i, s := range secs {
				m := map[string]any{".type": s.Type, ".anonymous": s.Anonymous, ".name": s.ID, ".index": i}
				for k, v := range s.Values {
					m[k] = v
				}
				vals[s.ID] = m
			}
			out, _ := json.Marshal(map[string]any{"values": vals})
			return string(out), 0
		case cmd == opUCIAdd.command:
			var p struct {
				Type   string         `json:"type"`
				Name   string         `json:"name"`
				Values map[string]any `json:"values"`
			}
			_ = json.Unmarshal(stdin, &p)
			id := p.Name
			anon := false
			if id == "" {
				id = "cfg01000" + string(rune('0'+nextSeq))
				nextSeq++
				anon = true
			}
			staged = append(staged, uciConfigSection{ID: id, Type: p.Type, Anonymous: anon, Index: len(staged), Values: p.Values})
			return `{"section":"` + id + `"}`, 0
		case cmd == opUCIDelete.command:
			var p struct {
				Section string `json:"section"`
			}
			_ = json.Unmarshal(stdin, &p)
			out := staged[:0]
			for _, s := range staged {
				if s.ID != p.Section {
					out = append(out, s)
				}
			}
			staged = out
			return "{}", 0
		case cmd == opUCIOrder.command:
			var p struct {
				Sections []string `json:"sections"`
			}
			_ = json.Unmarshal(stdin, &p)
			pos := map[string]int{}
			for i, id := range p.Sections {
				pos[id] = i
			}
			sort.SliceStable(staged, func(i, j int) bool {
				pi, ok1 := pos[staged[i].ID]
				pj, ok2 := pos[staged[j].ID]
				if ok1 && ok2 {
					return pi < pj
				}
				return ok1
			})
			return "{}", 0
		case cmd == opUCIApply.command:
			secs = append([]uciConfigSection(nil), staged...)
			return "{}", 0
		case cmd == opUCIEnsureConfig.command:
			return "", 0
		case cmd == opSessionCreate.command, cmd == opSessionGrant.command, cmd == opUCIConfirm.command, cmd == opSessionDestroy.command:
			return `{"ubus_rpc_session":"s1"}`, 0
		default:
			return "", 127
		}
	})

	sess, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	// 1. Add a new anonymous firewall rule AND delete the middle of the 3 existing rules.
	live, err := readUCIConfigPackagesOnSession(sess, []string{"firewall"})
	if err != nil {
		t.Fatal(err)
	}
	items, status, msg := buildConfigBatchItemsWithSections(nil, live, []configBatchInput{
		{Op: "add_section", Config: "firewall", SectionType: "rule", Values: map[string]string{"name": "Allow-Test", "target": "ACCEPT"}},
		{Op: "delete_section", Config: "firewall", Section: "cfg010002"},
	})
	if status != 0 {
		t.Fatalf("build failed: %d %s", status, msg)
	}
	for i := range items {
		if m := stageSectionBatchItem(sess, "s1", &items[i]); m != "" {
			t.Fatalf("stage failed: %s", m)
		}
	}
	if res := sess.runWrite(opUCIApply, map[string]any{"ubus_rpc_session": "s1", "rollback": true}); res.Status != "ok" {
		t.Fatalf("apply failed: %+v", res)
	}
	after, err := readUCIConfigPackagesOnSession(sess, []string{"firewall"})
	if err != nil {
		t.Fatal(err)
	}
	if vmsg := verifySectionBatchItems(after, items); vmsg != "" {
		t.Fatalf("verify failed: %s", vmsg)
	}
	if gotIDs := sectionIDsForType(after["firewall"], "rule"); slices.Contains(gotIDs, "cfg010002") || !slices.Contains(gotIDs, "cfg010001") || !slices.Contains(gotIDs, "cfg010003") || !slices.Contains(gotIDs, items[0].CreatedSection) {
		t.Fatalf("wrong sections remained after middle delete + add: %v", gotIDs)
	}

	// 2. Undo both operations via undoInputsWithSections and verify restoration.
	undoInputs, _, why := undoInputsWithSections(nil, after, items)
	if why != "" {
		t.Fatalf("undoInputsWithSections: %s", why)
	}
	undoItems, status, msg := buildConfigBatchItemsWithSections(nil, after, undoInputs)
	if status != 0 {
		t.Fatalf("undo build failed: %d %s", status, msg)
	}
	for i := range undoItems {
		if m := stageSectionBatchItem(sess, "s1", &undoItems[i]); m != "" {
			t.Fatalf("undo stage failed: %s", m)
		}
	}
	_ = sess.runWrite(opUCIApply, map[string]any{"ubus_rpc_session": "s1", "rollback": true})
	final, err := readUCIConfigPackagesOnSession(sess, []string{"firewall"})
	if err != nil {
		t.Fatal(err)
	}
	if vmsg := verifySectionBatchItems(final, undoItems); vmsg != "" {
		t.Fatalf("undo verify failed: %s", vmsg)
	}
	if len(final["firewall"]) != 3 || slices.Contains(sectionIDsForType(final["firewall"], "rule"), items[0].CreatedSection) {
		t.Fatalf("expected 3 rules restored and %s removed, got %+v", items[0].CreatedSection, final["firewall"])
	}
}
