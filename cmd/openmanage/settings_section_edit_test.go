package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

func TestSectionOpsFakeRouterEditRouteAndUndo(t *testing.T) {
	var mu sync.Mutex
	secs := []uciConfigSection{
		{ID: "cfg020001", Type: "route", Anonymous: true, Index: 0, Values: map[string]any{"interface": "lan", "target": "10.20.0.0/16", "gateway": "192.168.1.2"}},
		{ID: "cfg020002", Type: "route", Anonymous: true, Index: 1, Values: map[string]any{"interface": "lan", "target": "10.30.0.0/16", "gateway": "192.168.1.3"}},
	}
	staged := append([]uciConfigSection(nil), secs...)

	open := startFakeSSH(t, func(cmd string, stdin []byte) (string, uint32) {
		mu.Lock()
		defer mu.Unlock()
		switch cmd {
		case opUCIGetConfig.command:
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
		case opUCISet.command:
			var p struct {
				Section string         `json:"section"`
				Values  map[string]any `json:"values"`
			}
			_ = json.Unmarshal(stdin, &p)
			for i := range staged {
				if staged[i].ID != p.Section {
					continue
				}
				for k, v := range p.Values {
					staged[i].Values[k] = v
				}
			}
			return "{}", 0
		case opUCIApply.command:
			secs = append([]uciConfigSection(nil), staged...)
			return "{}", 0
		case opSessionCreate.command, opSessionGrant.command, opUCIConfirm.command, opSessionDestroy.command:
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

	live, err := readUCIConfigPackagesOnSession(sess, []string{"network"})
	if err != nil {
		t.Fatal(err)
	}
	items, status, msg := buildConfigBatchItemsWithSections(nil, live, []configBatchInput{{
		Op: "edit_section", Config: "network", Section: "cfg020001", SectionType: "route",
		Values: map[string]string{"gateway": "192.168.1.254", "metric": "10"},
	}})
	if status != 0 {
		t.Fatalf("build failed: %d %s", status, msg)
	}
	if len(items) != 1 || items[0].Op != "edit_section" || items[0].OldValues["gateway"] != "192.168.1.2" {
		t.Fatalf("edit item = %+v", items)
	}
	if got := stageSectionBatchItem(sess, "s1", &items[0]); got != "" {
		t.Fatalf("stage failed: %s", got)
	}
	if res := sess.runWrite(opUCIApply, map[string]any{"ubus_rpc_session": "s1", "rollback": true}); res.Status != "ok" {
		t.Fatalf("apply failed: %+v", res)
	}
	after, err := readUCIConfigPackagesOnSession(sess, []string{"network"})
	if err != nil {
		t.Fatal(err)
	}
	if vmsg := verifySectionBatchItems(after, items); vmsg != "" {
		t.Fatalf("verify failed: %s", vmsg)
	}
	edited, _ := findUCISection(after["network"], "cfg020001")
	if edited.Values["gateway"] != "192.168.1.254" || edited.Values["metric"] != "10" || edited.Values["target"] != "10.20.0.0/16" {
		t.Fatalf("edited route = %+v", edited.Values)
	}

	undoInputs, _, why := undoInputsWithSections(nil, after, items)
	if why != "" {
		t.Fatalf("undoInputsWithSections: %s", why)
	}
	if len(undoInputs) != 1 || undoInputs[0].Op != "edit_section" || undoInputs[0].Values["gateway"] != "192.168.1.2" {
		t.Fatalf("undo input = %+v", undoInputs)
	}
	undoItems, status, msg := buildConfigBatchItemsWithSections(nil, after, undoInputs)
	if status != 0 {
		t.Fatalf("undo build failed: %d %s", status, msg)
	}
	for i := range undoItems {
		if got := stageSectionBatchItem(sess, "s1", &undoItems[i]); got != "" {
			t.Fatalf("undo stage failed: %s", got)
		}
	}
	if res := sess.runWrite(opUCIApply, map[string]any{"ubus_rpc_session": "s1", "rollback": true}); res.Status != "ok" {
		t.Fatalf("undo apply failed: %+v", res)
	}
	final, err := readUCIConfigPackagesOnSession(sess, []string{"network"})
	if err != nil {
		t.Fatal(err)
	}
	if vmsg := verifySectionBatchItems(final, undoItems); vmsg != "" {
		t.Fatalf("undo verify failed: %s", vmsg)
	}
	restored, _ := findUCISection(final["network"], "cfg020001")
	if restored.Values["gateway"] != "192.168.1.2" {
		t.Fatalf("restored gateway = %v", restored.Values["gateway"])
	}
}

func TestValidateEditSectionRefusals(t *testing.T) {
	cases := []struct {
		name string
		in   configBatchInput
		want string
	}{
		{"positional ID", configBatchInput{Op: "edit_section", Config: "network", Section: "@route[0]", SectionType: "route", Values: map[string]string{"gateway": "192.168.1.2"}}, "real section ID"},
		{"no values", configBatchInput{Op: "edit_section", Config: "network", Section: "cfg010001", SectionType: "route"}, "at least one option"},
		{"unknown type", configBatchInput{Op: "edit_section", Config: "network", Section: "cfg010001", SectionType: "interface", Values: map[string]string{"ipaddr": "192.168.1.2"}}, "cannot be edited"},
		{"secret option", configBatchInput{Op: "edit_section", Config: "network", Section: "cfg010001", SectionType: "route", Values: map[string]string{"secret_key": "x"}}, "sealed secret path"},
		{"newline", configBatchInput{Op: "edit_section", Config: "network", Section: "cfg010001", SectionType: "route", Values: map[string]string{"gateway": "192.168.1.2\nrm -rf /"}}, "newlines"},
		{"bad gateway", configBatchInput{Op: "edit_section", Config: "network", Section: "cfg010001", SectionType: "route", Values: map[string]string{"interface": "lan", "target": "10.0.0.0/8", "gateway": "not-an-ip"}}, "IPv4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := validateSectionOpInput(tc.in)
			if !strings.Contains(strings.ToLower(got), strings.ToLower(tc.want)) {
				t.Fatalf("refusal = %q, want it to mention %q", got, tc.want)
			}
		})
	}
}
