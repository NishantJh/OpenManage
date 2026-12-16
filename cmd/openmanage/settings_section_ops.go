package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// Helper logic for L3 batch section operations (add_section, delete_section, reorder)
// addressed strictly by real UCI section IDs (cfgXXXXXX or named section IDs).

type uciConfigSection struct {
	ID        string
	Type      string
	Anonymous bool
	Index     int
	Values    map[string]any
}

var sectionOpAllowedTypes = map[string]bool{
	"firewall/rule":       true,
	"firewall/zone":       true,
	"firewall/redirect":   true,
	"firewall/nat":        true,
	"firewall/ipset":      true,
	"firewall/forwarding": true,
	"network/route":       true,
	"network/route6":      true,
	"network/rule":        true,
	"network/rule6":       true,
	"network/interface":   true,
	"network/device":      true,
	"dhcp/domain":         true,
	"dhcp/cname":          true,
	"dhcp/srvhost":        true,
	"dhcp/mxhost":         true,
	"dhcp/hostrecord":     true,
	"sqm/queue":           true,
	"system/led":          true,
	"fstab/mount":         true,
	"ddns/service":        true,
	"mwan3/interface":     true,
	"mwan3/member":        true,
	"mwan3/policy":        true,
	"mwan3/rule":          true,
}

// sectionTypeAllowed adds the WireGuard peer types (wireguard_wg0 and so on) to the list.
func sectionTypeAllowed(config, secType string) bool {
	if config == "network" && settingscatalog.IsWireGuardPeerType(secType) {
		return true
	}
	return sectionOpAllowedTypes[config+"/"+secType]
}

func isSectionOpKind(op string) bool {
	return op == "add_section" || op == "delete_section" || op == "edit_section" || op == "reorder"
}

func isSectionOpInput(ch configBatchInput) bool {
	return isSectionOpKind(ch.Op)
}

func isSectionOpItem(it configBatchItem) bool {
	return isSectionOpKind(it.Op)
}

func batchItemsHaveSectionOps(items []configBatchItem) bool {
	for _, it := range items {
		if isSectionOpItem(it) {
			return true
		}
	}
	return false
}

func validRealSectionID(s string) bool {
	return s != "" && !strings.HasPrefix(s, "@") && uciSectionIDPattern.MatchString(s)
}

// sectionRefPattern matches a positional section reference such as @redirect[0]. `uci export`
// names an anonymous section this way, so the stored settings carry no real cfgXXXXXX ID for
// it. The server turns the reference into the real ID from the live read of the package
// (resolveSectionRef) before it plans anything.
var sectionRefPattern = regexp.MustCompile(`^@([A-Za-z0-9_-]{1,64})\[([0-9]{1,4})\]$`)

func validSectionRef(s string) bool {
	return validRealSectionID(s) || sectionRefPattern.MatchString(s)
}

// resolveSectionRef maps a positional @type[n] reference to the real section ID using the live
// sections of the package. UCI counts every section of the type, named ones included, in
// package order. A real ID passes through unchanged.
func resolveSectionRef(secs []uciConfigSection, ref string) (string, bool) {
	m := sectionRefPattern.FindStringSubmatch(ref)
	if m == nil {
		return ref, validRealSectionID(ref)
	}
	want, err := strconv.Atoi(m[2])
	if err != nil {
		return "", false
	}
	n := 0
	for _, s := range secs {
		if s.Type != m[1] {
			continue
		}
		if n == want {
			return s.ID, true
		}
		n++
	}
	return "", false
}

// resolveSectionRefs rewrites the positional references of one section operation in place.
func resolveSectionRefs(secs []uciConfigSection, ch *configBatchInput) string {
	if ch.Section != "" && ch.Op != "add_section" {
		id, ok := resolveSectionRef(secs, ch.Section)
		if !ok {
			return "the selected section no longer exists on this device; refresh and try again"
		}
		ch.Section = id
	}
	if len(ch.Order) > 0 {
		order := make([]string, len(ch.Order))
		for i, ref := range ch.Order {
			id, ok := resolveSectionRef(secs, ref)
			if !ok {
				return "one or more sections no longer exist on this device; refresh and try again"
			}
			order[i] = id
		}
		ch.Order = order
	}
	return ""
}

