package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestQuietRecord(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		category string
		entity   string
		want     bool
	}{
		{"arp neighbour is quiet", "addresses", entityNeigh, true},
		{"lease is not quiet", "addresses", entityLease, false},
		{"same entity in another category is not quiet", "network", entityNeigh, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := quietRecord(c.category, c.entity); got != c.want {
				t.Fatalf("quietRecord(%q, %q) = %v, want %v", c.category, c.entity, got, c.want)
			}
		})
	}
}

func TestVolatileRecord(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		category string
		entity   string
		want     bool
	}{
		{"resources", "device", entityResources, true},
		{"radio state", "wifi", entityRadioUp, true},
		{"health detail", "device", entityHealthDetail, true},
		{"neighbour AP", "wifi", entityNeighbourAP, true},
		{"channel survey", "wifi", entityChanSurvey, true},
		{"port", "network", entityPort, true},
		{"forwarding row", "network", entityForward, true},
		{"arp row", "network", entityARP, true},
		{"live route is a port observation but not volatile", "network", entityLiveRoute, false},
		{"port summary is a port observation but not volatile", "network", entityPortSum, false},
		{"config entity is not volatile", "wifi", "radio", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := volatileRecord(c.category, c.entity); got != c.want {
				t.Fatalf("volatileRecord(%q, %q) = %v, want %v", c.category, c.entity, got, c.want)
			}
		})
	}
}

func TestIsConfigRecord(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		category string
		entity   string
		want     bool
	}{
		{"wifi radio config", "wifi", "radio", true},
		{"device fact", "device", entityDevice, false},
		{"lease observation", "addresses", entityLease, false},
		{"port observation", "network", entityPort, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isConfigRecord(c.category, c.entity); got != c.want {
				t.Fatalf("isConfigRecord(%q, %q) = %v, want %v", c.category, c.entity, got, c.want)
			}
		})
	}
}

func TestRecordID(t *testing.T) {
	t.Parallel()
	const category, entity, key = "wifi", "radio", "radio0"
	want := deviceRecord{Category: category, Entity: entity, Key: key}.id()
	if got := recordID(category, entity, key); got != want {
		t.Fatalf("recordID = %q, want %q", got, want)
	}
	for _, c := range []struct{ name, category, entity, key string }{
		{"category", "network", entity, key},
		{"entity", category, "network", key},
		{"key", category, entity, "radio1"},
	} {
		t.Run("differs when "+c.name+" differs", func(t *testing.T) {
			if got := recordID(c.category, c.entity, c.key); got == want {
				t.Fatalf("recordID(%q, %q, %q) equals %q, want a different id", c.category, c.entity, c.key, want)
			}
		})
	}
}

func TestDefaultIngestSource(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		userID    string
		ownChange bool
		want      string
	}{
		{"own change with a user id", "11111111-1111-1111-1111-111111111111", true, ingestSourceApply},
		{"own change with no user id", "", true, ingestSourceApply},
		{"no user", "", false, ingestSourceScheduled},
		{"user read", "11111111-1111-1111-1111-111111111111", false, ingestSourceManual},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := defaultIngestSource(c.userID, c.ownChange); got != c.want {
				t.Fatalf("defaultIngestSource(%q, %v) = %q, want %q", c.userID, c.ownChange, got, c.want)
			}
		})
	}
}

func TestStoreErrClass(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"postgresql error", &pgconn.PgError{Code: "23505"}, "database error 23505"},
		{"deadline exceeded", context.DeadlineExceeded, "timed out"},
		{"canceled", context.Canceled, "timed out"},
		{"wrapped deadline exceeded", fmt.Errorf("store failed: %w", context.DeadlineExceeded), "timed out"},
		{"wrapped canceled", fmt.Errorf("store failed: %w", context.Canceled), "timed out"},
		{"other error", errors.New("connection refused"), "other error"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := storeErrClass(c.err); got != c.want {
				t.Fatalf("storeErrClass(%v) = %q, want %q", c.err, got, c.want)
			}
		})
	}
}

