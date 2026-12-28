package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Server names of hosting companies are not sites: they join the company's owner row.
func TestGroupSiteRowsHostingNames(t *testing.T) {
	owner := func(ip string) string {
		return map[string]string{"192.0.2.1": "Google server", "192.0.2.2": "Akamai International server"}[ip]
	}
	got := groupSiteRows([]clientSiteRow{
		{Site: "1e100.net", DownBytes: 3},
		{Site: "192.0.2.1", DownBytes: 2},
		{Site: "akamaitechnologies.com", DownBytes: 1},
		{Site: "192.0.2.2", DownBytes: 1},
		{Site: "facebook.com", DownBytes: 1},
	}, owner, 10)
	want := []clientSiteRow{
		{Site: "Google server", Kind: "owner", Addresses: 2, DownBytes: 5},
		{Site: "Akamai server", Kind: "owner", Addresses: 2, DownBytes: 2},
		{Site: "facebook.com", Kind: "name", DownBytes: 1},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// dnsmasq logs a CDN site as a CNAME chain: the address belongs to the name the device asked
// for, not to the hosting name at the end of the chain.
func TestRouterDNSLogKeepsAskedName(t *testing.T) {
	bin := t.TempDir()
	log := `x daemon.info dnsmasq[1]: query[A] www.apple.com from 192.168.1.5
x daemon.info dnsmasq[1]: forwarded www.apple.com to 1.1.1.1
x daemon.info dnsmasq[1]: reply www.apple.com is <CNAME>
x daemon.info dnsmasq[1]: reply www.apple.com.edgekey.net is <CNAME>
x daemon.info dnsmasq[1]: reply e6858.dsce9.akamaiedge.net is 203.0.113.9
x daemon.info dnsmasq[1]: query[A] plain.example.com from 192.168.1.5
x daemon.info dnsmasq[1]: cached plain.example.com is 203.0.113.10
`
	for name, body := range map[string]string{"logread": "cat <<'L'\n" + log + "L\n", "uci": "echo 1\n"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The connection table itself is absent here; run only the DNS log part of the command.
	_, script, ok := strings.Cut(connectionTableOperation.command, `echo "dnslog`)
	if !ok {
		t.Fatal("dnslog part not found")
	}
	cmd := exec.Command("sh", "-c", `echo "dnslog`+script)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	names := parseDNSNames(string(out))
	if names["203.0.113.9"] != "www.apple.com" || names["203.0.113.10"] != "plain.example.com" {
		t.Fatalf("names = %v from %q", names, out)
	}
}
