package main

import (
	"regexp"
	"strconv"
	"strings"
)

// swconfig Address Resolution table (connections C3p, section 8; parser only). Older swconfig
// targets let the switch chip answer which port learned a MAC; reading the table is the passive
// evidence the port probe can use when `bridge fdb` only shows the CPU port. Parser and command
// builder only: nothing runs the command (the wiring comes later, with the probe).

// arlEntry is one learned MAC on one switch port.
type arlEntry struct {
	Port int
	MAC  string
}

const maxARLEntries = 1024

var (
	// "Port 1: MAC 00:11:22:33:44:55 VID 1", also lowercase "port", also with "age 300".
	swconfigARLLine = regexp.MustCompile(`(?i)^\s*port\s+([0-9]{1,2})\s*:\s*mac\s+([0-9A-Fa-f:.-]+)`)
	// A switch name is one short token, so the command text is only ever assembled from it.
	swconfigSwitchName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)
	// The attribute may be listed alone or as part of a "get_"/"set_" name; a trailing boundary
	// keeps a longer word such as "arl_tables" out.
	swconfigARLListed = regexp.MustCompile(`(?i)arl_table\b`)
)

// parseSwconfigARL reads `swconfig dev <switch> get arl_table` output. The header, blank lines
// and unknown lines are ignored; a MAC must be six pairs, not all zero and not broadcast, and a
// port must be 0 to 31. Capped at maxARLEntries.
func parseSwconfigARL(text string) []arlEntry {
	var out []arlEntry
	for _, line := range strings.Split(text, "\n") {
		m := swconfigARLLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		port, err := strconv.Atoi(m[1])
		if err != nil || port < 0 || port > 31 {
			continue
		}
		mac, ok := normalizeMAC(m[2])
		if !ok || mac == "00:00:00:00:00:00" || mac == "ff:ff:ff:ff:ff:ff" {
			continue
		}
		out = append(out, arlEntry{Port: port, MAC: mac})
		if len(out) >= maxARLEntries {
			break
		}
	}
	return out
}

// swconfigHasARL reports whether `swconfig dev <switch> help` lists the arl_table command.
func swconfigHasARL(help string) bool {
	return swconfigARLListed.MatchString(help)
}

// swconfigARLCommand builds the read command for one switch. The name must be a short token
// (letters, digits, dot, underscore, dash), else no command is built.
func swconfigARLCommand(switchName string) (string, bool) {
	if !swconfigSwitchName.MatchString(switchName) {
		return "", false
	}
	return "swconfig dev " + switchName + " get arl_table", true
}
