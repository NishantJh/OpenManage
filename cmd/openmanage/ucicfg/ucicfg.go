// Package ucicfg holds the UCI configuration shape and the small read helpers shared by the
// pure planners. It has no database, no SSH and no knowledge of a device.
package ucicfg

import (
	"sort"
	"strings"
)

// Config maps UCI paths to values, the way `uci show` names them:
// "network.lan" is a section's type, "network.lan.proto" an option, and anonymous
// sections are numbered per type ("wireless.@wifi-iface[0].ssid"). A list option
// joins its values with "\n", in order.
type Config map[string]string

// Change is one option difference, safe to show in a preview.
type Change struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // added, removed, changed
	Old  string `json:"old,omitempty"`
	New  string `json:"new,omitempty"`
	// Redacted is true when the option looks secret; Old and New are then omitted.
	Redacted bool `json:"redacted,omitempty"`
}

// Sections lists the section names of one type in a package, sorted.
func Sections(cfg Config, pkg, typ string) []string {
	var out []string
	prefix := pkg + "."
	for k, v := range cfg {
		if v == typ && strings.HasPrefix(k, prefix) && !strings.Contains(k[len(prefix):], ".") {
			out = append(out, k[len(prefix):])
		}
	}
	sort.Strings(out)
	return out
}

// Tokens splits a UCI list value into its items.
func Tokens(value string) []string {
	return strings.Fields(strings.ReplaceAll(value, "\n", " "))
}

// CleanValue trims a value and rejects anything that could break a one-line summary.
func CleanValue(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 64 || strings.ContainsAny(s, "\n\r\t") {
		return ""
	}
	return s
}
