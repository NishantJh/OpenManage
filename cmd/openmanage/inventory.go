package main

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// deviceInventory is what a device reports about itself. Empty fields mean "not
// reported" and leave the stored value unchanged.
type deviceInventory struct {
	Model    string
	Firmware string
	// Board, Version and Distribution feed the stored device facts (device-data S2).
	Board        string
	Version      string
	Distribution string
	// MAC is the device's own LAN bridge address (C9), stored in device_facts.
	MAC string
	// Layout is the board.json and LED read of the same session (S14); zero when not read.
	Layout *boardLayout
	// Offload is the hardware/flow offload read of the same session (NO0); nil when not read.
	Offload *offloadRecord
}

// parseSystemBoard reads `ubus call system board` output. Real hardware reports model
// and board_name; containers and some x86 builds report neither.
func parseSystemBoard(output string) deviceInventory {
	var board struct {
		Model     string `json:"model"`
		BoardName string `json:"board_name"`
		Release   struct {
			Distribution string `json:"distribution"`
			Version      string `json:"version"`
			Description  string `json:"description"`
		} `json:"release"`
	}
	if json.Unmarshal([]byte(output), &board) != nil {
		return deviceInventory{}
	}
	inv := deviceInventory{Model: cleanInventoryField(board.Model), Board: cleanInventoryField(board.BoardName),
		Version: cleanInventoryField(board.Release.Version), Distribution: cleanInventoryField(board.Release.Distribution)}
	if inv.Model == "" {
		inv.Model = cleanInventoryField(board.BoardName)
	}
	inv.Firmware = cleanInventoryField(board.Release.Description)
	if inv.Firmware == "" {
		inv.Firmware = cleanInventoryField(strings.TrimSpace(board.Release.Distribution + " " + board.Release.Version))
	}
	return inv
}

// parseBridgeMAC reads the one-line LAN address. A missing or malformed answer is empty, never
// guessed and never a health failure.
func parseBridgeMAC(output string) string {
	f := strings.Fields(output)
	if len(f) == 0 {
		return ""
	}
	mac, ok := normalizeMAC(f[0])
	if !ok {
		return ""
	}
	return mac
}

// inventoryFromResults returns what the system_board and bridge_mac operations reported.
func inventoryFromResults(results []operationResult) deviceInventory {
	inv := deviceInventory{}
	for _, r := range results {
		switch {
		case r.Name == "system_board" && r.Status == "ok":
			inv = parseSystemBoard(r.Output)
		case r.Name == "bridge_mac" && r.Status == "ok":
			inv.MAC = parseBridgeMAC(r.Output)
		}
	}
	return inv
}

// cleanInventoryField drops control characters and caps the value at the same byte
// length the API allows for operator-entered fields.
func cleanInventoryField(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s))
	for len(s) > maxDeviceFieldLength {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return strings.TrimSpace(s)
}
