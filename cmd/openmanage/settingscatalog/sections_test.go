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
