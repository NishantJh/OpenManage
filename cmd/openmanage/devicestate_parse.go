package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// recordsVersion names the rules that turn a UCI export into typed records. Bump it whenever
// recordClass, recordKey, buildDeviceRecords or the secret test changes what is stored: every
// device's records are then rebuilt from its newest snapshot at startup and on the next read.
const recordsVersion = 3

// deviceRecord is one typed fact read from a device: category / entity / key, plus fields.
// Design: docs/device-data.md section 10. Secret options, and all options of "other / uci
// section" records, are kept only as keyed digests under "<option>_digest", so a record can be
// shown or stored without leaking them.
type deviceRecord struct {
	Category string
	Entity   string
	Key      string
	Fields   map[string]string
}

func (r deviceRecord) id() string { return r.Category + "\x00" + r.Entity + "\x00" + r.Key }

// secretExactOptions are secret options the name test misses: SIM PIN, SNMP community, the
// DDNS fields that carry a token or password (store review R8), and the 802.11r key holder
// lists, which carry the roaming keys.
var secretExactOptions = map[string]bool{"pincode": true, "pin": true, "community": true, "param_opt": true, "param_enc": true,
	"r0kh": true, "r1kh": true}

// plainOptions look secret to the name test but are not: readers need them (RADIUS server and
// port, DHCP authoritative, rekey and keepalive timers).
var plainOptions = map[string]bool{
	"auth_server": true, "auth_port": true, "acct_server": true, "acct_port": true, "auth_cache": true,
	"authoritative": true, "keepalive": true, "persistent_keepalive": true, "rsn_preauth": true,
	"wpa_group_rekey": true, "wpa_pair_rekey": true, "wpa_master_rekey": true,
}

// secretOptionName says whether an option's value must never be stored or shown readable.
func secretOptionName(opt string) bool {
	o := strings.ToLower(opt)
	switch {
	case secretExactOptions[o] || strings.HasSuffix(o, "_pin"):
		return true
	case plainOptions[o]:
		return false
	}
	return secretOption.MatchString(o)
}

// urlCredentials matches a password inside a URL (scheme://user:password@host).
var urlCredentials = regexp.MustCompile(`://[^/\s:@]*:[^/\s@]+@`)

// hasURLCredentials says whether a value of any option carries a URL password.
func hasURLCredentials(v string) bool { return urlCredentials.MatchString(v) }

// recordClass says where one UCI section type lives in the category tree.
func recordClass(pkg, typ string) (category, entity string) {
	switch pkg + "/" + typ {
	case "wireless/wifi-device":
		return "wifi", "radio"
	case "wireless/wifi-iface":
		return "wifi", "network on AP"
	case "network/interface":
		return "network", "interface"
	case "network/bridge-vlan", "network/switch_vlan":
		return "network", "VLAN"
	case "network/route", "network/route6":
		return "network", "route"
	case "dhcp/dhcp":
		return "addresses", "subnet"
	case "dhcp/host":
		return "addresses", "reservation"
	case "firewall/zone", "firewall/forwarding", "firewall/rule", "firewall/redirect":
		return "firewall", typ
	case "system/system":
		return "system", "settings"
	// Records for the settings catalog (docs/settings-full.md 6.1), so no catalog section
	// sits in "other / uci section".
	case "dropbear/dropbear":
		return "system", "ssh access"
	case "uhttpd/uhttpd":
		return "system", "web access"
	case "system/timeserver":
		return "system", "time"
	case "system/led":
		return "system", "led"
	case "fstab/mount", "fstab/swap":
		return "system", "mount"
	case "dhcp/dnsmasq":
		return "addresses", "dns service"
	case "network/device":
		return "network", "device"
	case "network/globals":
		return "network", "globals"
	case "firewall/defaults":
		return "firewall", "defaults"
	case "firewall/ipset":
		return "firewall", "ipset"
	}
	return "other", "uci section"
}

// buildDeviceRecords parses one UCI export into typed records. Every section lands somewhere:
// types with no category yet become "other / uci section", so nothing is dropped. digestKey
// keys the digests that stand in for secret values.
func buildDeviceRecords(cfg uciConfig, digestKey []byte) []deviceRecord {
	type sec struct{ pkg, name, typ string }
	var secs []sec
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 {
			secs = append(secs, sec{parts[0], parts[1], typ})
		}
	}
	sort.Slice(secs, func(i, j int) bool {
		if secs[i].pkg != secs[j].pkg {
			return secs[i].pkg < secs[j].pkg
		}
		return secs[i].name < secs[j].name
	})
	seen := map[string]int{}
	var out []deviceRecord
	for _, s := range secs {
		base := s.pkg + "." + s.name + "."
		category, entity := recordClass(s.pkg, s.typ)
		fields := map[string]string{"section": s.name, "type": s.typ}
		for path, v := range cfg {
			if !strings.HasPrefix(path, base) {
				continue
			}
			opt := path[len(base):]
			if strings.Contains(opt, ".") {
				continue
			}
			// Readable values are kept only where a page or check reads them. Secrets, values
			// with a URL password, and every option of a package with no typed category yet
			// are stored as digests: enough to tell that they changed (store review R8).
			if category == "other" || secretOptionName(opt) || hasURLCredentials(v) {
				fields[opt+"_digest"] = keyedDigest(digestKey, "openmanage:record-secret:v1", v)[:16]
			} else {
				fields[opt] = cleanText(v)
			}
		}
		if category == "wifi" && entity == "radio" {
			if band := radioBand(cfg, s.pkg+"."+s.name); band != "" {
				fields["band"] = band
			}
		}
		if category == "wifi" && entity == "network on AP" {
			if band := radioBand(cfg, "wireless."+fields["device"]); band != "" {
				fields["band"] = band
			}
		}
		key := cleanText(recordKey(s.pkg, s.name, s.typ, fields))
		id := category + "\x00" + entity + "\x00" + key
		seen[id]++
		if seen[id] > 1 {
			key = fmt.Sprintf("%s#%d", key, seen[id])
		}
		out = append(out, deviceRecord{Category: category, Entity: entity, Key: key, Fields: fields})
	}
	return out
}

// recordKey picks the stable name of a record: something a person would recognise (SSID, MAC,
// rule name), falling back to the UCI section name.
func recordKey(pkg, name, typ string, f map[string]string) string {
	switch pkg + "/" + typ {
	case "wireless/wifi-iface":
		if f["ssid"] != "" {
			return f["ssid"] + "@" + f["device"]
		}
	case "dhcp/host":
		if macs := strings.Fields(strings.ToLower(f["mac"])); len(macs) > 0 {
			return macs[0]
		}
		if f["name"] != "" {
			return f["name"]
		}
	case "network/bridge-vlan":
		if f["vlan"] != "" {
			return f["device"] + "." + f["vlan"]
		}
	case "network/switch_vlan":
		if f["vlan"] != "" {
			return f["device"] + "." + f["vlan"]
		}
	case "system/system":
		return "system"
	case "firewall/zone", "firewall/rule", "firewall/redirect":
		if f["name"] != "" {
			return f["name"]
		}
	}
	if category, entity := recordClass(pkg, typ); category == "other" && entity == "uci section" {
		return pkg + "." + typ + "." + name
	}
	return name
}

// cleanRecords makes record keys and field values safe to store (see cleanText), in place.
func cleanRecords(recs []deviceRecord) {
	for i := range recs {
		recs[i].Key = cleanText(recs[i].Key)
		for f, v := range recs[i].Fields {
			if c := cleanText(v); c != v {
				recs[i].Fields[f] = c
			}
		}
	}
}
