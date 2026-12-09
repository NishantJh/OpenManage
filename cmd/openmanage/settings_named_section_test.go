package main

import "testing"

func TestUPnPFieldFindsNamedStockSection(t *testing.T) {
	cfg, err := parseUCIExport("package upnpd\n\nconfig upnpd 'config'\n\toption enabled '0'\n\toption port '5000'\n\nconfig perm_rule\n\toption ext_ports '1024-65535'\n")
	if err != nil {
		t.Fatal(err)
	}
	f, ok := settingsField("upnpd.config.enabled")
	if !ok {
		t.Fatal("field missing")
	}
	items, status, msg := buildConfigBatchItems(cfg, []configBatchInput{{Setting: f.Key, Value: "1"}})
	if status != 0 {
		t.Fatalf("status %d: %s", status, msg)
	}
	if len(items) != 1 || items[0].OldValue != "0" {
		t.Fatalf("items %+v", items)
	}
}

func TestPositionalSectionNotGuessedWhenAmbiguous(t *testing.T) {
	cfg, _ := parseUCIExport("package upnpd\n\nconfig upnpd 'a'\n\toption enabled '0'\n\nconfig upnpd 'b'\n\toption enabled '1'\n")
	f, _ := settingsField("upnpd.config.enabled")
	if _, ok := readSettingFromConfig(cfg, f); ok {
		t.Fatal("must not guess between two sections")
	}
}

func TestAnonymousSectionStillWins(t *testing.T) {
	cfg, _ := parseUCIExport("package upnpd\n\nconfig upnpd\n\toption enabled '1'\n")
	f, _ := settingsField("upnpd.config.enabled")
	if v, ok := readSettingFromConfig(cfg, f); !ok || v != "1" {
		t.Fatalf("got %q %v", v, ok)
	}
}

func TestServiceSettled(t *testing.T) {
	if serviceSettled("start", &statusService{}) {
		t.Fatal("stopped service after start must not be settled")
	}
	if !serviceSettled("start", &statusService{Running: true}) || !serviceSettled("stop", &statusService{}) {
		t.Fatal("settled states")
	}
	if serviceSettled("disable", &statusService{Enabled: true}) {
		t.Fatal("still enabled")
	}
	if !serviceSettled("reload", &statusService{}) || !serviceSettled("start", nil) {
		t.Fatal("reload and unknown settle")
	}
}

func TestInterfaceFieldsListGlobalOptions(t *testing.T) {
	cfg, _ := parseUCIExport("package network\n\nconfig globals 'globals'\n\toption ula_prefix 'fd12:3456:789a::/48'\n\nconfig interface 'lan'\n\toption proto 'static'\n")
	found := map[string]bool{}
	for _, f := range interfaceFields(cfg, "") {
		found[f.Key] = f.Group == "globals" || f.Group == "lan"
	}
	if !found["network.globals.ula_prefix"] || !found["network.globals.steering_flows"] {
		t.Fatalf("global options missing: %v", found)
	}
	cfg2, _ := parseUCIExport("package network\n\nconfig interface 'lan'\n\toption proto 'static'\n")
	for _, f := range interfaceFields(cfg2, "") {
		if f.Group == "globals" {
			t.Fatal("no globals section, no global fields")
		}
	}
}
