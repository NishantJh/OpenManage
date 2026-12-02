package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestHostnameValidation(t *testing.T) {
	t.Parallel()
	f, ok := settingsField("system.hostname")
	if !ok {
		t.Fatal("system.hostname missing from settings catalog")
	}
	for _, good := range []string{"a", "router-1", "AP2", strings.Repeat("a", 63)} {
		if msg := f.Validate(good); msg != "" {
			t.Errorf("%q rejected: %s", good, msg)
		}
	}
	for _, bad := range []string{"", "-lead", "trail-", "has space", "dot.name", strings.Repeat("a", 64), "x'y", "a;reboot", "a\nb", "ünï"} {
		if f.Validate(bad) == "" {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestHostnameAcceptedInSettingsBatch(t *testing.T) {
	t.Parallel()
	f, ok := settingsField("system.hostname")
	if !ok {
		t.Fatal("system.hostname missing from catalog")
	}
	if !batchEditableField(f) {
		t.Fatal("system.hostname not editable in batch")
	}
}

func TestLegacySingleConfigChangeRoutesRemoved(t *testing.T) {
	t.Parallel()
	removed := map[string]bool{
		"GET /api/config-settings":                             true,
		"GET /api/devices/{id}/config-changes":                 true,
		"POST /api/devices/{id}/config-changes":                true,
		"POST /api/devices/{id}/config-changes/{id}/apply":     true,
		"POST /api/devices/{id}/config-changes/{change}/apply": true,
	}
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		if removed[pattern] {
			t.Errorf("legacy single-change route %q still registered", pattern)
		}
	})
}

func TestChangeOperationsAreAdminOnlyWritesWithFixedCommands(t *testing.T) {
	t.Parallel()
	for _, op := range changeOperations {
		if op.Class != operationWrite || len(op.Roles) != 1 || op.Roles[0] != "admin" || op.Audit != auditTransactional {
			t.Errorf("%s: class %s roles %v audit %s", op.Name, op.Class, op.Roles, op.Audit)
		}
		// Parameters come from stdin only; the command must be the fixed read-and-call form.
		if !strings.HasPrefix(op.command, `read -r p && ubus call `) || !strings.HasSuffix(op.command, ` "$p"`) || strings.Count(op.command, "$") != 1 {
			t.Errorf("%s: unexpected command %q", op.Name, op.command)
		}
	}
}

func TestRunWriteRefusesReadOperations(t *testing.T) {
	t.Parallel()
	res := (&deviceSession{}).runWrite(healthOperations[0], nil)
	if res.Status != "error" || res.Error != "not a write operation" {
		t.Fatalf("got %+v", res)
	}
}
