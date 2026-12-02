package main

import (
	"strings"
	"testing"
)

func TestSectionGuardRefusesManagementRoutesAndSelfForwards(t *testing.T) {
	t.Parallel()
	const address = "192.168.1.1"
	cases := []struct {
		name  string
		items []configBatchItem
		want  string
	}{
		{
			name: "route over the management subnet through a gateway",
			items: []configBatchItem{{Op: "add_section", Config: "network", SectionType: "route",
				Values: map[string]string{"target": "192.168.1.0/24", "gateway": "192.168.1.99"}}},
			want: "management address",
		},
		{
			name: "route to a single management address",
			items: []configBatchItem{{Op: "add_section", Config: "network", SectionType: "route",
				Values: map[string]string{"target": "192.168.1.1", "gateway": "192.168.1.99"}}},
			want: "management address",
		},
		{
			name: "route elsewhere is allowed",
			items: []configBatchItem{{Op: "add_section", Config: "network", SectionType: "route",
				Values: map[string]string{"target": "10.20.0.0/16", "gateway": "10.20.0.1"}}},
		},
		{
			name: "rule sending the management subnet to another table",
			items: []configBatchItem{{Op: "add_section", Config: "network", SectionType: "rule",
				Values: map[string]string{"src": "192.168.1.0/24", "lookup": "100"}}},
			want: "routing table",
		},
		{
			name: "rule to the main table is allowed",
			items: []configBatchItem{{Op: "add_section", Config: "network", SectionType: "rule",
				Values: map[string]string{"src": "192.168.1.0/24", "lookup": "main"}}},
		},
		{
			name: "forward to the router itself",
			items: []configBatchItem{{Op: "add_section", Config: "firewall", SectionType: "redirect",
				Values: map[string]string{"dest_ip": address, "src_dport": "25565"}}},
			want: "router's own address",
		},
		{
			name: "forward on a port the router answers on",
			items: []configBatchItem{{Op: "add_section", Config: "firewall", SectionType: "redirect",
				Values: map[string]string{"dest_ip": "192.168.1.50", "src_dport": "80"}}},
			want: "used by the router itself",
		},
		{
			name: "forward inside a wide reserved range",
			items: []configBatchItem{{Op: "add_section", Config: "firewall", SectionType: "redirect",
				Values: map[string]string{"dest_ip": "192.168.1.50", "src_dport": "70-2000"}}},
			want: "used by the router itself",
		},
		{
			name: "forward with a space-separated port list",
			items: []configBatchItem{{Op: "add_section", Config: "firewall", SectionType: "redirect",
				Values: map[string]string{"dest_ip": "192.168.1.50", "src_dport": "8080 443"}}},
			want: "used by the router itself",
		},
		{
			name: "internal port 80 is allowed",
			items: []configBatchItem{{Op: "add_section", Config: "firewall", SectionType: "redirect",
				Values: map[string]string{"dest_ip": "192.168.1.50", "src_dport": "8080", "dest_port": "80"}}},
		},
		{
			name: "ordinary forward is allowed",
			items: []configBatchItem{{Op: "add_section", Config: "firewall", SectionType: "redirect",
				Values: map[string]string{"dest_ip": "192.168.1.50", "src_dport": "25565"}}},
		},
		{
			name: "default route is allowed here and needs the typed name instead",
			items: []configBatchItem{{Op: "add_section", Config: "network", SectionType: "route",
				Values: map[string]string{"target": "0.0.0.0/0", "gateway": "192.168.1.1"}}},
		},
		{
			name: "route over the management address without a gateway",
			items: []configBatchItem{{Op: "add_section", Config: "network", SectionType: "route",
				Values: map[string]string{"target": "192.168.1.0/24", "interface": "wan"}}},
			want: "management address",
		},
		{
			name: "target prefix and a separate netmask",
			items: []configBatchItem{{Op: "add_section", Config: "network", SectionType: "route",
				Values: map[string]string{"target": "10.0.0.0/8", "netmask": "255.0.0.0", "gateway": "10.0.0.1"}}},
			want: "not both",
		},
		{
			name: "delete and reorder are never refused",
			items: []configBatchItem{
				{Op: "delete_section", Config: "network", SectionType: "route", Section: "cfg010001"},
				{Op: "reorder", Config: "network", SectionType: "route", Order: []string{"cfg010002", "cfg010001"}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sectionGuardMessage(address, tc.items)
			if tc.want == "" && got != "" {
				t.Fatalf("unexpected refusal: %s", got)
			}
			if tc.want != "" && !strings.Contains(got, tc.want) {
				t.Fatalf("refusal = %q, want it to mention %q", got, tc.want)
			}
		})
	}
}

func TestSectionGuardSeesEditedValuesMergedWithOld(t *testing.T) {
	t.Parallel()
	item := configBatchItem{
		Op: "edit_section", Config: "firewall", SectionType: "redirect", Section: "cfg030001",
		Values:    map[string]string{"dest_ip": "192.168.1.1"},
		OldValues: map[string]string{"dest_ip": "192.168.1.50", "src_dport": "25565"},
	}
	if got := sectionGuardMessage("192.168.1.1", []configBatchItem{item}); !strings.Contains(got, "router's own address") {
		t.Fatalf("edited forward to the router = %q", got)
	}
}

func TestRouteReplacesDefaultDetection(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		typ    string
		values map[string]string
		want   bool
	}{
		{"ipv4 cidr", "route", map[string]string{"target": "0.0.0.0/0"}, true},
		{"ipv4 address and mask", "route", map[string]string{"target": "0.0.0.0", "netmask": "0.0.0.0"}, true},
		{"ipv4 prefix mask", "route", map[string]string{"target": "0.0.0.0", "netmask": "0"}, true},
		{"ipv4 specific route", "route", map[string]string{"target": "10.0.0.0/8"}, false},
		{"ipv4 missing mask", "route", map[string]string{"target": "0.0.0.0"}, false},
		{"ipv6 cidr", "route6", map[string]string{"target": "::/0"}, true},
		{"ipv6 address", "route6", map[string]string{"target": "::"}, true},
		{"ipv6 specific route", "route6", map[string]string{"target": "2001:db8::/32"}, false},
		{"not a route", "redirect", map[string]string{"target": "0.0.0.0/0"}, false},
	}
	for _, tc := range cases {
		if got := routeReplacesDefault(tc.typ, tc.values); got != tc.want {
			t.Errorf("%s: routeReplacesDefault = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestBuildDefaultRouteItemNeedsTypedName(t *testing.T) {
	t.Parallel()
	live := map[string][]uciConfigSection{"network": {}}
	items, status, msg := buildConfigBatchItemsWithSections(nil, live, []configBatchInput{{
		Op: "add_section", Config: "network", SectionType: "route",
		Values: map[string]string{"interface": "lan", "target": "0.0.0.0/0", "gateway": "192.168.1.1"},
	}})
	if status != 0 {
		t.Fatalf("build failed: %d %s", status, msg)
	}
	if len(items) != 1 || !items[0].DefaultRoute || !anyDefaultRoute(items) {
		t.Fatalf("default route was not marked: %+v", items)
	}
	plain, status, msg := buildConfigBatchItemsWithSections(nil, live, []configBatchInput{{
		Op: "add_section", Config: "network", SectionType: "route",
		Values: map[string]string{"interface": "lan", "target": "10.0.0.0/8", "gateway": "192.168.1.1"},
	}})
	if status != 0 {
		t.Fatalf("build failed: %d %s", status, msg)
	}
	if plain[0].DefaultRoute {
		t.Fatalf("a specific route was marked as the default route")
	}
}

func TestExternalPortConflict(t *testing.T) {
	t.Parallel()
	cases := []struct {
		value string
		hit   int
		bad   bool
	}{
		{"80", 80, false},
		{"8000-8002", 0, false},
		{"70-2000", 80, false},
		{"8080 443", 443, false},
		{"0-65535", 22, false},
		{"nonsense", 0, true},
		{"8000-", 0, true},
	}
	for _, tc := range cases {
		hit, problem := externalPortConflict(tc.value)
		if tc.bad != (problem != "") {
			t.Errorf("%q: problem = %q, want bad=%v", tc.value, problem, tc.bad)
		}
		if hit != tc.hit {
			t.Errorf("%q: hit = %d, want %d", tc.value, hit, tc.hit)
		}
	}
}
