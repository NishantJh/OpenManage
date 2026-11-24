package main

import (
	"context"
	"encoding/json"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Device-data slice S14 (docs/device-data.md 9.3): board facts. The poll and Refresh read
// /etc/board.json and /sys/class/leds in the session they already hold (no extra SSH session)
// and store `device / board` and `device / led` records. capabilities() derives what the
// device can do from stored records only; there is no hand-made board table. Read-only.

const (
	entityBoard = "board"
	entityLED   = "led"

	switchDSA      = "dsa"
	switchSwconfig = "swconfig"
	switchNone     = "none"
)

// boardFactsOperation prints /etc/board.json and one line per LED (name|trigger|brightness).
// Every word is a shell builtin or the stock BusyBox `cat` (checked by the word-list test).
var boardFactsOperation = operation{
	Name: "board_facts", Label: "Board layout", Class: operationRead, Roles: readOnlyRoles,
	Timeout: healthCheckTimeout, OutputLimit: 32 * 1024, Audit: auditBestEffort,
	command: `echo @@board; cat /etc/board.json
echo @@leds; for d in /sys/class/leds/*; do if [ -e "$d/trigger" ]; then echo "${d##*/}|$(cat "$d/trigger")|$(cat "$d/brightness")"; fi; done
true`,
}

type boardLED struct {
	Name, Role, Trigger, Brightness string
	InBoard                         bool
}

// boardLayout is what one read of a device's board description found.
type boardLayout struct {
	Known       bool
	SwitchKind  string
	SwitchName  string
	CPUPort     string
	LANPorts    []string
	WANPorts    []string
	ModelID     string
	LEDs        []boardLED
	switchPorts int
}

var dsaPortName = regexp.MustCompile(`^(eth|en)[a-z0-9]*$`)

// parseBoardFacts reads boardFactsOperation output. Untrusted input: any shape that does not
// parse leaves Known false, so nothing is stored.
func parseBoardFacts(out string) boardLayout {
	boardText, ledText, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(out), "@@board"), "@@leds")
	var bj struct {
		Model struct {
			ID string `json:"id"`
		} `json:"model"`
		Switch map[string]struct {
			Ports []struct {
				Num    int    `json:"num"`
				Role   string `json:"role"`
				Device string `json:"device"`
			} `json:"ports"`
		} `json:"switch"`
		Network map[string]struct {
			Ports  []string `json:"ports"`
			Device string   `json:"device"`
		} `json:"network"`
		LED map[string]struct {
			Name  string `json:"name"`
			Sysfs string `json:"sysfs"`
		} `json:"led"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(boardText)), &bj) != nil {
		return boardLayout{}
	}
	l := boardLayout{Known: true, SwitchKind: switchNone, ModelID: cleanInventoryField(bj.Model.ID)}
	lan, wan := bj.Network["lan"], bj.Network["wan"]
	l.LANPorts, l.WANPorts = cleanPortList(lan.Ports), cleanPortList(append([]string{wan.Device}, bj.Network["wan"].Ports...))
	if len(l.LANPorts) == 0 && lan.Device != "" {
		l.LANPorts = cleanPortList([]string{lan.Device})
	}
	if len(bj.Switch) > 0 {
		names := make([]string, 0, len(bj.Switch))
		for n := range bj.Switch {
			names = append(names, n)
		}
		sort.Strings(names)
		l.SwitchKind, l.SwitchName = switchSwconfig, cleanInventoryField(names[0])
		for _, p := range bj.Switch[names[0]].Ports {
			l.switchPorts++
			if p.Role == "cpu" {
				l.CPUPort = strconv.Itoa(p.Num)
			}
		}
	} else {
		for _, p := range l.LANPorts {
			if !dsaPortName.MatchString(p) {
				l.SwitchKind = switchDSA
			}
		}
	}
	bjLED := map[string]string{} // sysfs name -> role from the board.json key
	for key, v := range bj.LED {
		if v.Sysfs != "" {
			bjLED[v.Sysfs] = strings.TrimPrefix(key, "led_")
		}
	}
	for _, line := range strings.Split(ledText, "\n") {
		parts := strings.Split(strings.TrimSpace(line), "|")
		if len(parts) != 3 || parts[0] == "" || len(l.LEDs) >= 64 {
			continue
		}
		role, inBoard := bjLED[parts[0]]
		if !inBoard {
			role = ledRoleFromName(parts[0])
		}
		l.LEDs = append(l.LEDs, boardLED{Name: cleanInventoryField(parts[0]), Role: cleanInventoryField(role),
			Trigger: selectedTrigger(parts[1]), Brightness: cleanInventoryField(parts[2]), InBoard: inBoard})
	}
	return l
}

func cleanPortList(in []string) []string {
	var out []string
	for _, p := range in {
		if p = cleanInventoryField(p); p != "" && len(out) < 32 {
			out = append(out, p)
		}
	}
	return out
}

// selectedTrigger returns the bracketed word of a sysfs trigger list ("none [timer] heartbeat").
func selectedTrigger(s string) string {
	i, j := strings.Index(s, "["), strings.Index(s, "]")
	if i >= 0 && j > i {
		return cleanInventoryField(s[i+1 : j])
	}
	return cleanInventoryField(s)
}

func ledRoleFromName(name string) string {
	n := strings.ToLower(name)
	for _, m := range []struct{ word, role string }{{"wlan", "wifi"}, {"wifi", "wifi"}, {"lan", "port"}, {"wan", "port"}, {"port", "port"},
		{"boot", "boot"}, {"power", "running"}, {"status", "running"}, {"run", "running"}} {
		if strings.Contains(n, m.word) {
			return m.role
		}
	}
	return "other"
}

func boardRecords(l boardLayout) []deviceRecord {
	if !l.Known {
		return nil
	}
	f := map[string]string{"switch_kind": l.SwitchKind, "lan_ports": strings.Join(l.LANPorts, " "), "wan_ports": strings.Join(l.WANPorts, " ")}
	put(f, "switch_name", l.SwitchName)
	put(f, "cpu_port", l.CPUPort)
	put(f, "model_id", l.ModelID)
	recs := []deviceRecord{{Category: "device", Entity: entityBoard, Key: "board", Fields: f}}
	for _, led := range l.LEDs {
		recs = append(recs, deviceRecord{Category: "device", Entity: entityLED, Key: led.Name, Fields: map[string]string{
			"role": led.Role, "trigger": led.Trigger, "brightness": led.Brightness, "in_board_json": strconv.FormatBool(led.InBoard)}})
	}
	return recs
}

// ingestBoardFacts stores a board read. The board and LED records are replaced as a set; an
// unknown read (old firmware, no board.json) keeps what an earlier read stored.
func (a *app) ingestBoardFacts(ctx context.Context, source, deviceID string, l boardLayout) {
	recs := boardRecords(l)
	if len(recs) == 0 {
		return
	}
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	w := recordWrite{Records: recs, Changes: true, Replace: func(c, e string) bool {
		return c == "device" && (e == entityBoard || e == entityLED)
	}}
	if err := a.ingestRecords(ictx, source, deviceID, w); err != nil {
		log.Printf("board facts could not be stored for device %s", deviceID)
	}
}

// deviceCapabilities is derived, never stored (docs/device-data.md 9.2 rule 5).
type deviceCapabilities struct {
	// SwitchKnown is false until a board read is stored: readers fall back to their old detection.
	SwitchKnown bool     `json:"switch_known"`
	SwitchKind  string   `json:"switch_kind,omitempty"`
	LocateLED   string   `json:"locate_led,omitempty"`
	Bands       []string `json:"bands"`
	FullWpad    bool     `json:"full_wpad"`
	WpadKnown   bool     `json:"wpad_known"`
	// HostapdUtils is true when hostapd-utils (hostapd_cli) is installed; only meaningful when WpadKnown.
	HostapdUtils bool `json:"hostapd_utils"`
}

// capabilities derives what a device can do from its stored records. Pure.
func capabilities(recs []deviceRecord) deviceCapabilities {
	c := deviceCapabilities{Bands: []string{}}
	seen := map[string]bool{}
	var led, runLED string
	for _, r := range recs {
		switch {
		case r.Category == "device" && r.Entity == entityBoard:
			c.SwitchKnown, c.SwitchKind = true, r.Fields["switch_kind"]
		case r.Category == "device" && r.Entity == entityLED:
			if r.Fields["role"] == "running" && (runLED == "" || r.Key < runLED) {
				runLED = r.Key
			}
			if led == "" || r.Key < led {
				led = r.Key
			}
		case r.Category == "wifi" && r.Entity == "radio":
			if b := r.Fields["band"]; b != "" && !seen[b] {
				seen[b] = true
				c.Bands = append(c.Bands, b)
			}
		case r.Category == "device" && r.Entity == entityPackage:
			if strings.HasPrefix(r.Key, "wpad") || strings.HasPrefix(r.Key, "hostapd") {
				c.WpadKnown = true
				if r.Key == "hostapd-utils" {
					c.HostapdUtils = true
				}
				if r.Key == "wpad" || r.Key == "wpad-openssl" || r.Key == "wpad-wolfssl" || r.Key == "wpad-mbedtls" {
					c.FullWpad = true
				}
			}
		}
	}
	sort.Strings(c.Bands)
	if runLED != "" {
		c.LocateLED = runLED
	} else {
		c.LocateLED = led
	}
	return c
}

// loadCapabilities reads one device's stored records through the one record reader.
func (a *app) loadCapabilities(ctx context.Context, deviceID string) (deviceCapabilities, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return deviceCapabilities{}, err
	}
	defer tx.Rollback(ctx)
	recs, err := loadDeviceRecords(ctx, tx, deviceID, func(c, e string) bool {
		return c == "device" && (e == entityBoard || e == entityLED || e == entityPackage) || c == "wifi" && e == "radio"
	})
	if err != nil {
		return deviceCapabilities{}, err
	}
	return capabilities(recs), nil
}
