package settingscatalog

import "testing"

func TestCatalogSectionsHaveMetadata(t *testing.T) {
	secs := Sections()
	if len(secs) == 0 {
		t.Fatal("expected at least one catalog section")
	}
	for _, s := range secs {
		if s.Page == "" || s.Package == "" || s.Type == "" || s.Label == "" || s.Help == "" {
			t.Errorf("section %+v missing required metadata", s)
		}
		if s.OwnerLink != nil {
			if s.OwnerLink.Label == "" || s.OwnerLink.Path == "" {
				t.Errorf("section %s/%s owner link incomplete", s.Package, s.Type)
			}
			continue
		}
		if len(s.Options) == 0 {
			t.Errorf("section %s/%s has no options", s.Package, s.Type)
		}
		for _, o := range s.Options {
			if o.Name == "" || o.Label == "" || o.Help == "" || o.Kind == "" {
				t.Errorf("section %s/%s option %+v missing metadata", s.Package, s.Type, o)
			}
		}
	}
}

func TestValidateSectionValuesDependsAndPorts(t *testing.T) {
	rule, ok := LookupSection("firewall", "rule")
	if !ok {
		t.Fatal("firewall/rule missing from catalog sections")
	}
	if msg := ValidateSectionValues(rule, map[string]string{
		"name": "Allow HTTPS", "proto": "tcp", "dest_port": "443", "target": "ACCEPT",
	}); msg != "" {
		t.Fatalf("valid tcp rule rejected: %s", msg)
	}
	if msg := ValidateSectionValues(rule, map[string]string{
		"name": "Range rule", "proto": "tcp udp", "dest_port": "8000-8010", "target": "ACCEPT",
	}); msg != "" {
		t.Fatalf("valid port range rejected: %s", msg)
	}
	if msg := ValidateSectionValues(rule, map[string]string{
		"name": "Bad port", "proto": "tcp", "dest_port": "70000", "target": "ACCEPT",
	}); msg == "" {
		t.Fatal("expected out-of-range port to fail")
	}
	if msg := ValidateSectionValues(rule, map[string]string{
		"name": "Hidden port rejected", "proto": "icmp", "dest_port": "443", "target": "ACCEPT",
	}); msg == "" {
		t.Fatal("expected hidden dependent option dest_port on icmp to be refused")
	}
	if msg := ValidateSectionValues(rule, map[string]string{
		"name": "Allow ICMP", "proto": "icmp", "target": "ACCEPT",
	}); msg != "" {
		t.Fatalf("valid icmp rule without port rejected: %s", msg)
	}
	if msg := ValidateSectionValues(rule, map[string]string{
		"proto": "tcp", "dest_port": "80",
	}); msg == "" {
		t.Fatal("expected missing required rule name to fail")
	}
	if hosts, ok := LookupSection("dhcp", "host"); !ok || ValidateSectionValues(hosts, map[string]string{"name": "nas"}) == "" {
		t.Fatal("expected owner-linked dhcp/host section edit to be refused")
	}
}

func TestNamesSectionsValidate(t *testing.T) {
	dom, ok := LookupSection("dhcp", "domain")
	if !ok || !dom.CanAdd || !dom.CanDelete {
		t.Fatal("domain section missing or not editable")
	}
	if msg := ValidateSectionValues(dom, map[string]string{"name": "printer.lan", "ip": "192.168.1.20"}); msg != "" {
		t.Fatalf("valid name refused: %s", msg)
	}
	if msg := ValidateSectionValues(dom, map[string]string{"name": "printer.lan", "ip": "nope"}); msg == "" {
		t.Fatal("bad address accepted")
	}
	if msg := ValidateSectionValues(dom, map[string]string{"ip": "192.168.1.20"}); msg == "" {
		t.Fatal("missing name accepted")
	}
	cn, ok := LookupSection("dhcp", "cname")
	if !ok {
		t.Fatal("cname section missing")
	}
	if msg := ValidateSectionValues(cn, map[string]string{"cname": "nas.lan", "target": "server.lan"}); msg != "" {
		t.Fatalf("valid alias refused: %s", msg)
	}
}