func sectionOpPackagesFromInputs(changes []configBatchInput) []string {
	seen := map[string]bool{}
	var pkgs []string
	for _, ch := range changes {
		if isSectionOpInput(ch) && ch.Config != "" && !seen[ch.Config] {
			seen[ch.Config] = true
			pkgs = append(pkgs, ch.Config)
		}
	}
	sort.Strings(pkgs)
	return pkgs
}

func sectionOpPackagesFromItems(items []configBatchItem) []string {
	seen := map[string]bool{}
	var pkgs []string
	for _, it := range items {
		if isSectionOpItem(it) && it.Config != "" && !seen[it.Config] {
			seen[it.Config] = true
			pkgs = append(pkgs, it.Config)
		}
	}
	sort.Strings(pkgs)
	return pkgs
}

// validateSectionValuesInput applies the shared typed-value rules to every option a
// section operation would write, whether the section is new or edited.
func validateSectionValuesInput(values map[string]string) string {
	for k, v := range values {
		if !uciSectionPattern.MatchString(k) {
			return "invalid option name in section"
		}
		if ucicfg.SecretOptionName(k) || ucicfg.HasURLCredentials(v) {
			return "secret options must use the sealed secret path"
		}
		if k == "auth_server" || k == "acct_server" || k == "auth_port" || k == "acct_port" || k == "nasid" {
			return "RADIUS options remain disabled"
		}
		if isListSectionOption(k) { // a bridge's port list is one entry per line when read back
			v = strings.ReplaceAll(v, "\n", " ")
		}
		if strings.ContainsAny(v, "\r\n\x00") {
			return "option values cannot contain newlines or control characters"
		}
	}
	return ""
}

func validateSectionOpInput(ch configBatchInput) string {
	if ch.Remove || ch.Value != "" {
		return "section operations cannot set Setting/Remove/Value fields directly"
	}
	if !uciSectionPattern.MatchString(ch.Config) {
		return "invalid UCI package name for section operation"
	}
	if strings.HasPrefix(ch.Section, "@") && (ch.Op == "add_section" || !sectionRefPattern.MatchString(ch.Section)) {
		return "section operations require a section ID (such as cfg0a1b2c) or a reference such as @redirect[0]"
	}
	switch ch.Op {
	case "add_section":
		if ch.Section != "" && !validRealSectionID(ch.Section) {
			return "invalid section ID"
		}
		if !sectionTypeAllowed(ch.Config, ch.SectionType) {
			return "this UCI section type cannot be added through batch section operations"
		}
		if msg := validateSectionValuesInput(ch.Values); msg != "" {
			return msg
		}
		if sec, ok := settingscatalog.LookupSection(ch.Config, ch.SectionType); ok {
			if msg := settingscatalog.ValidateSectionValues(sec, ch.Values); msg != "" {
				return msg
			}
		}
		return ""
	case "edit_section":
		if !validSectionRef(ch.Section) {
			return "edit_section requires a valid section ID"
		}
		if !sectionTypeAllowed(ch.Config, ch.SectionType) {
			return "this UCI section type cannot be edited through batch section operations"
		}
		if len(ch.Values) == 0 {
			return "edit_section requires at least one option value"
		}
		if msg := validateSectionValuesInput(ch.Values); msg != "" {
			return msg
		}
		// An empty value means "remove this option"; the merged section is validated when
		// it is built, against the live values, so a partial edit may omit required options.
		if sec, ok := settingscatalog.LookupSection(ch.Config, ch.SectionType); ok {
			if msg := settingscatalog.ValidateSectionOptionValues(sec, ch.Values); msg != "" {
				return msg
			}
		}
		return ""
	case "delete_section":
		if !validSectionRef(ch.Section) {
			return "delete_section requires a valid section ID"
		}
		if ch.SectionType != "" && !sectionTypeAllowed(ch.Config, ch.SectionType) {
			return "this UCI section type cannot be deleted through batch section operations"
		}
		return ""
	case "reorder":
		if !sectionTypeAllowed(ch.Config, ch.SectionType) {
			return "this UCI section type cannot be reordered through batch section operations"
		}
		if len(ch.Order) < 2 {
			return "reorder requires at least two section IDs"
		}
		seen := map[string]bool{}
		for _, id := range ch.Order {
			if !validSectionRef(id) {
				return "reorder requires valid section IDs"
			}
			if seen[id] {
				return "reorder section IDs must not repeat"
			}
			seen[id] = true
		}
		return ""
	default:
		return "unsupported batch operation"
	}
}

