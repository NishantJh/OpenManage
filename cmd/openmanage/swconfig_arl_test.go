package main

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestParseSwconfigARL(t *testing.T) {
	t.Parallel()
	t.Run("header and entries", func(t *testing.T) {
		text := `Address resolution table
Port 0: MAC 00:11:22:33:44:55 VID 1
Port 1: MAC 66:77:88:99:aa:bb VID 1
`
		got := parseSwconfigARL(text)
		want := []arlEntry{{0, "00:11:22:33:44:55"}, {1, "66:77:88:99:aa:bb"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("parseSwconfigARL = %+v, want %+v", got, want)
		}
	})
	t.Run("lowercase port and age suffix", func(t *testing.T) {
		text := "port 3: mac aa:bb:cc:dd:ee:01 vid 1 age 300\n"
		got := parseSwconfigARL(text)
		if !reflect.DeepEqual(got, []arlEntry{{3, "aa:bb:cc:dd:ee:01"}}) {
			t.Fatalf("parseSwconfigARL = %+v", got)
		}
	})
	t.Run("uppercase MAC is lowercased", func(t *testing.T) {
		text := "Port 2: MAC AA:BB:CC:DD:EE:02 VID 1\n"
		got := parseSwconfigARL(text)
		if len(got) != 1 || got[0].MAC != "aa:bb:cc:dd:ee:02" || got[0].Port != 2 {
			t.Fatalf("parseSwconfigARL = %+v, want the MAC lowercased on port 2", got)
		}
	})
	t.Run("zero and broadcast MACs are skipped", func(t *testing.T) {
		text := "Port 1: MAC 00:00:00:00:00:00 VID 1\nPort 2: MAC ff:ff:ff:ff:ff:ff VID 1\nPort 3: MAC 00:11:22:33:44:03 VID 1\n"
		got := parseSwconfigARL(text)
		if !reflect.DeepEqual(got, []arlEntry{{3, "00:11:22:33:44:03"}}) {
			t.Fatalf("parseSwconfigARL = %+v, want only the real MAC on port 3", got)
		}
	})
	t.Run("malformed and out-of-range lines are skipped", func(t *testing.T) {
		text := `Address resolution table
Port 1: MAC not-a-mac VID 1
Port 99: MAC 00:11:22:33:44:99 VID 1
Port 1 MAC 00:11:22:33:44:55
garbage
Port 4: MAC 00:11:22:33:44:04 VID 1

`
		got := parseSwconfigARL(text)
		if !reflect.DeepEqual(got, []arlEntry{{4, "00:11:22:33:44:04"}}) {
			t.Fatalf("parseSwconfigARL = %+v, want only the valid last line", got)
		}
	})
	t.Run("empty string", func(t *testing.T) {
		if got := parseSwconfigARL(""); got != nil {
			t.Fatalf("parseSwconfigARL(\"\") = %+v, want nil", got)
		}
	})
	t.Run("capped at 1024 entries", func(t *testing.T) {
		var b strings.Builder
		for i := 0; i < 1100; i++ {
			b.WriteString("Port 1: MAC 00:11:22:33:")
			b.WriteString(string(rune('0'+i%10)) + string(rune('0'+(i/10)%10)))
			b.WriteString(":00 VID 1\n")
		}
		got := parseSwconfigARL(b.String())
		if len(got) != maxARLEntries {
			t.Fatalf("parseSwconfigARL gave %d entries, want the cap %d", len(got), maxARLEntries)
		}
	})
}

func TestSwconfigHasARL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		help string
		want bool
	}{
		{"lists arl_table", "switch0: 0.0 (Atheros AR8327)\n\tget_arl_table\n\tget_port_link\n", true},
		{"lists it indented and alone", "usage: swconfig dev <dev> help\n    arl_table\n", true},
		{"case-insensitive", "ARL_TABLE\n", true},
		{"no arl_table", "usage: swconfig dev <dev> get <attribute>\n", false},
		{"similar but different word", "arl_tables are not listed\n", false},
		{"empty", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := swconfigHasARL(c.help); got != c.want {
				t.Fatalf("swconfigHasARL(%q) = %v, want %v", c.help, got, c.want)
			}
		})
	}
}

func TestSwconfigARLCommand(t *testing.T) {
	t.Parallel()
	t.Run("valid names build the command", func(t *testing.T) {
		for _, name := range []string{"switch0", "eth0.1", "mt7530-1", "_x"} {
			cmd, ok := swconfigARLCommand(name)
			if !ok || cmd != "swconfig dev "+name+" get arl_table" {
				t.Fatalf("swconfigARLCommand(%q) = %q, %v", name, cmd, ok)
			}
		}
	})
	t.Run("bad names are refused", func(t *testing.T) {
		for _, name := range []string{"eth0 1", "eth0; reboot", "eth`id`", "$(reboot)", "", strings.Repeat("a", 33)} {
			if cmd, ok := swconfigARLCommand(name); ok || cmd != "" {
				t.Fatalf("swconfigARLCommand(%q) = %q, %v, want refused", name, cmd, ok)
			}
		}
	})
}

func TestSwconfigARLCommandUsesOnlyStockTools(t *testing.T) {
	t.Parallel()
	cmd, ok := swconfigARLCommand("switch0")
	if !ok {
		t.Fatal("the tested switch name was refused")
	}
	allowed := map[string]bool{"swconfig": true, "dev": true, "get": true, "arl_table": true, "switch0": true}
	for _, word := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(cmd, -1) {
		if !allowed[word] {
			t.Errorf("ARL command uses %q; stock OpenWrt may not have it", word)
		}
	}
}
