package addressplan

import (
	"strings"
	"testing"
)

func testSubnets() []Subnet {
	return []Subnet{
		{DeviceID: "r1", CIDR: "192.168.1.0/24", Router: "192.168.1.1", PoolStart: "192.168.1.100", PoolEnd: "192.168.1.200"},
		{DeviceID: "r1", CIDR: "10.0.0.0/24", Router: "10.0.0.1"},
		{DeviceID: "r2", CIDR: "10.9.0.0/31", Router: "10.9.0.1"},
		{DeviceID: "r3", CIDR: "10.8.0.0/8", Router: "10.8.0.1"},
	}
}

func TestValidateRole(t *testing.T) {
	subnets := testSubnets()
	cases := []struct {
		name, start, end, want string
	}{
		{"servers", "192.168.1.21", "192.168.1.50", ""},
		{"Servers", "192.168.1.21", "192.168.1.50", "role name"},
		{"", "192.168.1.21", "192.168.1.50", "role name"},
		{"x", "192.168.1.50", "192.168.1.21", "must not be after"},
		{"x", "192.168.1.21", "bogus", "IPv4"},
		{"x", "192.168.1.90", "192.168.1.110", "DHCP pool"},
		{"x", "192.168.1.0", "192.168.1.5", "host addresses"},
		{"x", "192.168.1.250", "192.168.1.255", "host addresses"},
		{"x", "192.168.1.1", "192.168.1.5", "router address"},
		{"x", "172.16.9.2", "172.16.9.9", "not in a subnet"},
		{"x", "192.168.1.21", "192.168.2.50", "same subnet"},
	}
	for _, c := range cases {
		_, _, msg := ValidateRole(c.name, c.start, c.end, subnets)
		if c.want == "" && msg != "" || c.want != "" && !strings.Contains(msg, c.want) {
			t.Errorf("%s %s-%s: got %q, want %q", c.name, c.start, c.end, msg, c.want)
		}
	}
}

func TestRangesOverlap(t *testing.T) {
	roles := []Role{{Name: "a", Lo: 10, Hi: 20}, {Name: "b", Lo: 30, Hi: 40}}
	cases := []struct {
		skip   string
		lo, hi uint32
		want   string
	}{
		{"", 21, 29, ""},
		{"", 20, 25, "a"},
		{"a", 12, 15, ""},
		{"", 9, 11, "a"},
	}
	for _, c := range cases {
		if got := RangesOverlap(roles, c.skip, c.lo, c.hi); got != c.want {
			t.Errorf("overlap(%q, %d-%d) = %q, want %q", c.skip, c.lo, c.hi, got, c.want)
		}
	}
}

func TestFreeAddress(t *testing.T) {
	subnets := testSubnets()
	addresses := []Address{
		{IP: "192.168.1.21"},
		{IP: "192.168.1.22", NoteOnly: true}, // a note does not use the address
	}
	cases := []struct {
		name   string
		cidr   string
		from   string
		to     string
		wantIP string
		reason string
		errMsg string
	}{
		{name: "first free", cidr: "192.168.1.0/24", wantIP: "192.168.1.2"},
		{name: "skips note", cidr: "192.168.1.0/24", from: "192.168.1.21", to: "192.168.1.23", wantIP: "192.168.1.22"},
		{name: "skips pool", cidr: "192.168.1.0/24", from: "192.168.1.100", to: "192.168.1.201", wantIP: "192.168.1.201"},
		{name: "unknown subnet", cidr: "172.16.0.0/24", errMsg: "unknown subnet"},
		{name: "outside subnet", cidr: "192.168.1.0/24", from: "10.0.0.2", errMsg: "from and to must be IPv4 addresses inside the subnet"},
		{name: "backwards", cidr: "192.168.1.0/24", from: "192.168.1.50", to: "192.168.1.20", errMsg: "from must not be after to"},
		{name: "no usable", cidr: "10.9.0.0/31", from: "10.9.0.0", to: "10.9.0.0", reason: ReasonNoUsableRange},
	}
	for _, c := range cases {
		ip, reason, errMsg := FreeAddress(subnets, addresses, c.cidr, c.from, c.to)
		if ip != c.wantIP || reason != c.reason || errMsg != c.errMsg {
			t.Errorf("%s: got (%q, %q, %q), want (%q, %q, %q)", c.name, ip, reason, errMsg, c.wantIP, c.reason, c.errMsg)
		}
	}
}

func TestFreeAddressScanLimit(t *testing.T) {
	subnets := []Subnet{{DeviceID: "r1", CIDR: "10.0.0.0/8", Router: "10.0.0.1"}}
	addresses := make([]Address, 0, FreeScanLimit)
	for i := 1; i <= FreeScanLimit; i++ {
		addresses = append(addresses, Address{IP: uintIP(0x0a000000 + uint32(i)).String()})
	}
	if ip, reason, errMsg := FreeAddress(subnets, addresses, "10.0.0.0/8", "", ""); ip != "" || reason != ReasonScanLimit || errMsg != "" {
		t.Errorf("scan limit: %q %q %q", ip, reason, errMsg)
	}
}

func TestProposals(t *testing.T) {
	subnets := testSubnets()
	lo, hi, msg := ValidateRole("servers", "192.168.1.21", "192.168.1.23", subnets)
	if msg != "" {
		t.Fatal(msg)
	}
	roles := []Role{{Name: "servers", Start: "192.168.1.21", End: "192.168.1.23", Lo: lo, Hi: hi}}
	clients := []Client{
		{MAC: "aa:bb:cc:00:00:31", IP: "192.168.1.120", Role: "servers"}, // pool client, moves
		{MAC: "aa:bb:cc:00:00:32", IP: "192.168.1.22", Role: "servers"},  // already in range, no move
		{MAC: "aa:bb:cc:00:00:33", IP: "192.168.1.130", Role: "servers"}, // moves, next free
		{MAC: "aa:bb:cc:00:00:34", IP: "192.168.1.131", Role: "servers"}, // range full
		{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.140", Role: "servers"}, // already reserved: skipped
		{MAC: "aa:bb:cc:00:00:35", IP: "192.168.1.141", Role: "gone"},    // unknown role: skipped
		{MAC: "aa:bb:cc:00:00:36", IP: "192.168.1.10", Role: "servers"},  // mover below range must not take .23
		{MAC: "aa:bb:cc:00:00:37", IP: "192.168.1.23", Role: "servers"},  // in range
	}
	got := Proposals(subnets, []Address{{IP: "192.168.1.21", NoteOnly: true}}, "r1", roles, clients,
		map[string]bool{"aa:bb:cc:00:00:01": true})
	want := []struct {
		cur, ip string
		moves   bool
	}{{"192.168.1.22", "192.168.1.22", false}, {"192.168.1.23", "192.168.1.23", false}, {"192.168.1.10", "192.168.1.21", true},
		{"192.168.1.120", "", false}, {"192.168.1.130", "", false}, {"192.168.1.131", "", false}}
	if len(got) != len(want) {
		t.Fatalf("got %d proposals: %+v", len(got), got)
	}
	for i, w := range want {
		g := got[i]
		if g.CurrentIP != w.cur || g.IP != w.ip || g.Moves != w.moves {
			t.Errorf("proposal %d = %+v, want %+v", i, g, w)
		}
		if w.ip == "" && g.Reason == "" {
			t.Errorf("proposal %d: no address needs a reason", i)
		}
	}
	for _, g := range got {
		if strings.Count(g.MACHint, ":") != 5 || strings.Contains(g.MACHint, "00:31") {
			t.Errorf("MAC hint not masked: %q", g.MACHint)
		}
	}
}
