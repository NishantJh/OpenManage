package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

func TestSectionOpsFakeRouterEditRouteAndUndo(t *testing.T) {
	t.Parallel()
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
		case opUCIDelete.command:
			var p struct {
				Section string `json:"section"`
				Option  string `json:"option"`
			}
			_ = json.Unmarshal(stdin, &p)
			for i := range staged {
				if staged[i].ID == p.Section && p.Option != "" {
					delete(staged[i].Values, p.Option)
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

	// 3. Clearing the gateway removes it from the live section, and Undo puts it back.
	clearItems, status, msg := buildConfigBatchItemsWithSections(nil, final, []configBatchInput{{
		Op: "edit_section", Config: "network", Section: "cfg020001", SectionType: "route",
		Values: map[string]string{"gateway": ""},
	}})
	if status != 0 {
		t.Fatalf("clear build failed: %d %s", status, msg)
	}
	if got := stageSectionBatchItem(sess, "s1", &clearItems[0]); got != "" {
		t.Fatalf("clear stage failed: %s", got)
	}
	_ = sess.runWrite(opUCIApply, map[string]any{"ubus_rpc_session": "s1", "rollback": true})
	cleared, _ := readUCIConfigPackagesOnSession(sess, []string{"network"})
	if vmsg := verifySectionBatchItems(cleared, clearItems); vmsg != "" {
		t.Fatalf("clear verify failed: %s", vmsg)
	}
	if sec, _ := findUCISection(cleared["network"], "cfg020001"); sec.Values["gateway"] != nil {
		t.Fatalf("gateway was not cleared: %+v", sec.Values)
	}
	clearUndo, _, why := undoInputsWithSections(nil, cleared, clearItems)
	if why != "" {
		t.Fatalf("clear undo: %s", why)
	}
	clearUndoItems, status, msg := buildConfigBatchItemsWithSections(nil, cleared, clearUndo)
	if status != 0 {
		t.Fatalf("clear undo build: %d %s", status, msg)
	}
	for i := range clearUndoItems {
		if got := stageSectionBatchItem(sess, "s1", &clearUndoItems[i]); got != "" {
			t.Fatalf("clear undo stage: %s", got)
		}
	}
	_ = sess.runWrite(opUCIApply, map[string]any{"ubus_rpc_session": "s1", "rollback": true})
	back, _ := readUCIConfigPackagesOnSession(sess, []string{"network"})
	if vmsg := verifySectionBatchItems(back, clearUndoItems); vmsg != "" {
		t.Fatalf("clear undo verify: %s", vmsg)
	}
	if sec, _ := findUCISection(back["network"], "cfg020001"); sec.Values["gateway"] != "192.168.1.2" {
		t.Fatalf("clear undo did not restore the gateway: %+v", sec.Values)
	}
}

func TestEditSectionClearsOptionAndUndoRestoresIt(t *testing.T) {
	t.Parallel()
	live := map[string][]uciConfigSection{"firewall": {{
		ID: "cfg030001", Type: "redirect", Anonymous: true,
		Values: map[string]any{"name": "Camera", "proto": "tcp", "src": "wan", "src_dport": "554", "dest": "lan", "dest_ip": "192.168.1.60", "dest_port": "554"},
	}}}
	items, status, msg := buildConfigBatchItemsWithSections(nil, live, []configBatchInput{{
		Op: "edit_section", Config: "firewall", Section: "cfg030001", SectionType: "redirect",
		Values: map[string]string{"dest_port": ""},
	}})
	if status != 0 {
		t.Fatalf("build failed: %d %s", status, msg)
	}
	if _, kept := items[0].Values["dest_port"]; !kept || items[0].Values["dest_port"] != "" {
		t.Fatalf("clear was not kept as an empty value: %+v", items[0].Values)
	}
	if strings.Contains(items[0].NewValue, "dest_port") {
		t.Fatalf("merged preview still contains the cleared option: %s", items[0].NewValue)
	}
	undo, err := invertSectionBatchItem(items[0])
	if err != nil {
		t.Fatal(err)
	}
	if undo.Values["dest_port"] != "554" {
		t.Fatalf("undo does not restore the cleared option: %+v", undo.Values)
	}
}

func TestEditUndoRemovesOptionsItAdded(t *testing.T) {
	t.Parallel()
	item := configBatchItem{
		Op: "edit_section", Config: "network", Section: "cfg020001", SectionType: "route",
		Values:    map[string]string{"metric": "10", "disabled": "1"},
		OldValues: map[string]string{"target": "10.20.0.0/16"},
	}
	undo, err := invertSectionBatchItem(item)
	if err != nil {
		t.Fatal(err)
	}
	if undo.Values["disabled"] != "" {
		t.Fatalf("undo must remove the option the edit added: %+v", undo.Values)
	}
	if undo.Values["metric"] != "" {
		t.Fatalf("undo must remove the option the edit added: %+v", undo.Values)
	}
	if undo.Values["target"] != "10.20.0.0/16" {
		t.Fatalf("undo lost the prior value: %+v", undo.Values)
	}
}

func TestValidateEditAndDeleteOfSameSectionIsRefused(t *testing.T) {
	t.Parallel()
	req := configBatchRequest{BaseVersions: map[string]string{"network": "1"}, Changes: []configBatchInput{
		{Op: "edit_section", Config: "network", Section: "cfg020001", SectionType: "route", Values: map[string]string{"metric": "5"}},
		{Op: "delete_section", Config: "network", Section: "cfg020001", SectionType: "route"},
	}}
	ok, msg := validateConfigBatchLimits(req, configBatchMaxItems, configBatchMaxGroups)
	if ok {
		t.Fatal("edit plus delete of the same section must be refused")
	}
	if !strings.Contains(msg, "same section twice") {
		t.Fatalf("message = %q", msg)
	}
}

func TestValidateEditSectionRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   configBatchInput
		want string
	}{
		{"malformed reference", configBatchInput{Op: "edit_section", Config: "network", Section: "@route[x]", SectionType: "route", Values: map[string]string{"gateway": "192.168.1.2"}}, "section ID"},
		{"no values", configBatchInput{Op: "edit_section", Config: "network", Section: "cfg010001", SectionType: "route"}, "at least one option"},
		{"unknown type", configBatchInput{Op: "edit_section", Config: "network", Section: "cfg010001", SectionType: "switch", Values: map[string]string{"ipaddr": "192.168.1.2"}}, "cannot be edited"},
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

// Switching a network from static to DHCP drops the address, gateway and DNS instead of refusing
// the edit (LuCI does the same), and the dropped options are removed on the device.
func TestEditSectionStaticToDHCPDropsStaticOptions(t *testing.T) {
	t.Parallel()
	live := map[string][]uciConfigSection{"network": {{ID: "lan", Type: "interface", Values: map[string]any{
		"proto": "static", "ipaddr": "192.168.1.3", "netmask": "255.255.255.0", "gateway": "192.168.1.1", "dns": []string{"192.168.1.1"}, "device": "br-lan",
	}}}}
	it, status, msg := buildSectionBatchItem(live, configBatchInput{Op: "edit_section", Config: "network", Section: "lan", SectionType: "interface",
		Values: map[string]string{"proto": "dhcp"}})
	if status != 0 || msg != "" {
		t.Fatalf("edit refused: %d %s", status, msg)
	}
	for _, k := range []string{"gateway", "ipaddr", "netmask", "dns"} {
		if v, ok := it.Values[k]; !ok || v != "" {
			t.Errorf("%s should be removed, values=%v", k, it.Values)
		}
	}
	if it.Values["proto"] != "dhcp" {
		t.Errorf("proto not set: %v", it.Values)
	}
}

func TestEmptyValueMeansRemoveForRemovableField(t *testing.T) {
	t.Parallel()
	changes := []configBatchInput{
		{Setting: "network.lan.gateway", Value: ""},
		{Setting: "network.lan.ipaddr", Value: ""},
		{Setting: "network.lan.dns", Value: "9.9.9.9"},
	}
	emptyValueMeansRemove(changes)
	if !changes[0].Remove {
		t.Error("empty gateway should become a removal")
	}
	if changes[1].Remove || changes[2].Remove {
		t.Error("only removable fields with an empty value become removals")
	}
}
