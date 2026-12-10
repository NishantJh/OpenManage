package ucicfg

import (
	"regexp"
	"sort"
	"strings"
)

// SecretOption matches option names whose values must never leave the server in a diff:
// Wi-Fi keys, passwords, RADIUS secrets, private keys, tokens. It is the broad name test;
// SecretOptionName adds the names it misses and the ones it over-matches.
var SecretOption = regexp.MustCompile(`(?i)(key|pass|secret|psk|token|private|auth|cred)`)

// secretExactOptions are secret options the name test misses: SIM PIN, SNMP community, the
// DDNS fields that carry a token or password (store review R8), and the 802.11r key holder
// lists, which carry the roaming keys.
var secretExactOptions = map[string]bool{"pincode": true, "pin": true, "community": true, "param_opt": true, "param_enc": true,
	"r0kh": true, "r1kh": true}

// plainOptions look secret to the name test but are not: readers need them (dropbear password switches, RADIUS server and
// port, DHCP authoritative, rekey and keepalive timers).
var plainOptions = map[string]bool{
	"auth_server": true, "auth_port": true, "acct_server": true, "acct_port": true, "auth_cache": true,
	"authoritative": true, "keepalive": true, "persistent_keepalive": true, "public_key": true, "rsn_preauth": true,
	"wpa_group_rekey": true, "wpa_pair_rekey": true, "wpa_master_rekey": true,
	// dropbear on/off switches. The value is a switch, not a password.
	"passwordauth": true, "rootpasswordauth": true,
}

// SecretOptionName says whether an option's value must never be stored or shown readable.
func SecretOptionName(opt string) bool {
	o := strings.ToLower(opt)
	switch {
	case secretExactOptions[o] || strings.HasSuffix(o, "_pin"):
		return true
	case plainOptions[o]:
		return false
	}
	return SecretOption.MatchString(o)
}

// urlCredentials matches a password inside a URL (scheme://user:password@host).
var urlCredentials = regexp.MustCompile(`://[^/\s:@]*:[^/\s@]+@`)

// HasURLCredentials says whether a value of any option carries a URL password.
func HasURLCredentials(v string) bool { return urlCredentials.MatchString(v) }

// Diff lists every path that differs, sorted, with secret-looking values redacted.
func Diff(before, after Config) []Change {
	changes := []Change{}
	add := func(path, kind, old, new string) {
		c := Change{Path: path, Kind: kind, Old: old, New: new}
		if parts := strings.Split(path, "."); len(parts) == 3 && (SecretOptionName(parts[2]) || HasURLCredentials(old) || HasURLCredentials(new)) {
			c.Old, c.New, c.Redacted = "", "", true
		}
		changes = append(changes, c)
	}
	for path, old := range before {
		if new, ok := after[path]; !ok {
			add(path, "removed", old, "")
		} else if new != old {
			add(path, "changed", old, new)
		}
	}
	for path, new := range after {
		if _, ok := before[path]; !ok {
			add(path, "added", "", new)
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes
}
