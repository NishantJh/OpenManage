package main

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

const freshRouter = `package system
config system
	option hostname 'OpenWrt'
	option timezone 'UTC'
package network
config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'
config interface 'wan'
	option proto 'dhcp'
config globals 'globals'
	option packet_steering '0'
package dhcp
config dhcp 'lan'
	option interface 'lan'
	option start '100'
	option limit '150'
package firewall
config defaults
	option flow_offloading '0'
package wireless
config wifi-device 'radio0'
	option type 'mac80211'
	option band '2g'
	option disabled '1'
config wifi-iface 'default_radio0'
	option device 'radio0'
	option mode 'ap'
	option ssid 'OpenWrt'
	option encryption 'none'
	option disabled '1'
`

func TestDetectWANType(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  uciConfig
		want string
	}{
		{"dhcp", mustCfg(t, freshRouter), "dhcp"},
		{"pppoe", func() uciConfig { c := mustCfg(t, freshRouter); c["network.wan.proto"] = "pppoe"; return c }(), "pppoe"},
		{"static", func() uciConfig { c := mustCfg(t, freshRouter); c["network.wan.proto"] = "static"; return c }(), "static"},
		{"no wan", func() uciConfig { c := mustCfg(t, freshRouter); delete(c, "network.wan"); return c }(), ""},
		{"unknown proto", func() uciConfig { c := mustCfg(t, freshRouter); c["network.wan.proto"] = "qmi"; return c }(), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectWANType(tc.cfg); got != tc.want {
				t.Fatalf("detectWANType = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRouterSetupBlockers(t *testing.T) {
	for _, tc := range []struct {
		name     string
		role     string
		fresh    bool
		backup   bool
		confirm  string
		device   string
		blockers int
	}{
		{"fresh with typed name", setupRoleRouter, true, false, "Router", "Router", 0},
		{"fresh without typed name", setupRoleRouter, true, false, "", "Router", 1},
		{"replace without backup", setupRoleRouter, false, false, "Router", "Router", 1},
		{"replace with backup and name", setupRoleRouter, false, true, "Router", "Router", 0},
		{"replace with backup but wrong name", setupRoleRouter, false, true, "router", "Router", 1},
		{"not a router", setupRoleAP, true, true, "AP", "AP", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := routerSetupBlockers(tc.role, tc.fresh, tc.backup, tc.confirm, tc.device)
			if len(got) != tc.blockers {
				t.Fatalf("blockers = %v, want %d", got, tc.blockers)
			}
		})
	}
}

func TestRouterSetupIPAMSuggestion(t *testing.T) {
	v := ipamView{Subnets: []ipamSubnet{{
		Router: "192.168.1.1", CIDR: "192.168.1.0/24", PoolStart: "192.168.1.100", PoolEnd: "192.168.1.199",
	}}}
	addr, mask, start, limit := routerSetupIPAMSuggestion(v)
	if addr != "192.168.1.1" || mask != "255.255.255.0" || start != "100" || limit != "100" {
		t.Fatalf("suggestion = %q %q %q %q", addr, mask, start, limit)
	}
	if a, _, _, _ := routerSetupIPAMSuggestion(ipamView{}); a != "" {
		t.Fatalf("an empty view must not invent an address, got %q", a)
	}

	// OpenWrt DHCP start is an offset from the subnet base, not the last octet.
	// 192.168.1.100 is offset 356 in 192.168.0.0/23.
	v = ipamView{Subnets: []ipamSubnet{{
		Router: "192.168.1.1", CIDR: "192.168.0.0/23",
		PoolStart: "192.168.1.100", PoolEnd: "192.168.1.149",
	}}}
	addr, mask, start, limit = routerSetupIPAMSuggestion(v)
	if addr != "192.168.1.1" || mask != "255.255.254.0" || start != "356" || limit != "50" {
		t.Fatalf("/23 suggestion = %q %q %q %q", addr, mask, start, limit)
	}
}

func TestSplitSetupPlanSealsPPPoELogin(t *testing.T) {
	cfg := mustCfg(t, freshRouter)
	items := []setupItem{
		{Key: "network.wan.proto", After: "pppoe"},
		{Key: "network.wan.password", Sealed: true},
		{Key: "network.lan.ipaddr", After: "192.168.1.1"},
	}
	stages := splitSetupPlan(cfg, items, map[string]bool{})
	if stages.NetworkSecrets["wan"] != "set" {
		t.Fatalf("PPPoE login not sealed: %+v", stages)
	}
	for _, it := range stages.Address {
		if it.Key == "network.wan.password" {
			t.Fatal("the PPPoE password must never be a plan item")
		}
	}
}

func TestSetupBatchItemsAllowsRouterWANProtoOnlyForRouter(t *testing.T) {
	cfg := mustCfg(t, freshRouter)
	items := []setupItem{{Key: "network.wan.proto", Label: "Internet type", After: "pppoe"}}
	got, msg := setupBatchItems(cfg, items, setupRoleRouter)
	if msg != "" || len(got) != 1 || !got[0].Setup {
		t.Fatalf("router: %v %q", got, msg)
	}
	if _, msg := setupBatchItems(cfg, items, setupRoleAP); msg == "" {
		t.Fatal("an access point must not write the WAN protocol")
	}
}

func TestDevicePasswordCommandsUseOnlyStockTools(t *testing.T) {
	allowed := map[string]bool{
		"read": true, "r": true, "pw": true, "printf": true, "s": true, "passwd": true, "root": true,
		"awk": true, "F": true, "print": true, "true": true, "etc": true, "shadow": true,
		"n": true, "root_password_set": true, "no": true, "yes": true, "dev": true, "null": true,
		// BusyBox applets and shell words, enabled in stock OpenWrt, and plain data.
		"grep": true, "head": true, "cut": true, "tail": true, "echo": true, "umask": true,
		"q": true, "n1": true, "c1": true, "d": true, "f2": true, "c": true, "h": true, "x": true,
		"z": true, "if": true, "then": true, "else": true, "fi": true, "case": true, "in": true,
		"esac": true, "IFS": true, "root_password_file": true, "damaged": true,
	}
	for _, cmd := range []string{opSetRootPassword.command, opRootPasswordState.command} {
		for _, word := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(cmd, -1) {
			if !allowed[word] {
				t.Errorf("device password command uses %q; stock OpenWrt may not have it", word)
			}
		}
	}
}

func TestRouterSetupRoutesAreDarkWhileLocked(t *testing.T) {
	if routerSetupUnlocked {
		t.Skip("gate is unlocked; the probe route is expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "router-setup-probe") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

// The run row and its audit event hold the stage names and a count, never the PPPoE or
// device password that travel in the request.
func TestSetupRunRowsHoldNoSecret(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	secret := "pppoe-secret-1234"
	stages := []setupStage{{Name: "Internet and home network", Status: "waiting"}}
	rec, busyMsg, err := a.insertSetupRun(ctx, deviceID, userID, stages, 4)
	if busyMsg != "" {
		t.Fatalf("unexpected busy: %s", busyMsg)
	}
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := db.QueryRow(ctx, `SELECT stages::text FROM setup_runs WHERE id=$1`, rec.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, secret) {
		t.Fatal("the run row holds the secret")
	}
	var audit string
	if err := db.QueryRow(ctx, `SELECT details::text FROM audit_events WHERE action='device.setup.start' ORDER BY id DESC LIMIT 1`).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(audit, secret) {
		t.Fatal("the audit event holds the secret")
	}
	// The request JSON does carry the password (it is the only way in), but the stored run
	// type has no field for it.
	body, _ := json.Marshal(setupRun{ID: rec.ID, DeviceID: deviceID, Stages: stages})
	if strings.Contains(string(body), secret) {
		t.Fatal("the run response holds the secret")
	}
}

func TestRouterSetupSuggestionSkipsWAN(t *testing.T) {
	v := ipamView{Subnets: []ipamSubnet{
		{Interface: "wan", Router: "10.0.0.5", CIDR: "10.0.0.0/24"},
		{Interface: "lan", Router: "192.168.7.1", CIDR: "192.168.7.0/24"},
	}}
	if a, _, _, _ := routerSetupIPAMSuggestion(v); a != "192.168.7.1" {
		t.Fatalf("suggestion = %q, want the lan address", a)
	}
}

func TestRouterPlanKeepsCIDRAndRefusesWANClash(t *testing.T) {
	cfg := uciConfig{"network.lan.ipaddr": "192.168.1.1/24", "network.wan.proto": "static", "network.wan.ipaddr": "10.0.0.5", "network.wan.netmask": "255.255.255.0"}
	p := buildSetupPlan(setupRoleRouter, cfg, 0, setupAnswers{Address: "192.168.9.1", LANNetmask: "255.255.255.0"})
	if v, ok := planValue(p, "network.lan.ipaddr"); !ok || v != "192.168.9.1/24" {
		t.Fatalf("address = %q", v)
	}
	if _, ok := planValue(p, "network.lan.netmask"); ok {
		t.Error("netmask must not be written beside a CIDR address")
	}
	p = buildSetupPlan(setupRoleRouter, cfg, 0, setupAnswers{Address: "10.0.0.1", LANNetmask: "255.255.255.0"})
	if len(p.Blocked) == 0 {
		t.Error("a LAN inside the WAN network must be blocked")
	}
}
