package main

import "testing"

func managementFixture() uciConfig {
	return uciConfig{
		"network.lan":         "interface",
		"network.lan.proto":   "static",
		"network.lan.ipaddr":  "192.168.1.2",
		"network.lan.netmask": "255.255.255.0",
		"network.lan.gateway": "192.168.1.1",
	}
}

func TestBatchManagementMove(t *testing.T) {
	t.Parallel()
	cfg := managementFixture()
	move := batchManagementMove(cfg, "192.168.1.2", []configBatchItem{
		{Setting: "network.lan.ipaddr", OldValue: "192.168.1.2", NewValue: "192.168.1.3", AddressChange: true, Management: true},
	})
	if move == nil || move.From != "192.168.1.2" || move.To != "192.168.1.3" {
		t.Fatalf("expected a move, got %+v", move)
	}
	if batchManagementMove(cfg, "192.168.1.2", []configBatchItem{
		{Setting: "network.lan.ipaddr", OldValue: "192.168.1.2", NewValue: "192.168.1.2", AddressChange: true, Management: true},
	}) != nil {
		t.Fatal("an unchanged address must not be a move")
	}
	if batchManagementMove(cfg, "192.168.1.2", []configBatchItem{
		{Setting: "network.lan.netmask", OldValue: "255.255.255.0", NewValue: "255.255.0.0", AddressChange: true, Management: true},
	}) != nil {
		t.Fatal("a netmask-only change must not be a move")
	}
	if batchManagementMove(cfg, "10.0.0.2", []configBatchItem{
		{Setting: "network.lan.ipaddr", OldValue: "192.168.1.2", NewValue: "192.168.1.3", AddressChange: true},
	}) != nil {
		t.Fatal("an address on another interface must not be a management move")
	}
}

func TestInterfaceFieldsExposeManagementAddress(t *testing.T) {
	t.Parallel()
	fields := interfaceFields(managementFixture(), "192.168.1.2")
	found := false
	for _, f := range fields {
		if f.Key != "network.lan.ipaddr" {
			continue
		}
		found = true
		if !f.Management || !addressEditableField(f) || batchEditableField(f) {
			t.Fatalf("management address field = %+v", f)
		}
	}
	if !found {
		t.Fatalf("management address field missing: %+v", fields)
	}
}

func TestBatchManagementMoveWithListAddress(t *testing.T) {
	t.Parallel()
	cfg := managementFixture()
	cfg["network.lan.ipaddr"] = "192.168.1.2\n10.0.0.2"
	move := batchManagementMove(cfg, "192.168.1.2", []configBatchItem{
		{Setting: "network.lan.ipaddr", OldValue: "192.168.1.2\n10.0.0.2", NewValue: "192.168.1.3", AddressChange: true, Management: true},
	})
	if move == nil || move.To != "192.168.1.3" {
		t.Fatalf("a list ipaddr alias must still detect the management move: %+v", move)
	}
}

func TestAddressEditableField(t *testing.T) {
	t.Parallel()
	allowed := []string{"network.lan.ipaddr", "network.lan.netmask", "network.lan.gateway", "network.lan.dns"}
	for _, key := range allowed {
		f, ok := settingsField(key)
		if !ok || !addressEditableField(f) {
			t.Errorf("%s should be an address-editable field", key)
		}
	}
	for _, key := range []string{"network.lan.proto", "dropbear.port", "wireless.default_radio0.ssid"} {
		f, ok := settingsField(key)
		if ok && addressEditableField(f) {
			t.Errorf("%s must not be address-editable", key)
		}
	}
}

func TestAddressChangeFlags(t *testing.T) {
	t.Parallel()
	items := []configBatchItem{{Setting: "network.lan.ipaddr", AddressChange: true, Management: true}}
	if !anyAddressChange(items) || !hasManagementChanges(items) {
		t.Fatalf("flags not honoured: %+v", items)
	}
	if anyAddressChange(nil) || hasManagementChanges(nil) {
		t.Fatal("an empty batch must not require a typed name")
	}
}

func TestContainsAddressValueAcceptsPrefixForm(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]bool{
		"192.168.2.3/24":             true,
		"192.168.2.3":                true,
		"10.0.0.2/8\n192.168.2.3/24": true,
		"192.168.2.30/24":            false,
		"":                           false,
	} {
		if containsAddressValue(value, "192.168.2.3") != want {
			t.Fatalf("%q", value)
		}
	}
}
