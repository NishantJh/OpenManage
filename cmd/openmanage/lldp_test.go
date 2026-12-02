package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const lldpOnePeer = `{
  "lldp": {
    "interface": {
      "eth0": {
        "via": "LLDP",
        "chassis": {
          "router-2": {
            "id": {"type": "mac", "value": "AA:BB:CC:DD:EE:01"},
            "name": "router-2",
            "mgmt-ip": "192.168.1.2"
          }
        },
        "port": {"id": {"type": "ifname", "value": "lan1"}, "descr": "lan1"}
      }
    }
  }
}`

const lldpTwoPeers = `{
  "lldp": {
    "interface": [
      {
        "eth0": {
          "chassis": {"hall-ap": {"id": {"type": "mac", "value": "00:11:22:33:44:01"}}},
          "port": {"id": {"type": "ifname", "value": "1"}, "descr": "WAN"}
        }
      },
      {
        "eth1": {
          "chassis": [
            {"switch-a": {"id": {"type": "local", "value": "switch-a"}}},
            {"switch-b": {"id": {"type": "mac", "value": "00:11:22:33:44:02"}}}
          ],
          "port": {"id": {"type": "ifname", "value": "24"}, "descr": "uplink"}
        }
      }
    ]
  }
}`

func TestParseLLDPNeighbours(t *testing.T) {
	t.Parallel()
	t.Run("one peer, object shape", func(t *testing.T) {
		got := parseLLDPNeighbours(lldpOnePeer)
		if len(got) != 1 {
			t.Fatalf("peers = %+v, want one", got)
		}
		p := got[0]
		if p.LocalPort != "eth0" || p.ChassisName != "router-2" || p.ChassisIDType != "mac" ||
			p.ChassisID != "aa:bb:cc:dd:ee:01" || p.PortID != "lan1" || p.PortDescr != "lan1" {
			t.Fatalf("peer = %+v", p)
		}
		if len(p.Macs) != 1 || p.Macs[0] != "aa:bb:cc:dd:ee:01" {
			t.Fatalf("Macs = %v, want the lowercase chassis MAC", p.Macs)
		}
	})
	t.Run("two peers, array shapes for interface and chassis", func(t *testing.T) {
		got := parseLLDPNeighbours(lldpTwoPeers)
		if len(got) != 3 {
			t.Fatalf("peers = %+v, want 3 (one on eth0, two chassis on eth1)", got)
		}
		if got[0].LocalPort != "eth0" || got[0].PortDescr != "WAN" {
			t.Fatalf("first peer = %+v", got[0])
		}
		if got[1].ChassisIDType != "local" || len(got[1].Macs) != 0 {
			t.Fatalf("name-only chassis peer = %+v, want no MACs", got[1])
		}
		if got[2].ChassisID != "00:11:22:33:44:02" || got[2].PortID != "24" {
			t.Fatalf("second chassis peer = %+v", got[2])
		}
	})
	t.Run("a chassis id of another type never gives a MAC", func(t *testing.T) {
		got := parseLLDPNeighbours(`{"lldp":{"interface":{"eth0":{"chassis":{"s":{"id":{"type":"local","value":"AA:BB:CC:DD:EE:03"}}},"port":{"id":{"type":"ifname","value":"1"}}}}}}`)
		if len(got) != 1 || len(got[0].Macs) != 0 {
			t.Fatalf("peers = %+v, want no MACs for a non-mac chassis id", got)
		}
	})
	t.Run("a MAC management address is kept", func(t *testing.T) {
		got := parseLLDPNeighbours(`{"lldp":{"interface":{"eth0":{"chassis":{"s":{"id":{"type":"local","value":"s"},"mgmt-ip":"AA:BB:CC:DD:EE:04"}},"port":{"id":{"type":"ifname","value":"1"}}}}}}`)
		if len(got) != 1 || len(got[0].Macs) != 1 || got[0].Macs[0] != "aa:bb:cc:dd:ee:04" {
			t.Fatalf("peers = %+v, want the management MAC", got)
		}
	})
	t.Run("odd shapes do not panic", func(t *testing.T) {
		for _, text := range []string{
			`{}`,
			`{"lldp":{}}`,
			`{"lldp":{"interface":"garbage"}}`,
			`{"lldp":{"interface":{"eth0":"garbage"}}}`,
			`{"lldp":{"interface":{"eth0":{"chassis":"garbage","port":"garbage"}}}}`,
			`{"lldp":{"interface":{"eth0":{"chassis":{"s":"garbage"}}}}}`,
			`{"lldp":{"interface":[null,"x",{"eth0":{"port":null}}]}}`,
			`{"lldp":{"interface":{"eth0":{"chassis":{"s":{"id":"not-an-object"}}}}}}`,
		} {
			_ = parseLLDPNeighbours(text)
		}
	})
	t.Run("empty and invalid input", func(t *testing.T) {
		if got := parseLLDPNeighbours(""); got != nil {
			t.Fatalf("empty input gave %+v, want nil", got)
		}
		if got := parseLLDPNeighbours("{not json"); got != nil {
			t.Fatalf("invalid JSON gave %+v, want nil", got)
		}
	})
	t.Run("capped at 256 peers", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(`{"lldp":{"interface":[`)
		for i := 0; i < 300; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"eth0":{"chassis":{"s":`)
			b.WriteString(`{"id":{"type":"mac","value":"00:11:22:33:44:55"}}`)
			b.WriteString(`},"port":{"id":{"type":"ifname","value":"1"}}}}`)
		}
		b.WriteString(`]}}`)
		if got := parseLLDPNeighbours(b.String()); len(got) != maxLLDPPeers {
			t.Fatalf("peers = %d, want the cap %d", len(got), maxLLDPPeers)
		}
	})
	t.Run("text fields are cleaned and capped at 128 runes", func(t *testing.T) {
		long := strings.Repeat("ä", 200)
		doc := map[string]any{"lldp": map[string]any{"interface": map[string]any{
			"eth0": map[string]any{
				"chassis": map[string]any{"s": map[string]any{"id": map[string]any{"type": "mac", "value": "00:11:22:33:44:55"}}},
				"port":    map[string]any{"id": map[string]any{"type": "ifname", "value": "1"}, "descr": "bad\x00text"},
			},
		}}}
		raw, _ := json.Marshal(doc)
		got := parseLLDPNeighbours(string(raw))
		if len(got) != 1 || got[0].PortDescr != "bad\ufffdtext" {
			t.Fatalf("cleaned descr = %q, want the NUL replaced", got[0].PortDescr)
		}
		if p := lldpText(long); len([]rune(p)) != maxLLDPRunes {
			t.Fatalf("capped length = %d runes, want %d", len([]rune(p)), maxLLDPRunes)
		}
	})
}

func TestMatchLLDPPeer(t *testing.T) {
	t.Parallel()
	known := map[string]string{
		"aa:bb:cc:dd:ee:01": "device-1",
		"aa:bb:cc:dd:ee:02": "device-2",
		"aa:bb:cc:dd:ee:03": "device-1",
	}
	cases := []struct {
		name string
		peer lldpPeer
		want string
		ok   bool
	}{
		{"match on the bridge MAC", lldpPeer{Macs: []string{"aa:bb:cc:dd:ee:01"}}, "device-1", true},
		{"match on the second MAC only", lldpPeer{Macs: []string{"00:00:00:00:00:99", "aa:bb:cc:dd:ee:02"}}, "device-2", true},
		{"chassis-ID-only name never matches", lldpPeer{ChassisName: "aa:bb:cc:dd:ee:01", Macs: nil}, "", false},
		{"a non-MAC chassis id never matches", lldpPeer{ChassisID: "switch-a", ChassisIDType: "local"}, "", false},
		{"ambiguous MACs give false", lldpPeer{Macs: []string{"aa:bb:cc:dd:ee:01", "aa:bb:cc:dd:ee:02"}}, "", false},
		{"two MACs on one device still match", lldpPeer{Macs: []string{"aa:bb:cc:dd:ee:01", "aa:bb:cc:dd:ee:03"}}, "device-1", true},
		{"upper-case MACs match", lldpPeer{Macs: []string{"AA:BB:CC:DD:EE:02"}}, "device-2", true},
		{"no known MAC", lldpPeer{Macs: []string{"11:11:11:11:11:11"}}, "", false},
		{"empty peer", lldpPeer{}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id, ok := matchLLDPPeer(c.peer, known)
			if id != c.want || ok != c.ok {
				t.Fatalf("matchLLDPPeer = (%q, %v), want (%q, %v)", id, ok, c.want, c.ok)
			}
		})
	}
}
