package settingscatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

// Guard tests (docs/settings-full.md 6.2): nothing enters the catalog half-described.
func checkField(t *testing.T, f Field) {
	t.Helper()
	switch {
	case f.Key == "", f.Label == "", f.Help == "", f.Kind == "", f.Risk == "":
		t.Errorf("%q: key, label, help, kind and risk must all be set (%+v)", f.Key, f)
	case f.Config == "" || f.Section == "" || f.Option == "":
		t.Errorf("%q: config, section and option must be set", f.Key)
	case f.Validate == nil:
		t.Errorf("%q: needs a validator", f.Key)
	case !strings.HasPrefix(f.Key, f.Config+"."):
		t.Errorf("%q: key must start with its package %q", f.Key, f.Config)
	}
}

func TestPagesAreFullyDescribed(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Pages {
		if p.Key == "" || p.Label == "" || p.Group == "" {
			t.Errorf("page %+v needs key, label and group", p)
		}
		for _, f := range p.Fields {
			checkField(t, f)
			if seen[f.Key] {
				t.Errorf("duplicate key %q", f.Key)
			}
			seen[f.Key] = true
		}
	}
}

func TestBuildersAreFullyDescribed(t *testing.T) {
	for _, o := range []string{"ssid", "encryption", "disabled", "wds", "hidden", "isolate", "network", "wmm", "dtim_period", "max_inactivity", "txpower", "ieee80211w", "channel", "htmode", "country", "ieee80211r", "ieee80211k", "bss_transition", "ft_over_ds", "ft_psk_generate_local", "mobility_domain", "reassociation_deadline"} {
		f, ok := WirelessField("@wifi-iface[0]", o)
		if !ok {
			t.Errorf("wireless %s missing", o)
			continue
		}
		checkField(t, f)
	}
	for _, o := range []string{"domain", "local", "rebind_protection", "server", "cachesize"} {
		f, ok := DHCPField("dnsmasq", o)
		if !ok {
			t.Errorf("dnsmasq %s missing", o)
			continue
		}
		checkField(t, f)
	}
	for _, o := range []string{"start", "limit", "leasetime", "ignore", "dhcp_option"} {
		f, ok := DHCPField("lan", o)
		if !ok {
			t.Errorf("dhcp %s missing", o)
			continue
		}
		checkField(t, f)
	}
	for _, o := range []string{"proto", "ipaddr", "netmask", "gateway", "device", "dns", "mtu", "peerdns", "ipv6", "username"} {
		f, ok := NetworkInterfaceField("lan", o)
		if !ok {
			t.Errorf("network %s missing", o)
			continue
		}
		checkField(t, f)
	}
	for _, o := range []string{"input", "output", "forward"} {
		checkField(t, FirewallZoneField("zone0", o, "lan"))
	}
}

func TestLookupFindsPagesAndBuilders(t *testing.T) {
	for _, key := range []string{"system.hostname", "wireless.@wifi-iface[1].ssid", "network.wan.mtu", "firewall.lan.input", "dhcp.lan.start", "dhcp.dnsmasq.cachesize"} {
		if _, ok := Lookup(key); !ok {
			t.Errorf("Lookup(%q) found nothing", key)
		}
	}
	for _, key := range []string{"", "system.nope", "wireless.x.nope", "firewall.lan.bogus"} {
		if _, ok := Lookup(key); ok {
			t.Errorf("Lookup(%q) should find nothing", key)
		}
	}
}

func TestValidatorIsNotSerialized(t *testing.T) {
	f, _ := Lookup("system.hostname")
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "validate") {
		t.Errorf("validator leaked into JSON: %s", b)
	}
}

func TestGlobalOptions(t *testing.T) {
	f, ok := Lookup("network.globals.ula_prefix")
	if !ok {
		t.Fatal("ula_prefix not in catalog")
	}
	checkField(t, f)
	if f.Validate("fd12:3456:789a::/48") != "" {
		t.Error("valid ULA refused")
	}
	for _, bad := range []string{"2001:db8::/32", "10.0.0.0/8", "fd12::/96", "nope", "fd12::1"} {
		if f.Validate(bad) == "" {
			t.Errorf("%q accepted", bad)
		}
	}
	if s, ok := Lookup("network.globals.steering_flows"); !ok || s.Validate("70000") == "" {
		t.Error("steering_flows range wrong")
	}
}

func TestUPnPPage(t *testing.T) {
	for _, k := range []string{"upnpd.config.enabled", "upnpd.config.secure_mode", "upnpd.config.internal_iface", "upnpd.config.port"} {
		f, ok := Lookup(k)
		if !ok {
			t.Fatalf("%s not in catalog", k)
		}
		checkField(t, f)
	}
	f, _ := Lookup("upnpd.config.internal_iface")
	if f.Validate("lan") != "" || f.Validate("wan") == "" || f.Validate("bad name") == "" {
		t.Error("UPnP network validator wrong")
	}
	if enabled, _ := Lookup("upnpd.config.enabled"); enabled.Risk != RiskDisruptive {
		t.Error("turning UPnP on must need the disruption opt-in")
	}
}
