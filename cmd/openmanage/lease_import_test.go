package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseLeaseImportOpenWrt(t *testing.T) {
	t.Parallel()
	text := `# comment
1700000000 aa:bb:cc:00:00:01 192.168.1.50 phone *
1700000000 aa:bb:cc:00:00:02 192.168.1.51 * 01:aa:bb:cc:00:00:02
1700000000 not-a-mac 192.168.1.52 bad
1700000000 aa:bb:cc:00:00:03 not-an-ip bad
short line
1700000000 aa:bb:cc:00:00:04 192.168.1.53 printer 01:aa:bb:cc:00:00:04
`
	leases, skipped, _, msg := parseLeaseImport(text, "openwrt")
	if msg != "" {
		t.Fatal(msg)
	}
	if len(leases) != 3 || skipped != 3 {
		t.Fatalf("leases=%+v skipped=%d", leases, skipped)
	}
	if leases[0].IP != "192.168.1.50" || leases[0].Hostname != "phone" {
		t.Fatalf("first = %+v", leases[0])
	}
	if leases[1].Hostname != "" {
		t.Fatalf("a * hostname must be empty: %+v", leases[1])
	}
	if leases[2].Hostname != "printer" {
		t.Fatalf("third = %+v", leases[2])
	}
}

func TestParseLeaseImportISC(t *testing.T) {
	t.Parallel()
	text := `lease 192.168.1.60 {
  starts 1 2026/11/25 10:00:00;
  ends 2 2026/11/26 10:00:00;
  hardware ethernet aa:bb:cc:00:00:06;
  client-hostname "laptop";
}
lease 192.168.1.61 {
  hardware ethernet aa:bb:cc:00:00:07;
}
lease 192.168.1.62 {
  client-hostname "no-mac";
}
`
	leases, _, _, msg := parseLeaseImport(text, "isc")
	if msg != "" {
		t.Fatal(msg)
	}
	if len(leases) != 2 {
		t.Fatalf("leases = %+v", leases)
	}
	if leases[0].IP != "192.168.1.60" || leases[0].Hostname != "laptop" {
		t.Fatalf("first = %+v", leases[0])
	}
	if leases[1].IP != "192.168.1.61" || leases[1].Hostname != "" {
		t.Fatalf("second = %+v", leases[1])
	}
}

func TestParseLeaseImportLimits(t *testing.T) {
	t.Parallel()
	if _, _, _, msg := parseLeaseImport(strings.Repeat("x", leaseImportMaxBytes+1), "openwrt"); msg == "" {
		t.Fatal("an oversized file was accepted")
	}
	var b strings.Builder
	for i := 0; i < leaseImportMaxRows+1; i++ {
		b.WriteString("1700000000 aa:bb:cc:00:00:01 10.0." + strconv.Itoa(i/256) + "." + strconv.Itoa(i%256) + " phone\n")
	}
	if _, _, _, msg := parseLeaseImport(b.String(), "openwrt"); !strings.Contains(msg, "5000") {
		t.Fatalf("too many rows: %q", msg)
	}
	if _, _, _, msg := parseLeaseImport("x", "unknown"); msg == "" {
		t.Fatal("an unknown format was accepted")
	}
}

func TestImportLeasesStoresNoFullMAC(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	const mac = "aa:bb:cc:00:00:01"
	imported, skipped, at, msg := a.importLeases(ctx, "1700000000 "+mac+" 192.168.1.50 phone *\n", "openwrt", "")
	if msg != "" || imported != 1 || skipped != 0 || at.IsZero() {
		t.Fatalf("imported=%d skipped=%d at=%v msg=%q", imported, skipped, at, msg)
	}
	var ip, hint, hostname, source string
	var key []byte
	if err := a.db.QueryRow(ctx, `SELECT ip, mac_hint, hostname, source, mac_key FROM imported_leases`).Scan(&ip, &hint, &hostname, &source, &key); err != nil {
		t.Fatal(err)
	}
	if ip != "192.168.1.50" || hostname != "phone" || source != "openwrt" {
		t.Fatalf("row = %s %s %s %s", ip, hint, hostname, source)
	}
	if strings.Contains(hint, "00:00:01") || strings.Contains(string(key), mac) {
		t.Fatalf("full MAC stored: hint=%q key=%x", hint, key)
	}
	var auditText string
	if err := a.db.QueryRow(ctx, `SELECT COALESCE(string_agg(details::text,' '),'') FROM audit_events WHERE action='ipam.leases.import'`).Scan(&auditText); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(auditText, mac) {
		t.Fatal("the full MAC is in the audit log")
	}
}

func TestParseLeaseImportDetectsFormat(t *testing.T) {
	t.Parallel()
	if _, _, format, _ := parseLeaseImport("1700000000 aa:bb:cc:00:00:01 192.168.1.50 phone\n", ""); format != "openwrt" {
		t.Fatalf("detected = %q, want openwrt", format)
	}
	if _, _, format, _ := parseLeaseImport("lease 192.168.1.60 {\n hardware ethernet aa:bb:cc:00:00:06;\n}\n", ""); format != "isc" {
		t.Fatalf("detected = %q, want isc", format)
	}
}

func TestBuildIPAMViewUsesImportedNames(t *testing.T) {
	t.Parallel()
	in := ipamInputs{
		NetworkMode:   "ap_only",
		ImportedNames: map[string]string{"192.168.1.50": "Phone"},
		Observations: []ipamObsInput{{DeviceID: "d", Name: "AP1", Obs: ipamObservation{
			ObservedAt: time.Now(),
			Neigh:      []ipamNeighbour{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.50"}},
		}}},
	}
	v := buildIPAMView(in)
	if len(v.Addresses) != 1 || v.Addresses[0].Hostname != "Phone" {
		t.Fatalf("addresses = %+v", v.Addresses)
	}
	found := false
	for _, s := range v.Addresses[0].Sources {
		if s == ipamSourceImported {
			found = true
		}
	}
	if !found {
		t.Fatalf("imported source missing: %+v", v.Addresses[0].Sources)
	}
	// Router mode reads its own leases; an imported name is not used.
	in.NetworkMode = "router"
	if v := buildIPAMView(in); v.Addresses[0].Hostname == "Phone" {
		t.Fatal("router mode used an imported name")
	}
}

func TestLeaseImportRoutesAreDarkWhileLocked(t *testing.T) {
	t.Parallel()
	if apOnlyUnlocked {
		t.Skip("gate is unlocked; the routes are expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/api/ipam/leases/import") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}
