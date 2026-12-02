package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every action named in code is in the table, every table entry is used, and role names appear
// only in permissions.go (and the user admin role list), so a rule changes in one place.
func TestPermissionTableMatchesCode(t *testing.T) {
	t.Parallel()
	files, _ := filepath.Glob("*.go")
	use := regexp.MustCompile(`(?:require\(w, r|canDo\([\w.]+)\s*,\s*"(\w+)"`)
	used := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if f != "permissions.go" && strings.Contains(string(src), `"admin"`) {
			t.Errorf("%s names the admin role; use a permission in permissions.go", f)
		}
		for _, m := range use.FindAllStringSubmatch(string(src), -1) {
			used[m[1]] = true
			if _, ok := permissions[m[1]]; !ok {
				t.Errorf("%s uses action %q that is not in the permissions table", f, m[1])
			}
		}
	}
	for action := range permissions {
		if !used[action] {
			t.Errorf("permissions entry %q is not used by any handler", action)
		}
	}
}

func TestSeeClientMACsAdminOnly(t *testing.T) {
	t.Parallel()
	if !canDo(roleAdmin, "see_client_macs") {
		t.Fatal("admin must see full client MACs")
	}
	for _, r := range []string{"operator", "viewer", ""} {
		if canDo(r, "see_client_macs") {
			t.Fatalf("role %q must not see full client MACs", r)
		}
	}
}