func TestCapFirst(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"one letter", "a", "A"},
		{"already capital", "Address pool lan", "Address pool lan"},
		{"leading digit is unchanged", "5 GHz radio", "5 GHz radio"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := capFirst(c.in); got != c.want {
				t.Fatalf("capFirst(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestRecordLabel(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		rec  deviceRecord
		want string
	}{
		{"wifi network with ssid", deviceRecord{Category: "wifi", Entity: "network on AP", Key: "default_radio0", Fields: map[string]string{"ssid": "HomeWiFi"}}, "Wi-Fi network HomeWiFi"},
		{"wifi network without ssid", deviceRecord{Category: "wifi", Entity: "network on AP", Key: "default_radio0", Fields: map[string]string{}}, "setting default_radio0"},
		{"radio with band", deviceRecord{Category: "wifi", Entity: "radio", Key: "radio0", Fields: map[string]string{"band": "5g"}}, "5 GHz radio"},
		{"radio without band", deviceRecord{Category: "wifi", Entity: "radio", Key: "radio0", Fields: map[string]string{}}, "radio radio0"},
		{"interface", deviceRecord{Category: "network", Entity: "interface", Key: "lan", Fields: map[string]string{}}, "network interface lan"},
		{"vlan", deviceRecord{Category: "network", Entity: "VLAN", Key: "br-lan.10", Fields: map[string]string{}}, "VLAN br-lan.10"},
		{"route", deviceRecord{Category: "network", Entity: "route", Key: "default", Fields: map[string]string{}}, "route default"},
		{"address pool", deviceRecord{Category: "addresses", Entity: "subnet", Key: "192.168.1.0/24", Fields: map[string]string{}}, "address pool 192.168.1.0/24"},
		{"reservation with name", deviceRecord{Category: "addresses", Entity: "reservation", Key: "aa:bb:cc:dd:ee:ff", Fields: map[string]string{"name": "printer"}}, "address reservation printer"},
		{"reservation without name", deviceRecord{Category: "addresses", Entity: "reservation", Key: "aa:bb:cc:dd:ee:ff", Fields: map[string]string{}}, "address reservation aa:bb:cc:dd:ee:ff"},
		{"firewall zone", deviceRecord{Category: "firewall", Entity: "zone", Key: "wan", Fields: map[string]string{}}, "firewall zone wan"},
		{"firewall forwarding", deviceRecord{Category: "firewall", Entity: "forwarding", Key: "lan_to_wan", Fields: map[string]string{}}, "firewall forwarding lan_to_wan"},
		{"firewall rule", deviceRecord{Category: "firewall", Entity: "rule", Key: "allow_dns", Fields: map[string]string{}}, "firewall rule allow_dns"},
		{"port forward", deviceRecord{Category: "firewall", Entity: "redirect", Key: "web", Fields: map[string]string{}}, "port forward web"},
		{"system settings", deviceRecord{Category: "system", Entity: "settings", Key: "system", Fields: map[string]string{}}, "system settings"},
		{"device details", deviceRecord{Category: "device", Entity: "device", Key: "device", Fields: map[string]string{}}, "device details"},
		{"package", deviceRecord{Category: "device", Entity: "package", Key: "dnsmasq", Fields: map[string]string{}}, "package dnsmasq"},
		{"unknown category", deviceRecord{Category: "other", Entity: "uci section", Key: "custom.section", Fields: map[string]string{}}, "setting custom.section"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := recordLabel(c.rec); got != c.want {
				t.Fatalf("recordLabel(%+v) = %q, want %q", c.rec, got, c.want)
			}
		})
	}
}

func TestConfigCheckDetail(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		reason string
		want   string
	}{
		{"no tool", configCheckNoTool, "This device has no sha256sum or md5sum tool, so OpenManage cannot notice settings changed outside OpenManage. Standard OpenWrt has both; install one on the device."},
		{"no files", configCheckNoFiles, "OpenManage found no settings files in /etc/config on this device, so it cannot notice settings changed outside OpenManage."},
		{"export failed", configCheckExportFailed, "The settings on this device changed, but OpenManage could not read them. It tries again at the next check."},
		{"store failed", configCheckStoreFailed, "The settings on this device changed, but OpenManage could not save what it read. It tries again at the next check."},
		{"unknown reason", "something_new", "The check for settings changed outside OpenManage did not work on the last try. It tries again at the next check."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := configCheckDetail(c.reason); got != c.want {
				t.Fatalf("configCheckDetail(%q) = %q, want %q", c.reason, got, c.want)
			}
		})
	}
}

func TestCleanRecords(t *testing.T) {
	t.Parallel()
	t.Run("invalid utf-8 and NUL are replaced in key and field value", func(t *testing.T) {
		recs := []deviceRecord{
			{Category: "wifi", Entity: "radio", Key: "bad\xffkey", Fields: map[string]string{"ssid": "clean"}},
			{Category: "wifi", Entity: "radio", Key: "nul\x00key", Fields: map[string]string{"note": "bad\xffvalue", "nul": "a\x00b"}},
		}
		cleanRecords(recs)
		if k := recs[0].Key; k != "bad\ufffdkey" {
			t.Fatalf("invalid utf-8 in key = %q, want %q with U+FFFD", k, "bad\ufffdkey")
		}
		if k := recs[1].Key; k != "nul\ufffdkey" {
			t.Fatalf("NUL in key = %q, want %q with U+FFFD", k, "nul\ufffdkey")
		}
		if v := recs[1].Fields["note"]; v != "bad\ufffdvalue" {
			t.Fatalf("invalid utf-8 in field value = %q, want %q with U+FFFD", v, "bad\ufffdvalue")
		}
		if v := recs[1].Fields["nul"]; v != "a\ufffdb" {
			t.Fatalf("NUL in field value = %q, want %q with U+FFFD", v, "a\ufffdb")
		}
	})
	t.Run("clean values are left as the same string", func(t *testing.T) {
		const key, value = "radio0", "Home WiFi ünïcode"
		recs := []deviceRecord{{Category: "wifi", Entity: "radio", Key: key, Fields: map[string]string{"ssid": value}}}
		cleanRecords(recs)
		if recs[0].Key != key || recs[0].Fields["ssid"] != value {
			t.Fatalf("clean record was changed: key %q ssid %q", recs[0].Key, recs[0].Fields["ssid"])
		}
	})
	t.Run("nil fields map does not panic", func(t *testing.T) {
		recs := []deviceRecord{{Category: "wifi", Entity: "radio", Key: "radio0", Fields: nil}}
		cleanRecords(recs)
		if recs[0].Fields != nil {
			t.Fatalf("nil fields map became %v, want nil", recs[0].Fields)
		}
	})
	t.Run("empty input", func(t *testing.T) {
		cleanRecords(nil)
		cleanRecords([]deviceRecord{})
	})
}
