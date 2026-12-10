package main

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/ssh"
)

// Management-address changes (pillar 7, W1). The batch engine writes the new address with
// the usual 60-second rollback, then reconnects at the new address over the pinned host key.
// Only a verified read-back is confirmed; the inventory address is updated after that. A
// pending move row makes the update crash-safe: startup reconciliation adopts the new
// address when the device answers there, and otherwise keeps the old one.

const addressMoveReconcileWindow = time.Hour

type managementMove struct {
	From string
	To   string
}

// containsAddressValue reports whether a UCI value (an option plus any list lines) contains
// the address. A management interface can carry aliases as list values.
func containsAddressValue(value, address string) bool {
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(line)
		// OpenWrt 25.12 stores "192.168.2.3/24"; the address is the part before the prefix.
		if i := strings.IndexByte(line, '/'); i >= 0 {
			line = line[:i]
		}
		if line == address {
			return true
		}
	}
	return false
}

// withOldPrefix keeps the CIDR form of a management address. OpenWrt 25.12 stores
// "192.168.2.3/24" in ipaddr with no netmask, so a plain new address gets the old prefix
// ("192.168.2.50" -> "192.168.2.50/24"). A new value that already has a prefix is kept as is
// when the prefix is valid. Old values without a prefix pass through unchanged. A list with
// several addresses is refused: the editor cannot say which entry to move.
func withOldPrefix(oldValue, newValue string) (string, string) {
	old := strings.Split(strings.TrimSpace(oldValue), "\n")
	if !strings.Contains(oldValue, "/") {
		return newValue, ""
	}
	if len(old) > 1 {
		return "", "this device has more than one address on this interface; change it on the device for now"
	}
	_, oldNet, err := net.ParseCIDR(strings.TrimSpace(old[0]))
	if err != nil {
		return "", "the stored address has a prefix that could not be read; change it on the device for now"
	}
	if strings.Contains(newValue, "/") {
		ip, n, err := net.ParseCIDR(strings.TrimSpace(newValue))
		if err != nil || ip.To4() == nil {
			return "", "the address must look like 192.168.2.50 or 192.168.2.50/24"
		}
		if ones, _ := n.Mask.Size(); ones < 8 || ones > 30 {
			return "", "the prefix must be between /8 and /30"
		}
		return newValue, ""
	}
	ones, _ := oldNet.Mask.Size()
	return strings.TrimSpace(newValue) + "/" + strconv.Itoa(ones), ""
}

// splitCIDR returns the plain address and, when a prefix is present, its dotted netmask.
func splitCIDR(value string) (addr, mask string) {
	value = strings.TrimSpace(value)
	ip, n, err := net.ParseCIDR(value)
	if err != nil {
		return value, ""
	}
	return ip.String(), net.IP(n.Mask).String()
}

// firstAddressValue returns the first line of a UCI value, for the places that need one
// address rather than an alias list.
func firstAddressValue(value string) string {
	return strings.TrimSpace(strings.Split(value, "\n")[0])
}

// unicastInSubnet rejects the network and broadcast addresses of an interface mask. An empty
// or unusable mask skips the check rather than guessing.
func unicastInSubnet(ipValue, maskValue string) string {
	ip := net.ParseIP(strings.TrimSpace(ipValue)).To4()
	maskIP := net.ParseIP(firstAddressValue(maskValue)).To4()
	if ip == nil || maskIP == nil {
		return ""
	}
	mask := net.IPMask(maskIP)
	ones, bits := mask.Size()
	if bits == 0 {
		return ""
	}
	network := ip.Mask(mask)
	if ip.Equal(network) {
		return "the management address must not be the network address"
	}
	if ones >= 31 {
		return ""
	}
	broadcast := make(net.IP, 4)
	binary.BigEndian.PutUint32(broadcast, binary.BigEndian.Uint32(network)+(1<<uint(32-ones))-1)
	if ip.Equal(broadcast) {
		return "the management address must not be the broadcast address"
	}
	return ""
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
		if !containsAddressValue(cfg[f.Config+"."+f.Section+"."+f.Option], deviceAddress) {
			continue
		}
		to, _ := splitCIDR(item.NewValue)
		if to == "" || to == deviceAddress {
			return nil
		}
		return &managementMove{From: deviceAddress, To: to}
	}
	return nil
}

