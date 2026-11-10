package main

import (
	"context"
	"net"
	"time"
)

// Management-address changes (pillar 7, W1). The batch engine writes the new address with
// the usual 60-second rollback, then reconnects at the new address over the pinned host key.
// Only a verified read-back is confirmed; the inventory address is updated after that. If
// the new address cannot be reached, rpcd's timer restores the old configuration and the
// stored address is left alone.

type managementMove struct {
	From string
	To   string
}

// batchManagementMove returns the move when a batch changes the ipaddr of the interface
// that currently carries devices.address. Changes to other options on that interface keep
// the address, and address changes on other interfaces are not management moves.
func batchManagementMove(cfg uciConfig, deviceAddress string, items []configBatchItem) *managementMove {
	if deviceAddress == "" {
		return nil
	}
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "network" || f.Option != "ipaddr" {
			continue
		}
		current, exists := readSettingFromConfig(cfg, f)
		if !exists || current != deviceAddress {
			continue
		}
		if item.NewValue == "" || item.NewValue == deviceAddress {
			return nil
		}
		return &managementMove{From: deviceAddress, To: item.NewValue}
	}
	return nil
}

// probeManagementAddress refuses a move when another device already answers at the new
// address. The same device answering there (multi-homed or already moved) is fine because
// openDeviceSession checks the pinned host key.
func (a *app) probeManagementAddress(ctx context.Context, target deviceTarget, address string) string {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(address, "22"), 2*time.Second)
	if err != nil {
		return ""
	}
	conn.Close()
	moved := target
	moved.Address = address
	session, err := openDeviceSession(ctx, moved, changeStepTimeout)
	if err != nil {
		return "another device already answers at " + address
	}
	session.Close()
	return ""
}

// openSessionAtAddress retries while the interface settles. The caller keeps the whole
// attempt inside the rollback window.
func openSessionAtAddress(ctx context.Context, target deviceTarget, address string, attempts int) (*deviceSession, error) {
	moved := target
	moved.Address = address
	var err error
	for i := 0; i < attempts; i++ {
		var session *deviceSession
		if session, err = openDeviceSession(ctx, moved, changeStepTimeout); err == nil {
			return session, nil
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(2 * time.Second):
		}
	}
	return nil, err
}

func (a *app) auditAddressChange(ctx context.Context, userID, deviceID, from, to string) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if insertAuditEvent(ctx, tx, userID, "device.address_change", "device", deviceID,
		map[string]any{"from": from, "to": to}) == nil {
		_ = tx.Commit(ctx)
	}
}
