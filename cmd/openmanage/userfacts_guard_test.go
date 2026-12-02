package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// userTableWrite matches SQL that writes a user-entered table from docs/device-data.md 8.1.
// devices is limited to the columns the user sets (name, role, dhcp_host, wifi_absent) and to
// insert and delete, so status and fact updates from polls do not match.
var userTableWrite = regexp.MustCompile(`(?is)\b(?:insert\s+into|update|delete\s+from)\s+(?:` +
	`wifi_clients|device_port_labels|device_port_counts|device_uplinks|ipam_notes|network_users|network_switches|` +
	`ipam_plan_roles|ipam_plan_tags|wifi_roaming_excluded|ipam_auto_rules|ipam_stale_rules|` +
	`wifi_auto_channel_settings|best_practice_dismissals|attention_dismissals|ipam_queue_dismissals|ha_areas|ha_anchors|` +
	`floor_plan|floor_plan_image|shared_settings|shared_wifi_secrets|device_package_sets|wifi_usteer_settings|` +
	`wifi_schedules|network_links|` +
	`devices\s+set[^;]*?\b(?:role|dhcp_host|wifi_absent|name)\s*=|` +
	`(?:insert\s+into|delete\s+from)\s+devices)\b`)

// userWriteNotUser lists functions that write those tables but not on a user's behalf (discovery,
// housekeeping) or that are helpers called by a function that does call setUserFact.
var userWriteNotUser = map[string]string{
	"storeHARegistry":          "discovery: Home Assistant registry sync",
	"pinRoom":                  "helper: its caller (updateWifiClient) calls setUserFact",
	"applyClientPoll":          "discovery: first-seen client rows",
	"storeWiredClientLinks":    "discovery: forwarding-table read, inferred client links; a user's confirmed row goes through setLink",
	"claimWiredClient":         "helper: storeWiredClientLinks writes the inferred client link; a user's confirmed row goes through setLink",
	"pruneClientLinks":         "housekeeping: inferred client rows unseen for 30 days; confirmed rows are never touched",
	"applyLeaseNames":          "discovery: DHCP names",
	"pruneWifiClients":         "housekeeping: unlabelled clients unseen for 30 days",
	"maybeRunAutoChannel":      "housekeeping: last run time",
	"maybeRunUsteerAutoTune":   "housekeeping: atomic slot claim and auto-tune pause",
	"storeGuestNetworkPreview": "helper: the guest label fact is set by setGuestLabels after the device apply; this stores only the run row and the sealed passphrase",
	"finishGuestNetworkUndo":   "helper: the guest label removal is set by setGuestLabels; this clears the run and the sealed passphrase",
	"saveResolvedLinks":        "resolver: inferred/unknown rows are poll evidence, never a user edit; a confirmed row is only moved between confirmed and conflict",
	"saveResolvedLinksTx":      "resolver helper inside a caller's transaction: inferred/unknown rows are poll evidence, never a user edit; a confirmed row is only moved between confirmed and conflict",
}

func TestUserEditsGoThroughSetUserFact(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			writes, calls := false, false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.BasicLit:
					if v.Kind == token.STRING {
						if s, err := strconv.Unquote(v.Value); err == nil && userTableWrite.MatchString(s) {
							writes = true
						}
					}
				case *ast.CallExpr:
					if id, ok := v.Fun.(*ast.Ident); ok && id.Name == "setUserFact" {
						calls = true
					}
				}
				return true
			})
			if !writes || calls {
				continue
			}
			if _, ok := userWriteNotUser[fn.Name.Name]; ok {
				continue
			}
			t.Errorf("%s: %s writes a user-entered table without setUserFact (docs/device-data.md section 8); call it in the same transaction or add the function to userWriteNotUser with a reason", name, fn.Name.Name)
		}
	}
}

func TestUserWriteNotUserEntriesExist(t *testing.T) {
	t.Parallel()
	// A stale allow-list entry hides a real writer after a rename, so each name must still exist.
	fset := token.NewFileSet()
	entries, _ := os.ReadDir(".")
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok {
				seen[fn.Name.Name] = true
			}
		}
	}
	for name := range userWriteNotUser {
		if !seen[name] {
			t.Errorf("userWriteNotUser lists %s, which no longer exists", name)
		}
	}
}