// addressConflict refuses a move when the target address is not a private device address,
// belongs to another enrolled device, is configured on this server, or is already answering
// with a different pinned host key. The same device answering there is fine.
func (a *app) addressConflict(ctx context.Context, target deviceTarget, address string) string {
	if !isPrivateDeviceIP(address) {
		return "the management address must be a private IPv4 address"
	}
	var taken bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE address=$1 AND id<>$2)`, address, target.ID).Scan(&taken); err == nil && taken {
		return "another device in the inventory already uses " + address
	}
	if localAddress(address) {
		return "the OpenManage server already uses " + address
	}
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

// localAddress reports whether any interface on this server has the address.
func localAddress(address string) bool {
	ip := net.ParseIP(strings.TrimSpace(address))
	if ip == nil {
		return false
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if network, ok := a.(*net.IPNet); ok && network.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// openSessionAtAddress retries while the interface settles, bounded by the caller's deadline
// (inside the rollback window). The successful session stays tied to ctx: cancelling a
// per-attempt context would close the SSH client through watchDeviceSession.
func openSessionAtAddress(ctx context.Context, target deviceTarget, address string, deadline time.Time) (*deviceSession, error) {
	moved := target
	moved.Address = address
	var err error
	for {
		var session *deviceSession
		session, err = openDeviceSession(ctx, moved, changeStepTimeout)
		if err == nil {
			return session, nil
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(2 * time.Second):
		}
	}
}

// recordAddressMove stores a pending move before the write. Startup reconciliation uses it
// when the server dies between confirm and the inventory update.
func (a *app) recordAddressMove(ctx context.Context, deviceID, from, to string) error {
	_, err := a.db.Exec(ctx, `INSERT INTO device_address_moves (device_id,from_address,to_address,state)
		VALUES($1,$2,$3,'pending')`, deviceID, from, to)
	return err
}

// finishAddressMove updates the inventory and the move row in one transaction, with a fresh
// context so a cancelled HTTP request cannot leave a confirmed device unrecorded.
func (a *app) finishAddressMove(ctx context.Context, userID, deviceID, from, to, state string) error {
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := a.db.Begin(sctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(sctx)
	if state == "confirmed" {
		if _, err = tx.Exec(sctx, `UPDATE devices SET address=$2 WHERE id=$1`, deviceID, to); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(sctx, `UPDATE device_address_moves SET state=$2, updated_at=NOW()
		WHERE id=(SELECT id FROM device_address_moves WHERE device_id=$1 AND state='pending' ORDER BY id DESC LIMIT 1)`,
		deviceID, state); err != nil {
		return err
	}
	if state == "confirmed" {
		err = insertAuditEvent(sctx, tx, userID, "device.address_change", "device", deviceID,
			map[string]any{"from": from, "to": to})
	}
	if err != nil {
		return err
	}
	return tx.Commit(sctx)
}

// reconcileAddressMovesAtStartup adopts a confirmed move whose inventory update was lost, or
// clears a pending move whose device rolled back. A stale row is only probed for a short
// window; after that the device may have been addressed by other means.
func (a *app) reconcileAddressMovesAtStartup(ctx context.Context) {
	sctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := a.db.Query(sctx, `SELECT id,device_id::text,from_address,to_address,created_at
		FROM device_address_moves WHERE state='pending' ORDER BY id`)
	if err != nil {
		return
	}
	type pendingMove struct {
		id                 int64
		deviceID, from, to string
		createdAt          time.Time
	}
	moves := []pendingMove{}
	for rows.Next() {
		var m pendingMove
		if err := rows.Scan(&m.id, &m.deviceID, &m.from, &m.to, &m.createdAt); err == nil {
			moves = append(moves, m)
		}
	}
	if rows.Err() != nil {
		rows.Close()
		return
	}
	rows.Close()
	for _, m := range moves {
		state := "failed"
		pending := false
		if time.Since(m.createdAt) <= addressMoveReconcileWindow && isPrivateDeviceIP(m.to) {
			target, err := a.loadDeviceTargetAt(sctx, m.deviceID, m.to)
			if err == nil {
				if session, err := openDeviceSession(sctx, target, changeStepTimeout); err == nil {
					session.Close()
					state = "confirmed"
				}
			}
			if state != "confirmed" {
				// The device may still be booting or the interface may not have settled.
				// Keep the row pending and try again on the next start inside the window.
				pending = true
			}
		}
		if pending {
			continue
		}
		if state == "confirmed" {
			_, _ = a.db.Exec(sctx, `UPDATE devices SET address=$2 WHERE id=$1`, m.deviceID, m.to)
		}
		_, _ = a.db.Exec(sctx, `UPDATE device_address_moves SET state=$2, updated_at=NOW() WHERE id=$1`, m.id, state)
		action := "device.address_change.recovered"
		if state == "failed" {
			action = "device.address_change.unconfirmed"
		}
		tx, err := a.db.Begin(sctx)
		if err == nil {
			_ = insertAuditEvent(sctx, tx, "", action, "device", m.deviceID,
				map[string]any{"from": m.from, "to": m.to})
			_ = tx.Commit(sctx)
		}
	}
}

// loadDeviceTargetAt builds an SSH target for one address without reading devices.address,
// so reconciliation can probe the new address after a crash.
func (a *app) loadDeviceTargetAt(ctx context.Context, deviceID, address string) (deviceTarget, error) {
	target := deviceTarget{ID: deviceID, Address: address}
	if !isPrivateDeviceIP(address) {
		return target, errTargetNotPrivate
	}
	err := a.db.QueryRow(ctx, `SELECT name FROM devices WHERE id=$1`, deviceID).Scan(&target.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return target, errTargetNotFound
	}
	if err != nil {
		return target, err
	}
	var ciphertext []byte
	err = a.db.QueryRow(ctx, `SELECT username,private_key_ciphertext,host_key_fingerprint FROM device_credentials WHERE device_id=$1`, deviceID).
		Scan(&target.Username, &ciphertext, &target.Fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return target, errTargetNotEnrolled
	}
	if err != nil {
		return target, err
	}
	key, err := encryptionKey()
	if err != nil {
		return target, errTargetKeyUnavailable
	}
	privateKey, resealed, err := openDeviceKey(key, ciphertext, deviceID)
	if err != nil {
		return target, errTargetDecrypt
	}
	if resealed != nil {
		// Bind an older credential to its device on first use; losing the race is harmless.
		_, _ = a.db.Exec(ctx, `UPDATE device_credentials SET private_key_ciphertext=$2 WHERE device_id=$1 AND private_key_ciphertext=$3`, deviceID, resealed, ciphertext)
	}
	if target.signer, err = ssh.ParsePrivateKey(privateKey); err != nil {
		return target, errTargetBadCredential
	}
	return target, nil
}