func TestSystemLoggingFields(t *testing.T) {
	for _, k := range []string{"system.description", "system.log_ip", "system.log_port", "system.log_proto", "system.log_size", "system.conloglevel", "system.cronloglevel", "dhcp.dnsmasq.cachesize", "dhcp.dnsmasq.rebind_protection"} {
		if _, ok := Lookup(k); !ok {
			t.Errorf("%s not in catalog", k)
		}
	}
	f, _ := Lookup("system.log_ip")
	if f.Validate("192.168.1.9") != "" || f.Validate("logs.example.com") != "" {
		t.Error("valid log host refused")
	}
	if f.Validate("bad host!") == "" {
		t.Error("bad log host accepted")
	}
	p, _ := Lookup("system.log_port")
	if p.Validate("0") == "" || p.Validate("514") != "" {
		t.Error("log port range wrong")
	}
}

func TestMountAndLightSections(t *testing.T) {
	m, ok := LookupSection("fstab", "mount")
	if !ok {
		t.Fatal("mount section missing")
	}
	if msg := ValidateSectionValues(m, map[string]string{"target": "/mnt/usb", "uuid": "1234-ABCD", "options": "rw,noatime"}); msg != "" {
		t.Fatalf("valid mount refused: %s", msg)
	}
	for _, bad := range []string{"/", "/overlay", "/etc", "/etc/config", "mnt/usb", "/mnt/../etc", "/rom"} {
		if ValidateSectionValues(m, map[string]string{"target": bad}) == "" {
			t.Errorf("target %q accepted", bad)
		}
	}
	if ValidateSectionValues(m, map[string]string{"target": "/mnt/usb", "device": "sda1"}) == "" {
		t.Error("bad device accepted")
	}
	if ValidateSectionOptionValues(m, map[string]string{"target": "/"}) == "" {
		t.Error("edit to protected target accepted")
	}
	l, ok := LookupSection("system", "led")
	if !ok || l.CanAdd || l.CanDelete {
		t.Fatal("led section missing or addable")
	}
	if msg := ValidateSectionOptionValues(l, map[string]string{"trigger": "none"}); msg != "" {
		t.Fatalf("light off refused: %s", msg)
	}
}

func TestZoneAndIPv6Options(t *testing.T) {
	zone, ok := LookupSection("firewall", "zone")
	if !ok || !zone.CanAdd || !zone.CanDelete {
		t.Fatal("zone section missing")
	}
	if msg := ValidateSectionValues(zone, map[string]string{"name": "guest", "network": "guest", "input": "REJECT"}); msg != "" {
		t.Fatalf("valid zone: %s", msg)
	}
	if msg := ValidateSectionValues(zone, map[string]string{"name": "this-name-is-too-long"}); msg == "" {
		t.Fatal("long zone name accepted")
	}
	if msg := ValidateSectionValues(zone, map[string]string{"input": "ACCEPT"}); msg == "" {
		t.Fatal("zone without name accepted")
	}
	iface, _ := LookupSection("network", "interface")
	for _, c := range []struct {
		vals map[string]string
		ok   bool
	}{
		{map[string]string{"proto": "dhcpv6", "reqprefix": "56", "reqaddress": "try"}, true},
		{map[string]string{"proto": "static", "ipaddr": "192.168.5.1/24", "ip6addr": "2001:db8::1/64"}, true},
		{map[string]string{"proto": "static", "ipaddr": "192.168.5.1/24", "ip6addr": "192.168.1.1/24"}, false},
		{map[string]string{"proto": "none", "ip6assign": "64", "ip6hint": "1a"}, true},
		{map[string]string{"proto": "none", "ip6assign": "65"}, false},
		{map[string]string{"proto": "none", "ip6hint": "xyz"}, false},
		{map[string]string{"proto": "static", "ipaddr": "192.168.5.1/24", "reqprefix": "56"}, false},
	} {
		if got := ValidateSectionValues(iface, c.vals) == ""; got != c.ok {
			t.Errorf("%v: ok=%v want %v", c.vals, got, c.ok)
		}
	}
}

