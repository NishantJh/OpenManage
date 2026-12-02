package main

import (
	"context"
	"errors"
	"log"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// AE3 (docs/handoffs/ext-ao-easy.md): a follow-mode AP keeps a DHCP address that may move.
// After three failed refreshes, try one bounded re-find on the last /24 with the normal
// OpenManage key. The MAC and the pinned host key must both match; a new host key is never
// trusted. No match leaves the device offline and changes nothing.

const followMissesBeforeFind = 3

var followHostKeyCheckActivity = operation{Label: "Verify follow device host key", Class: operationRead}

type followDevice struct {
	ID          string
	Name        string
	Address     string
	Status      string
	AddressMode string
	Misses      int
	MAC         string
	PrivatePEM  []byte
	Fingerprint string
}

// startFollowDeviceAddress launches at most one background AE3 re-find per device with a full
// 90 s scan window so refreshDeviceWith returns immediately.
func (a *app) startFollowDeviceAddress(deviceID string) {
	if a.db == nil && (a.firstContactDeps == nil || a.firstContactDeps.loadFollow == nil) {
		return
	}
	a.followMu.Lock()
	if a.followInFlight == nil {
		a.followInFlight = map[string]bool{}
	}
	if a.followInFlight[deviceID] {
		a.followMu.Unlock()
		return
	}
	a.followInFlight[deviceID] = true
	a.followWG.Add(1)
	a.followMu.Unlock()
	go func() {
		defer a.followWG.Done()
		defer func() {
			a.followMu.Lock()
			delete(a.followInFlight, deviceID)
			a.followMu.Unlock()
		}()
		fctx, cancel := context.WithTimeout(context.Background(), firstContactScanWindow)
		defer cancel()
		a.followDeviceAddress(fctx, deviceID)
	}()
}

func (a *app) clearFollowMisses(ctx context.Context, deviceID string) {
	if a.firstContactDeps != nil && a.firstContactDeps.resetFollowMiss != nil {
		_ = a.firstContactDeps.resetFollowMiss(ctx, deviceID)
		return
	}
	if a.db == nil {
		return
	}
	_, _ = a.db.Exec(ctx, `UPDATE devices SET follow_misses=0 WHERE id=$1 AND address_mode='follow' AND follow_misses <> 0`, deviceID)
}

// loadFollowDevice reads what a re-find needs. It returns ok=false for a device that is not
// in follow mode or has no stored MAC/key yet.
func (a *app) loadFollowDevice(ctx context.Context, deviceID string) (followDevice, bool, error) {
	if a.db == nil {
		return followDevice{}, false, nil
	}
	var d followDevice
	err := a.db.QueryRow(ctx, `SELECT id::text,name,address,status,address_mode,follow_misses
		FROM devices WHERE id=$1`, deviceID).
		Scan(&d.ID, &d.Name, &d.Address, &d.Status, &d.AddressMode, &d.Misses)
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
	d, ok, err := a.fcLoadFollowDevice(ctx, deviceID)
	if err != nil || !ok {
		return "", false
	}
	defer zeroBytes(d.PrivatePEM)
	if d.Misses+1 < followMissesBeforeFind {
		_ = a.fcIncrementFollowMiss(ctx, deviceID)
		return "", false
	}
	// One attempt per threshold; the next three failures may try again.
	_ = a.fcResetFollowMisses(ctx, deviceID)
	subnet := firstContactSubnetOf(d.Address)
	hosts, err := firstContactScanHosts(subnet)
	if err != nil {
		return "", false
	}
	scanCtx, cancel := context.WithTimeout(ctx, firstContactScanWindow)
	defer cancel()
	deadline := a.fcNow().Add(firstContactScanWindow)
	for _, host := range hosts {
		if scanCtx.Err() != nil || !a.fcNow().Before(deadline) {
			break
		}
		hostPort, reachable := a.fcTargetAddr(host)
		if !reachable || probeTCPAddr(scanCtx, hostPort, firstContactProbeTimeout) != nil {
			if !a.fcSleep(scanCtx, a.fcScanPace()) {
				break
			}
			continue
		}
		found, err := firstContactProbeAt(scanCtx, host, hostPort, d.PrivatePEM, d.Fingerprint)
		if errors.Is(err, errHostKeyMismatch) {
			// Check whether the host at hostPort has our stored MAC with a changed SSH host key.
			// Never auto-trust or update the pinned fingerprint or address; raise the warning.
			if cand, cerr := firstContactProbeAt(scanCtx, host, hostPort, d.PrivatePEM, ""); cerr == nil && strings.EqualFold(cand.MAC, d.MAC) {
				a.fcRecordHostKeyWarning(scanCtx, d, cand)
				return "", false
			}
			if !a.fcSleep(scanCtx, a.fcScanPace()) {
				break
			}
			continue
		}
		if err != nil || !strings.EqualFold(found.MAC, d.MAC) {
			if !a.fcSleep(scanCtx, a.fcScanPace()) {
				break
			}
			continue
		}
		if found.Address == "" || found.Address == d.Address {
			return "", false
		}
		if !a.fcApplyFollowMove(scanCtx, d, found.Address) {
			return "", false
		}
		return found.Address, true
	}
	return "", false
}

func (a *app) applyFollowAddressMove(ctx context.Context, d followDevice, newAddress string) bool {
	if a.db == nil {
		return false
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return false
	}
	defer tx.Rollback(ctx)
	if err := claimDeviceAddress(ctx, tx, newAddress); err != nil {
		if errors.Is(err, errDeviceAddressTaken) {
			log.Printf("follow: device %s (%s) found at %s, which another device already uses; skipping address update",
				d.ID, maskMAC(d.MAC), newAddress)
		}
		return false
	}
	if _, err := bumpIfStatusChanges(ctx, tx, d.ID, "online"); err != nil {
		return false
	}
	if _, err := tx.Exec(ctx, `UPDATE devices SET address=$2,status='online',follow_misses=0,last_seen_at=NOW(),updated_at=NOW() WHERE id=$1`,
		d.ID, newAddress); err != nil {
		return false
	}
	if err := insertAuditEvent(ctx, tx, "", "device.address_moved", "device", d.ID,
		map[string]any{"from": d.Address, "to": newAddress}); err != nil {
		return false
	}
	if err := tx.Commit(ctx); err != nil {
		return false
	}
	a.invalidateNetworkState()
	return true
}

func (a *app) recordFollowHostKeyWarning(ctx context.Context, d followDevice, cand firstContactFound) {
	const msg = "SSH authentication or pinned host-key verification failed"
	seq := deviceActivity.start(d.ID, followHostKeyCheckActivity)
	deviceActivity.finish(d.ID, seq, operationResult{
		Status: "error",
		Error:  "The device presented a different SSH host key; OpenManage never trusts a new host key automatically.",
	})
	if a.db == nil {
		return
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := a.db.Begin(wctx)
	if err != nil {
		return
	}
	defer tx.Rollback(wctx)
	_, err = bumpIfStatusChanges(wctx, tx, d.ID, "degraded")
	if err == nil {
		_, err = tx.Exec(wctx, `UPDATE devices SET status='degraded', updated_at=NOW() WHERE id=$1`, d.ID)
	}
	if err == nil {
		_, err = tx.Exec(wctx, `INSERT INTO monitoring_checks(device_id,status,reason,started_at,finished_at,duration_ms)
			VALUES($1,'error',$2,NOW(),NOW(),0)`, d.ID, msg)
	}
	if err == nil {
		err = insertAuditEvent(wctx, tx, "", "device.host_key_mismatch", "device", d.ID, map[string]any{
			"address":              cand.Address,
			"mac_hint":             maskMAC(d.MAC),
			"expected_fingerprint": d.Fingerprint,
			"observed_fingerprint": cand.HostKeyFingerprint,
		})
	}
	if err == nil {
		err = tx.Commit(wctx)
	}
	if err == nil {
		a.invalidateNetworkState()
		a.attention.invalidate()
		a.alertDeviceStatus(wctx, d.ID, d.Name, d.Status, "degraded")
	}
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