func parseUCIGetConfigOutput(output string) ([]uciConfigSection, error) {
	var doc struct {
		Values map[string]map[string]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal([]byte(output), &doc); err != nil {
		return nil, fmt.Errorf("unreadable uci get response")
	}
	out := make([]uciConfigSection, 0, len(doc.Values))
	for id, raw := range doc.Values {
		if !uciSectionIDPattern.MatchString(id) {
			continue
		}
		sec := uciConfigSection{ID: id, Values: map[string]any{}}
		var anon bool
		if json.Unmarshal(raw[".anonymous"], &anon) == nil {
			sec.Anonymous = anon
		}
		var typ string
		if json.Unmarshal(raw[".type"], &typ) == nil {
			sec.Type = typ
		}
		var idx int
		if json.Unmarshal(raw[".index"], &idx) == nil {
			sec.Index = idx
		}
		for k, v := range raw {
			if strings.HasPrefix(k, ".") {
				continue
			}
			var s string
			if json.Unmarshal(v, &s) == nil {
				sec.Values[k] = s
				continue
			}
			var list []string
			if json.Unmarshal(v, &list) == nil {
				sec.Values[k] = list
				continue
			}
			var b bool
			if json.Unmarshal(v, &b) == nil {
				if b {
					sec.Values[k] = "1"
				} else {
					sec.Values[k] = "0"
				}
			}
		}
		out = append(out, sec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Index != out[j].Index {
			return out[i].Index < out[j].Index
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func readUCIConfigPackages(ctx context.Context, target deviceTarget, pkgs []string) (map[string][]uciConfigSection, error) {
	if len(pkgs) == 0 {
		return map[string][]uciConfigSection{}, nil
	}
	sess, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	return readUCIConfigPackagesOnSession(sess, pkgs)
}

func readUCIConfigPackagesOnSession(sess *deviceSession, pkgs []string) (map[string][]uciConfigSection, error) {
	out := make(map[string][]uciConfigSection, len(pkgs))
	for _, pkg := range pkgs {
		res := sess.runWrite(opUCIGetConfig, map[string]string{"config": pkg})
		if res.Status != "ok" {
			// A package file the device does not have yet reads as empty.
			if chk := sess.runReadInput(opUCIConfigExists, map[string]string{"config": pkg}); chk.Status == "ok" && chk.Output == "missing" {
				out[pkg] = nil
				continue
			}
			return nil, fmt.Errorf("could not read sections for %s", pkg)
		}
		secs, err := parseUCIGetConfigOutput(res.Output)
		if err != nil {
			return nil, err
		}
		out[pkg] = secs
	}
	return out, nil
}

func sectionIDsForType(secs []uciConfigSection, secType string) []string {
	var ids []string
	for _, s := range secs {
		if secType == "" || s.Type == secType {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

func findUCISection(secs []uciConfigSection, id string) (uciConfigSection, bool) {
	for _, s := range secs {
		if s.ID == id {
			return s, true
		}
	}
	return uciConfigSection{}, false
}

// deleteSecretNote warns that a deleted dynamic DNS entry loses its saved password, which is
// never kept for undo.
func deleteSecretNote(config string) string {
	if config == "ddns" {
		return ". Its saved password is removed too; an undo brings the entry back without it"
	}
	return ""
}

// sectionOpLabel builds a plain preview/history label for a section operation using the catalog's
// singular noun when known (for example "Add internet connection (wan2)" instead of "Add mwan3 interface").
func sectionOpLabel(verb, config, secType, sectionID string) string {
	noun := config + " " + secType
	if def, ok := settingscatalog.LookupSection(config, secType); ok && def.Singular != "" {
		noun = def.Singular
	}
	if verb == "Reorder" {
		return "Reorder " + noun + "s"
	}
	if sectionID != "" {
		return verb + " " + noun + " (" + sectionID + ")"
	}
	return verb + " " + noun
}

// sectionValuesForConfig reads a section's values for preview and read-back. Dynamic DNS
// entries normally hold an account password or a URL with credentials. Those are skipped
// for this package only: the entry can still be edited or deleted, the secret is never read
// into a preview, undo record or audit row, and an undo of a delete brings the entry back
// without its password (the page says so). Every other package still refuses.
func sectionValuesForConfig(config string, raw map[string]any) (map[string]string, error) {
	if config != "ddns" && config != "network" {
		return sectionValuesForStorage(raw)
	}
	// network: a WireGuard interface holds its private_key; the secret never enters a
	// preview, undo record or read-back compare (it is written by the sealed secret path).
	kept := make(map[string]any, len(raw))
	for k, v := range raw {
		if ucicfg.SecretOptionName(k) || k == "update_url" || k == "update_script" {
			continue
		}
		kept[k] = v
	}
	return sectionValuesForStorage(kept)
}

func sectionValuesForStorage(raw map[string]any) (map[string]string, error) {
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		if ucicfg.SecretOptionName(k) {
			return nil, fmt.Errorf("section contains secret option %s and must use the sealed secret path", k)
		}
		switch x := v.(type) {
		case string:
			if ucicfg.HasURLCredentials(x) {
				return nil, fmt.Errorf("section contains URL credentials and cannot be deleted here")
			}
			out[k] = x
		case []string:
			joined := strings.Join(x, "\n")
			if ucicfg.HasURLCredentials(joined) {
				return nil, fmt.Errorf("section contains URL credentials and cannot be deleted here")
			}
			out[k] = joined
		}
	}
	return out, nil
}

// splitSectionEditValues separates the options an edit sets from those it clears; an empty
// value in an edit means "remove this option".
func splitSectionEditValues(vals map[string]string) (set map[string]string, remove []string) {
	set = make(map[string]string, len(vals))
	for k, v := range vals {
		if v == "" {
			remove = append(remove, k)
			continue
		}
		set[k] = v
	}
	sort.Strings(remove)
	return set, remove
}

func sectionValuesToUCI(vals map[string]string) map[string]any {
	out := make(map[string]any, len(vals))
	for k, v := range vals {
		if isListSectionOption(k) { // always a list: netifd reads a bridge's ports as one
			out[k] = strings.Fields(v)
		} else if strings.Contains(v, "\n") {
			out[k] = strings.Split(v, "\n")
		} else {
			out[k] = v
		}
	}
	return out
}

func formatValuesSummary(vals map[string]string) string {
	if len(vals) == 0 {
		return "(empty section)"
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+strings.ReplaceAll(vals[k], "\n", ","))
	}
	return strings.Join(parts, "; ")
}

func buildSectionBatchItem(live map[string][]uciConfigSection, ch configBatchInput) (configBatchItem, int, string) {
	secs := live[ch.Config]
	if msg := resolveSectionRefs(secs, &ch); msg != "" {
		return configBatchItem{}, http.StatusConflict, msg
	}
	switch ch.Op {
	case "add_section":
		if ch.Section != "" {
			if _, exists := findUCISection(secs, ch.Section); exists {
				return configBatchItem{}, http.StatusConflict, "a section with this ID already exists"
			}
		}
		setting := ch.Config + "." + ch.SectionType + ".add"
		if ch.Section != "" {
			setting = ch.Config + "." + ch.Section
		}
		vals := make(map[string]string, len(ch.Values))
		for k, v := range ch.Values {
			vals[k] = v
		}
		return configBatchItem{
			Setting:      setting,
			Label:        sectionOpLabel("Add", ch.Config, ch.SectionType, ch.Section),
			NewValue:     formatValuesSummary(vals),
			Op:           "add_section",
			Config:       ch.Config,
			Section:      ch.Section,
			SectionType:  ch.SectionType,
			Values:       vals,
			DefaultRoute: routeReplacesDefault(ch.SectionType, vals),
		}, 0, ""

	case "delete_section":
		sec, ok := findUCISection(secs, ch.Section)
		if !ok {
			return configBatchItem{}, http.StatusConflict, "the selected section no longer exists on this device; refresh and try again"
		}
		if !sectionTypeAllowed(ch.Config, sec.Type) || (ch.SectionType != "" && sec.Type != ch.SectionType) {
			return configBatchItem{}, http.StatusBadRequest, "the target section type cannot be deleted here"
		}
		storedVals, err := sectionValuesForConfig(ch.Config, sec.Values)
		if err != nil {
			return configBatchItem{}, http.StatusBadRequest, err.Error()
		}
		return configBatchItem{
			Setting:     ch.Config + "." + sec.ID,
			Label:       sectionOpLabel("Delete", ch.Config, sec.Type, sec.ID) + deleteSecretNote(ch.Config),
			OldValue:    formatValuesSummary(storedVals),
			Op:          "delete_section",
			Config:      ch.Config,
			Section:     sec.ID,
			SectionType: sec.Type,
			Values:      storedVals,
		}, 0, ""

	case "edit_section":
		sec, ok := findUCISection(secs, ch.Section)
		if !ok {
			return configBatchItem{}, http.StatusConflict, "the selected section no longer exists on this device; refresh and try again"
		}
		if !sectionTypeAllowed(ch.Config, sec.Type) || (ch.SectionType != "" && sec.Type != ch.SectionType) {
			return configBatchItem{}, http.StatusBadRequest, "the target section type cannot be edited here"
		}
		oldVals, err := sectionValuesForConfig(ch.Config, sec.Values)
		if err != nil {
			return configBatchItem{}, http.StatusBadRequest, err.Error()
		}
		vals := make(map[string]string, len(ch.Values))
		merged := make(map[string]string, len(oldVals)+len(ch.Values))
		for k, v := range oldVals {
			merged[k] = v
		}
		changed := false
		for k, v := range ch.Values {
			vals[k] = v
			old, existed := merged[k]
			if v == "" {
				// An empty value means "remove this option", which is how a route's
				// gateway or a forward's device port is cleared.
				if existed {
					changed = true
				}
				delete(merged, k)
				continue
			}
			if !existed || old != v {
				changed = true
			}
			merged[k] = v
		}
		if !changed {
			return configBatchItem{}, http.StatusConflict, "the section already has these values"
		}
		// An edit can switch an option off (a network from static to DHCP): drop what only made
		// sense before (address, gateway, DNS) instead of refusing the edit, as LuCI does.
		if secDef, ok := settingscatalog.LookupSection(ch.Config, sec.Type); ok {
			for _, opt := range secDef.Options {
				if _, given := ch.Values[opt.Name]; given || len(opt.Depends) == 0 {
					continue
				}
				if _, has := merged[opt.Name]; has && settingscatalog.OptionVisible(opt, oldVals) && !settingscatalog.OptionVisible(opt, merged) {
					delete(merged, opt.Name)
					vals[opt.Name] = ""
				}
			}
		}
		// Static-only network options that the catalog does not list (netmask, dns, broadcast) go
		// too, or a DHCP interface would keep a fixed DNS that overrides the one it is given.
		if ch.Config == "network" && sec.Type == "interface" && oldVals["proto"] == "static" && merged["proto"] != "static" && ch.Values["proto"] != "" {
			for _, k := range []string{"netmask", "dns", "broadcast"} {
				if _, has := merged[k]; has {
					if _, given := ch.Values[k]; !given {
						delete(merged, k)
						vals[k] = ""
					}
				}
			}
		}
		// Validate what the section will look like, not just the submitted subset, so a
		// partial edit cannot drop a required option or keep an invalid leftover.
		if secDef, ok := settingscatalog.LookupSection(ch.Config, sec.Type); ok {
			if msg := settingscatalog.ValidateSectionValues(secDef, merged); msg != "" {
				return configBatchItem{}, http.StatusBadRequest, msg
			}
		}
		return configBatchItem{
			Setting:      ch.Config + "." + sec.ID,
			Label:        sectionOpLabel("Edit", ch.Config, sec.Type, sec.ID),
			OldValue:     formatValuesSummary(oldVals),
			NewValue:     formatValuesSummary(merged),
			Op:           "edit_section",
			Config:       ch.Config,
			Section:      sec.ID,
			SectionType:  sec.Type,
			Values:       vals,
			OldValues:    oldVals,
			DefaultRoute: routeReplacesDefault(sec.Type, merged),
		}, 0, ""

	case "reorder":
		curOrder := sectionIDsForType(secs, ch.SectionType)
		curSet := map[string]bool{}
		for _, id := range curOrder {
			curSet[id] = true
		}
		if len(ch.Order) != len(curOrder) {
			return configBatchItem{}, http.StatusConflict, "the section list changed on this device; refresh and try again"
		}
		for _, id := range ch.Order {
			if !curSet[id] {
				return configBatchItem{}, http.StatusConflict, "one or more sections no longer exist on this device; refresh and try again"
			}
		}
		if slices.Equal(curOrder, ch.Order) {
			return configBatchItem{}, http.StatusConflict, "the sections are already in the requested order"
		}
		return configBatchItem{
			Setting:     ch.Config + "." + ch.SectionType + ".reorder",
			Label:       sectionOpLabel("Reorder", ch.Config, ch.SectionType, ""),
			OldValue:    strings.Join(curOrder, ", "),
			NewValue:    strings.Join(ch.Order, ", "),
			Op:          "reorder",
			Config:      ch.Config,
			SectionType: ch.SectionType,
			Order:       append([]string(nil), ch.Order...),
			OldOrder:    curOrder,
		}, 0, ""
	}
	return configBatchItem{}, http.StatusBadRequest, "unsupported batch operation"
}

func sectionBatchItemMatchesLive(live map[string][]uciConfigSection, it configBatchItem) string {
	secs := live[it.Config]
	switch it.Op {
	case "add_section":
		if it.Section != "" {
			if _, exists := findUCISection(secs, it.Section); exists {
				return "a section with this ID already exists"
			}
		}
	case "delete_section", "edit_section":
		sec, ok := findUCISection(secs, it.Section)
		if !ok || sec.Type != it.SectionType {
			return "the selected section changed after preview"
		}
		curVals, err := sectionValuesForConfig(it.Config, sec.Values)
		if err != nil || formatValuesSummary(curVals) != it.OldValue {
			return "the selected section changed after preview"
		}
	case "reorder":
		curOrder := sectionIDsForType(secs, it.SectionType)
		if !slices.Equal(curOrder, it.OldOrder) {
			return "the section order changed after preview"
		}
	}
	return ""
}

// uciPackageNamePattern matches the package names opUCIEnsureConfig can create.
var uciPackageNamePattern = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

func stageSectionBatchItem(sess *deviceSession, rpcID string, it *configBatchItem) string {
	switch it.Op {
	case "add_section":
		payload := map[string]any{
			"ubus_rpc_session": rpcID,
			"config":           it.Config,
			"type":             it.SectionType,
		}
		if it.Section != "" {
			payload["name"] = it.Section
		}
		if len(it.Values) > 0 {
			payload["values"] = sectionValuesToUCI(it.Values)
		}
		if !uciPackageNamePattern.MatchString(it.Config) {
			return "invalid settings package"
		}
		if res := sess.runWrite(opUCIEnsureConfig, map[string]any{"config": it.Config}); res.Status != "ok" {
			return "could not prepare the settings file on the device"
		}
		res := sess.runWrite(opUCIAdd, payload)
		if res.Status != "ok" {
			return "could not stage the new section"
		}
		var out struct {
			Section string `json:"section"`
		}
		if err := json.Unmarshal([]byte(res.Output), &out); err != nil || !validRealSectionID(out.Section) {
			if it.Section != "" {
				it.CreatedSection = it.Section
				return ""
			}
			return "the device did not return a valid section ID for the added section"
		}
		it.CreatedSection = out.Section
		return ""
	case "delete_section":
		res := sess.runWrite(opUCIDelete, map[string]any{
			"ubus_rpc_session": rpcID,
			"config":           it.Config,
			"section":          it.Section,
		})
		if res.Status != "ok" {
			return "could not stage section deletion"
		}
		return ""
	case "edit_section":
		set, remove := splitSectionEditValues(it.Values)
		if len(set) > 0 {
			res := sess.runWrite(opUCISet, map[string]any{
				"ubus_rpc_session": rpcID,
				"config":           it.Config,
				"section":          it.Section,
				"values":           sectionValuesToUCI(set),
			})
			if res.Status != "ok" {
				return "could not stage section changes"
			}
		}
		for _, option := range remove {
			res := sess.runWrite(opUCIDelete, map[string]any{
				"ubus_rpc_session": rpcID,
				"config":           it.Config,
				"section":          it.Section,
				"option":           option,
			})
			if res.Status != "ok" {
				return "could not stage clearing the " + option + " option"
			}
		}
		return ""
	case "reorder":
		res := sess.runWrite(opUCIOrder, map[string]any{
			"ubus_rpc_session": rpcID,
			"config":           it.Config,
			"sections":         it.Order,
		})
		if res.Status != "ok" {
			return "could not stage section reorder"
		}
		return ""
	}
	return "unsupported section operation"
}

func verifySectionBatchItems(live map[string][]uciConfigSection, items []configBatchItem) string {
	for _, it := range items {
		if !isSectionOpItem(it) {
			continue
		}
		secs := live[it.Config]
		switch it.Op {
		case "add_section":
			id := it.CreatedSection
			if id == "" {
				id = it.Section
			}
			sec, ok := findUCISection(secs, id)
			if !ok || sec.Type != it.SectionType {
				return "the added section did not read back after applying"
			}
			gotVals, err := sectionValuesForConfig(it.Config, sec.Values)
			if err != nil {
				return "the added section values could not be verified"
			}
			for k, want := range it.Values {
				if !sameSectionValue(k, want, gotVals[k]) {
					return "the added section option values did not read back"
				}
			}
		case "delete_section":
			if _, ok := findUCISection(secs, it.Section); ok {
				return "the deleted section was still present after applying"
			}
		case "edit_section":
			sec, ok := findUCISection(secs, it.Section)
			if !ok || sec.Type != it.SectionType {
				return "the edited section did not read back after applying"
			}
			gotVals, err := sectionValuesForConfig(it.Config, sec.Values)
			if err != nil {
				return "the edited section values could not be verified"
			}
			for k, want := range it.Values {
				if want == "" {
					if _, still := gotVals[k]; still {
						return "a cleared section option was still present after applying"
					}
					continue
				}
				if !sameSectionValue(k, want, gotVals[k]) {
					return "the edited section option values did not read back"
				}
			}
		case "reorder":
			gotOrder := sectionIDsForType(secs, it.SectionType)
			if !slices.Equal(gotOrder, it.Order) {
				return "the section order did not read back after applying"
			}
		}
	}
	return ""
}

func invertSectionBatchItem(it configBatchItem) (configBatchInput, error) {
	switch it.Op {
	case "add_section":
		target := it.CreatedSection
		if target == "" {
			target = it.Section
		}
		if !validRealSectionID(target) {
			return configBatchInput{}, fmt.Errorf("cannot undo an added section without its section ID")
		}
		return configBatchInput{
			Op:          "delete_section",
			Config:      it.Config,
			Section:     target,
			SectionType: it.SectionType,
		}, nil
	case "delete_section":
		if !sectionTypeAllowed(it.Config, it.SectionType) {
			return configBatchInput{}, fmt.Errorf("section type %s.%s cannot be restored", it.Config, it.SectionType)
		}
		// Only reuse named section IDs on restore; anonymous cfgXXXXXX IDs are auto-assigned by uci add.
		secName := ""
		if it.Section != "" && !strings.HasPrefix(it.Section, "cfg") {
			secName = it.Section
		}
		vals := make(map[string]string, len(it.Values))
		for k, v := range it.Values {
			vals[k] = v
		}
		return configBatchInput{
			Op:          "add_section",
			Config:      it.Config,
			Section:     secName,
			SectionType: it.SectionType,
			Values:      vals,
		}, nil
	case "edit_section":
		if !validRealSectionID(it.Section) || len(it.OldValues) == 0 {
			return configBatchInput{}, fmt.Errorf("cannot undo a section edit without its section ID and prior values")
		}
		vals := make(map[string]string, len(it.OldValues))
		for k, v := range it.OldValues {
			// A list is stored one entry per line; the validators and the editor take words.
			if isListSectionOption(k) || strings.Contains(v, "\n") {
				v = strings.Join(strings.Fields(v), " ")
			}
			vals[k] = v
		}
		// Options the edit added must be removed again, not just left at their new value.
		for k := range it.Values {
			if _, existed := it.OldValues[k]; !existed {
				vals[k] = ""
			}
		}
		return configBatchInput{
			Op:          "edit_section",
			Config:      it.Config,
			Section:     it.Section,
			SectionType: it.SectionType,
			Values:      vals,
		}, nil
	case "reorder":
		if len(it.OldOrder) < 2 {
			return configBatchInput{}, fmt.Errorf("missing prior section order for undo")
		}
		return configBatchInput{
			Op:          "reorder",
			Config:      it.Config,
			SectionType: it.SectionType,
			Order:       append([]string(nil), it.OldOrder...),
		}, nil
	default:
		return configBatchInput{}, fmt.Errorf("unsupported section op %q", it.Op)
	}
}

// isListSectionOption names the options that are always a UCI list: a bridge's ports and
// the networks of a firewall zone. The browser shows them as words separated by spaces.
func isListSectionOption(name string) bool {
	return name == "ports" || name == "network" || name == "entry" || name == "match" || name == "addresses" || name == "allowed_ips" || name == "track_ip" || name == "use_member"
}

// sameSectionValue compares a value the browser sent with the one read back. A list option
// is read back one entry per line, the browser sends it as words separated by spaces, so a
// list compares by its entries.
func sameSectionValue(option, want, got string) bool {
	if want == got {
		return true
	}
	if isListSectionOption(option) || strings.Contains(want, "\n") || strings.Contains(got, "\n") {
		return slices.Equal(strings.Fields(want), strings.Fields(got))
	}
	return false
}

// positionalSectionItems returns the batch with each section operation that names an
// anonymous section by its real cfgXXXXXX ID renamed to the position the stored export uses
// ("@zone[0]"). The stored configuration names an anonymous section by position, a section
// operation by the real ID read live, so a guard that reads the stored configuration by the
// real ID would see nothing. Positions count per type in package order, as UCI does.
func positionalSectionItems(items []configBatchItem, live map[string][]uciConfigSection) []configBatchItem {
	if len(live) == 0 {
		return items
	}
	pos := map[string]string{}
	for pkg, secs := range live {
		count := map[string]int{}
		for _, sec := range secs {
			n := count[sec.Type]
			count[sec.Type]++
			if sec.Anonymous {
				pos[pkg+"."+sec.ID] = "@" + sec.Type + "[" + strconv.Itoa(n) + "]"
			}
		}
	}
	out := make([]configBatchItem, len(items))
	copy(out, items)
	for i, it := range out {
		if !isSectionOpItem(it) || it.Op == "add_section" {
			continue
		}
		if p, ok := pos[it.Config+"."+it.Section]; ok {
			out[i].Section = p
		}
	}
	return out
}