func TestFirewallExtraSections(t *testing.T) {
	fwd, ok := LookupSection("firewall", "forwarding")
	if !ok || !fwd.CanAdd || !fwd.CanDelete {
		t.Fatal("forwarding section missing")
	}
	if msg := ValidateSectionValues(fwd, map[string]string{"src": "lan", "dest": "wan"}); msg != "" {
		t.Fatalf("lan to wan refused: %s", msg)
	}
	if ValidateSectionValues(fwd, map[string]string{"src": "lan", "dest": "lan"}) == "" {
		t.Fatal("same-zone forwarding accepted")
	}
	nat, ok := LookupSection("firewall", "nat")
	if !ok {
		t.Fatal("nat section missing")
	}
	if msg := ValidateSectionValues(nat, map[string]string{"name": "vpn", "src": "wan", "target": "SNAT", "snat_ip": "203.0.113.5", "src_ip": "192.168.1.0/24"}); msg != "" {
		t.Fatalf("valid nat refused: %s", msg)
	}
	for name, bad := range map[string]map[string]string{
		"snat ip not an ip":    {"name": "x", "src": "wan", "target": "SNAT", "snat_ip": "nope"},
		"snat ip without snat": {"name": "x", "src": "wan", "target": "MASQUERADE", "snat_ip": "203.0.113.5"},
		"bad source network":   {"name": "x", "src": "wan", "src_ip": "192.168.1.0/99"},
		"missing name":         {"src": "wan"},
	} {
		if ValidateSectionValues(nat, bad) == "" {
			t.Errorf("%s accepted", name)
		}
	}
	set, ok := LookupSection("firewall", "ipset")
	if !ok {
		t.Fatal("ipset section missing")
	}
	if msg := ValidateSectionValues(set, map[string]string{"name": "blocked", "family": "ipv4", "match": "src_ip", "entry": "192.168.1.50 10.0.0.0/8"}); msg != "" {
		t.Fatalf("valid set refused: %s", msg)
	}
	for name, bad := range map[string]map[string]string{
		"bad entry": {"name": "b", "match": "src_ip", "entry": "192.168.1.50 nope"},
		"bad match": {"name": "b", "match": "src_ip; reboot"},
		"bad name":  {"name": "1bad", "match": "src_ip"},
	} {
		if ValidateSectionValues(set, bad) == "" {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestDDNSSection(t *testing.T) {
	sec, ok := LookupSection("ddns", "service")
	if !ok || !sec.CanAdd || !sec.CanDelete {
		t.Fatal("ddns service section missing or not editable")
	}
	good := map[string]string{"service_name": "duckdns.org", "domain": "home.example.net", "ip_source": "network", "ip_network": "wan", "enabled": "1"}
	if msg := ValidateSectionValues(sec, good); msg != "" {
		t.Fatalf("valid entry refused: %s", msg)
	}
	for name, bad := range map[string]map[string]string{
		"no provider": {"domain": "a.example.net"},
		"bad domain":  {"service_name": "duckdns.org", "domain": "bad domain!"},
		"bad source":  {"service_name": "duckdns.org", "domain": "a.example.net", "ip_source": "script"},
		"bad user":    {"service_name": "duckdns.org", "domain": "a.example.net", "username": "a b;rm"},
	} {
		if ValidateSectionValues(sec, bad) == "" {
			t.Errorf("%s accepted", name)
		}
	}
	for _, o := range sec.Options {
		if o.Name == "password" || o.Name == "update_url" {
			t.Fatalf("secret option %s must not be in the catalog", o.Name)
		}
	}
}
