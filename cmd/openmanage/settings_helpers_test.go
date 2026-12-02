package main

import (
	"reflect"
	"testing"
)

func TestBatchGrantObjects(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		fields []settingField
		want   [][]string
	}{
		{
			name:   "no fields",
			fields: nil,
			want:   [][]string{},
		},
		{
			name:   "one config",
			fields: []settingField{{Config: "dhcp"}},
			want:   [][]string{{"dhcp", "read"}, {"dhcp", "write"}},
		},
		{
			name:   "two fields in the same config",
			fields: []settingField{{Config: "wireless"}, {Config: "wireless"}},
			want:   [][]string{{"wireless", "read"}, {"wireless", "write"}},
		},
		{
			name:   "several configs come out sorted by name",
			fields: []settingField{{Config: "wireless"}, {Config: "dhcp"}},
			want:   [][]string{{"dhcp", "read"}, {"dhcp", "write"}, {"wireless", "read"}, {"wireless", "write"}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := batchAllGrantObjects(c.fields, nil); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("batchAllGrantObjects = %v, want %v", got, c.want)
			}
		})
	}
}

func TestTemplateSectionExists(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.guest":  "wifi-iface",
		"wireless.radio0": "wifi-device",
	}
	cases := []struct {
		name    string
		cfg     uciConfig
		section string
		want    bool
	}{
		{"existing section", cfg, "guest", true},
		{"missing section", cfg, "nope", false},
		{"nil map", nil, "guest", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := templateSectionExists(c.cfg, c.section); got != c.want {
				t.Fatalf("templateSectionExists(%v, %q) = %v, want %v", c.cfg, c.section, got, c.want)
			}
		})
	}
}
