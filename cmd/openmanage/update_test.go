package main

import (
	"strings"
	"testing"
)

func TestUpdateNewer(t *testing.T) {
	cases := []struct {
		cur, latest string
		want        bool
	}{
		{"v0.8.8", "v0.8.9", true}, {"v0.8.9", "v0.8.9", false}, {"v0.9.0", "v0.8.9", false},
		{"v0.8.9", "v0.10.0", true}, {"dev", "v9.9.9", false}, {"", "v0.8.9", false},
		{"v0.8.8", "v0.9.0-rc1", false}, {"v0.8.8", "latest", false},
	}
	for _, c := range cases {
		if got := updateNewer(c.cur, c.latest); got != c.want {
			t.Errorf("updateNewer(%q,%q)=%v want %v", c.cur, c.latest, got, c.want)
		}
	}
}

func TestSumFor(t *testing.T) {
	h := strings.Repeat("ab", 32)
	sums := h + "  OpenManage-v1.0.0-windows-x64-portable.zip\n" + strings.ToUpper(h[:62]) + "CD *OpenManage-v1.0.0-windows-x64-setup.exe\n"
	if got, ok := sumFor(strings.NewReader(sums), "OpenManage-v1.0.0-windows-x64-setup.exe"); !ok || got != h[:62]+"cd" {
		t.Fatalf("got %q %v", got, ok)
	}
	if _, ok := sumFor(strings.NewReader(sums), "other.exe"); ok {
		t.Fatal("unexpected match")
	}
}

func TestUpdateHostOK(t *testing.T) {
	for h, want := range map[string]bool{"github.com": true, "release-assets.githubusercontent.com": true, "evil.com": false, "github.com.evil.com": false} {
		if updateHostOK(h) != want {
			t.Errorf("%s", h)
		}
	}
}

func TestUpdateRoutesRequireAdmin(t *testing.T) {
	for _, a := range []string{"check_updates", "prepare_update"} {
		if canDo("operator", a) || canDo("readonly", a) || !canDo("admin", a) {
			t.Errorf("%s must be admin only", a)
		}
	}
}
