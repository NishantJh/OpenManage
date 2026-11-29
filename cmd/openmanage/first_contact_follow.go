package main

import (
	"context"
	"errors"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5"
)

// AE3 (docs/handoffs/ext-ao-easy.md): a follow-mode AP keeps a DHCP address that may move.
// After three failed refreshes, try one bounded re-find on the last /24 with the normal
// OpenManage key. The MAC and the pinned host key must both match; a new host key is never
// trusted. No match leaves the device offline and changes nothing.

const followMissesBeforeFind = 3

type followDevice struct {
	ID          string
	Name        string
	Address     string
	AddressMode string
	Misses      int
	MAC         string
	PrivatePEM  []byte
	Fingerprint string
}

// loadFollowDevice reads what a re-find needs. It returns ok=false for a device that is not
// in follow mode or has no stored MAC/key yet.
func (a *app) loadFollowDevice(ctx context.Context, deviceID string) (followDevice, bool, error) {
	var d followDevice
	err := a.db.QueryRow(ctx, `SELECT id::text,name,address,address_mode,follow_misses
		FROM devices WHERE id=$1`, deviceID).
		Scan(&d.ID, &d.Name, &d.Address, &d.AddressMode, &d.Misses)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, false, nil
	}
	if err != nil {
		return d, false, err
	}
	if d.AddressMode != "follow" {
		return d, false, nil
	}
	if err := a.db.QueryRow(ctx, `SELECT mac FROM device_facts WHERE device_id=$1 AND mac <> ''`, deviceID).Scan(&d.MAC); err != nil {
		return d, false, nil
	}
	var ciphertext []byte
	if err := a.db.QueryRow(ctx, `SELECT private_key_ciphertext,host_key_fingerprint
		FROM device_credentials WHERE device_id=$1`, deviceID).Scan(&ciphertext, &d.Fingerprint); err != nil {
		return d, false, nil
	}
	key, err := encryptionKey()
	if err != nil {
		return d, false, err
	}
	plain, _, err := openDeviceKey(key, ciphertext, deviceID)
	if err != nil {
		return d, false, err
	}
	d.PrivatePEM = plain
	return d, true, nil
}

// followDeviceAddress counts a failed refresh and, at the threshold, tries one re-find. It
// returns the new address when it moved.
func (a *app) followDeviceAddress(ctx context.Context, deviceID string) (string, bool) {
	d, ok, err := a.loadFollowDevice(ctx, deviceID)
	if err != nil || !ok {
		return "", false
	}
	defer zeroBytes(d.PrivatePEM)
	if d.Misses+1 < followMissesBeforeFind {
		_, _ = a.db.Exec(ctx, `UPDATE devices SET follow_misses=follow_misses+1 WHERE id=$1`, deviceID)
		return "", false
	}
	// One attempt per threshold; the next three failures may try again.
	_, _ = a.db.Exec(ctx, `UPDATE devices SET follow_misses=0 WHERE id=$1`, deviceID)
	subnet := firstContactSubnetOf(d.Address)
	hosts, err := firstContactScanHosts(subnet)
	if err != nil {
		return "", false
	}
	scanCtx, cancel := context.WithTimeout(ctx, firstContactScanWindow)
	defer cancel()
	for _, host := range hosts {
		if scanCtx.Err() != nil {
			break
		}
		if probeTCP(scanCtx, host, firstContactProbePort, firstContactProbeTimeout) != nil {
			continue
		}
		found, err := firstContactProbe(scanCtx, host, d.PrivatePEM, d.Fingerprint)
		if err != nil || !strings.EqualFold(found.MAC, d.MAC) {
			continue
		}
		if found.Address == "" || found.Address == d.Address {
			return "", false
		}
		if _, err := a.db.Exec(ctx, `UPDATE devices SET address=$2,status='online',follow_misses=0,last_seen_at=NOW(),updated_at=NOW() WHERE id=$1`,
			deviceID, found.Address); err != nil {
			return "", false
		}
		a.auditFirstContact(ctx, "", "device.address_moved", "device", deviceID,
			map[string]any{"from": d.Address, "to": found.Address})
		a.invalidateNetworkState()
		return found.Address, true
	}
	return "", false
}

// firstContactSubnetOf returns the /24 that holds an address, or "" when it is not a private
// IPv4 address.
func firstContactSubnetOf(address string) string {
	ip, err := netip.ParseAddr(strings.TrimSpace(address))
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return ""
	}
	p, err := ip.Prefix(24)
	if err != nil {
		return ""
	}
	return p.String()
}
