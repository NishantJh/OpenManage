package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/ssh"
)

// AE2 (docs/handoffs/ext-ao-easy.md): find the AP the person just prepared. The app scans a
// private subnet asynchronously (at most one in-flight scan per run), tries the run's setup key
// on TCP 22 only (at most one auth attempt per host per run), and reads a few facts. It never
// writes to a device here; adopt does the one write (the normal management key) after the
// person taps "Add it", then removes the setup key over the new management session.

const (
	firstContactScanWindow = 90 * time.Second
	// The person plugs the AP in after the find starts, so while nothing is found a finished
	// pass is followed by a new one for this long. The tried-host set still allows one login
	// attempt per host per run.
	firstContactRescanWindow = 5 * time.Minute
	firstContactScanMax      = 510 // a /23
	firstContactProbePort    = "22"

	readAuthorizedKeysCommand = "head -c 65536 /etc/dropbear/authorized_keys"
	setupKeyRemovalWarning    = "The device was added, but OpenManage could not confirm the temporary setup key was removed from /etc/dropbear/authorized_keys."
)

var removeSetupKeyActivity = operation{Label: "Remove temporary setup key", Class: operationWrite, command: removeKeyCommand}

// Vars so a test can pace the scan without waiting a real minute.
var (
	firstContactScanPace     = 50 * time.Millisecond // 20 hosts/s
	firstContactProbeTimeout = 300 * time.Millisecond
	// firstContactScanRetryGap stops a new pass from starting on the same poll that saw the
	// previous pass finish. A test sets it to zero.
	firstContactScanRetryGap = 5 * time.Second
)

type firstContactFindRequest struct {
	SetupRunID string `json:"setup_run_id"`
	Subnet     string `json:"subnet,omitempty"`
}

type firstContactFound struct {
	Address            string `json:"address"`
	MAC                string `json:"mac"`
	Hostname           string `json:"hostname"`
	Model              string `json:"model"`
	HostKeyFingerprint string `json:"host_key_fingerprint"`
}

type firstContactFindResponse struct {
	Found    []firstContactFound `json:"found"`
	Scanned  int                 `json:"scanned"`
	Done     bool                `json:"done"`
	Fallback string              `json:"fallback,omitempty"`
	Subnet   string              `json:"subnet,omitempty"` // range being searched, so the UI can say it
}

type firstContactAdoptResponse struct {
	device
	Warning string `json:"warning,omitempty"`
}

// firstContactDeps holds optional test hooks for non-DB and fake-clock/fake-SSH tests.
// Nil in production, where every fc* wrapper delegates to real DB, clock, and network calls.
type firstContactDeps struct {
	now               func() time.Time
	sleep             func(context.Context, time.Duration) bool
	scanPace          *time.Duration
	targetAddr        func(ip string) (hostPort string, reachable bool)
	audit             func(ctx context.Context, userID, action, kind, id string, details map[string]any)
	networkHints      func(ctx context.Context) (apSubnets, deviceAddrs []string)
	managedAddrs      func(ctx context.Context) map[string]bool
	getOrCreateRun    func(ctx context.Context, userID, role, mode string) (firstContactRun, error)
	loadRun           func(ctx context.Context, id string) (firstContactRun, []byte, error)
	deleteRun         func(ctx context.Context, id string)
	macExists         func(ctx context.Context, mac string) (bool, error)
	macDevice         func(ctx context.Context, mac string) (macDeviceRef, bool, error)
	reAdopt           func(ctx context.Context, userID, deviceID string, req bootstrapRequest, ciphertext []byte, mac string, follow bool) (device, error)
	storeAdopted      func(ctx context.Context, userID string, req bootstrapRequest, ciphertext []byte, mac string, follow bool) (device, error)
	loadFollow        func(ctx context.Context, deviceID string) (followDevice, bool, error)
	incFollowMiss     func(ctx context.Context, deviceID string) error
	resetFollowMiss   func(ctx context.Context, deviceID string) error
	applyFollowMove   func(ctx context.Context, d followDevice, newAddr string) bool
	recordHostKeyWarn func(ctx context.Context, d followDevice, cand firstContactFound)
}

func (a *app) fcNow() time.Time {
	if a.firstContactDeps != nil && a.firstContactDeps.now != nil {
		return a.firstContactDeps.now()
	}
	return time.Now()
}

func (a *app) fcScanPace() time.Duration {
	if a.firstContactDeps != nil && a.firstContactDeps.scanPace != nil {
		return *a.firstContactDeps.scanPace
	}
	return firstContactScanPace
}

func (a *app) fcSleep(ctx context.Context, d time.Duration) bool {
	if a.firstContactDeps != nil && a.firstContactDeps.sleep != nil {
		return a.firstContactDeps.sleep(ctx, d)
	}
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (a *app) fcTargetAddr(ip string) (string, bool) {
	if a.firstContactDeps != nil && a.firstContactDeps.targetAddr != nil {
		return a.firstContactDeps.targetAddr(ip)
	}
	return net.JoinHostPort(ip, firstContactProbePort), true
}

func (a *app) fcAudit(ctx context.Context, userID, action, kind, id string, details map[string]any) {
	if a.firstContactDeps != nil && a.firstContactDeps.audit != nil {
		a.firstContactDeps.audit(ctx, userID, action, kind, id, details)
		return
	}
	a.auditFirstContact(ctx, userID, action, kind, id, details)
}

func (a *app) fcNetworkHints(ctx context.Context) ([]string, []string) {
	if a.firstContactDeps != nil && a.firstContactDeps.networkHints != nil {
		return a.firstContactDeps.networkHints(ctx)
	}
	return a.firstContactNetworkHints(ctx)
}

func (a *app) fcManagedAddresses(ctx context.Context) map[string]bool {
	if a.firstContactDeps != nil && a.firstContactDeps.managedAddrs != nil {
		return a.firstContactDeps.managedAddrs(ctx)
	}
	return a.firstContactManagedAddresses(ctx)
}

func (a *app) fcGetOrCreateRun(ctx context.Context, userID, role, mode string) (firstContactRun, error) {
	if a.firstContactDeps != nil && a.firstContactDeps.getOrCreateRun != nil {
		return a.firstContactDeps.getOrCreateRun(ctx, userID, role, mode)
	}
	return a.getOrCreateFirstContactRun(ctx, userID, role, mode)
}

func (a *app) fcLoadRun(ctx context.Context, id string) (firstContactRun, []byte, error) {
	if a.firstContactDeps != nil && a.firstContactDeps.loadRun != nil {
		return a.firstContactDeps.loadRun(ctx, id)
	}
	return a.loadFirstContactRun(ctx, id)
}

func (a *app) fcDeleteRun(ctx context.Context, id string) {
	if a.firstContactDeps != nil && a.firstContactDeps.deleteRun != nil {
		a.firstContactDeps.deleteRun(ctx, id)
		return
	}
	a.deleteFirstContactRun(ctx, id)
}

func (a *app) fcMACExists(ctx context.Context, mac string) (bool, error) {
	if a.firstContactDeps != nil && a.firstContactDeps.macExists != nil {
		return a.firstContactDeps.macExists(ctx, mac)
	}
	return a.deviceFactMACExists(ctx, mac)
}

// macDeviceRef is the managed device that already owns a hardware address.
type macDeviceRef struct{ ID, Name, Address string }

// fcMACDevice finds the managed device that already has this MAC.
func (a *app) fcMACDevice(ctx context.Context, mac string) (macDeviceRef, bool, error) {
	if a.firstContactDeps != nil {
		if a.firstContactDeps.macDevice != nil {
			return a.firstContactDeps.macDevice(ctx, mac)
		}
		if a.firstContactDeps.macExists != nil {
			ok, err := a.firstContactDeps.macExists(ctx, mac)
			return macDeviceRef{}, ok, err
		}
	}
	if a.db == nil {
		return macDeviceRef{}, false, nil
	}
	var ref macDeviceRef
	err := a.db.QueryRow(ctx, `SELECT d.id::text, d.name, d.address FROM device_facts f JOIN devices d ON d.id=f.device_id WHERE lower(f.mac)=lower($1) LIMIT 1`, mac).Scan(&ref.ID, &ref.Name, &ref.Address)
	if errors.Is(err, pgx.ErrNoRows) {
		return macDeviceRef{}, false, nil
	}
	return ref, err == nil, err
}

func (a *app) fcReAdopt(ctx context.Context, userID, deviceID string, req bootstrapRequest, ciphertext []byte, mac string, follow bool) (device, error) {
	if a.firstContactDeps != nil && a.firstContactDeps.reAdopt != nil {
		return a.firstContactDeps.reAdopt(ctx, userID, deviceID, req, ciphertext, mac, follow)
	}
	return a.reAdoptDevice(ctx, userID, deviceID, req, ciphertext, mac, follow)
}

// reAdoptDevice points an existing device record (same MAC) at a factory-reset device: new
// address, new management key and host key, same name, backups and history. Nothing is deleted.
func (a *app) reAdoptDevice(ctx context.Context, userID, deviceID string, req bootstrapRequest, ciphertext []byte, mac string, follow bool) (device, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := a.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return device{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('device-address:' || $1))", req.Address); err != nil {
		return device{}, err
	}
	var taken int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM devices WHERE address=$1 AND id<>$2", req.Address, deviceID).Scan(&taken); err != nil {
		return device{}, err
	}
	if taken > 0 {
		return device{}, errDeviceAddressTaken
	}
	var d device
	err = tx.QueryRow(ctx, `UPDATE devices SET address=$2, status='online', role=$3, last_seen_at=NOW() WHERE id=$1 RETURNING id::text,name,address,model,firmware,status,last_seen_at,created_at,FALSE,role,dhcp_host,FALSE`,
		deviceID, req.Address, req.Role).
		Scan(&d.ID, &d.Name, &d.Address, &d.Model, &d.Firmware, &d.Status, &d.LastSeenAt, &d.CreatedAt, &d.ConfigDrift, &d.Role, &d.DHCPHost, &d.WifiAbsent)
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO device_credentials (device_id, username, private_key_ciphertext, host_key_fingerprint, updated_at) VALUES ($1,$2,$3,$4,NOW())
			ON CONFLICT (device_id) DO UPDATE SET username=EXCLUDED.username, private_key_ciphertext=EXCLUDED.private_key_ciphertext, host_key_fingerprint=EXCLUDED.host_key_fingerprint, updated_at=NOW()`,
			d.ID, req.Username, ciphertext, req.ExpectedFingerprint)
	}
	if err == nil && follow {
		_, err = tx.Exec(ctx, `UPDATE devices SET address_mode='follow',follow_misses=0 WHERE id=$1`, d.ID)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = bumpStateVersion(ctx, tx)
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, userID, "device.re_adopted", "device", d.ID, map[string]string{
			"host_key_fingerprint": req.ExpectedFingerprint, "address": req.Address,
		})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return device{}, err
	}
	d.Enrollable = true
	d.HasKey = true
	if mac != "" {
		a.ingestDeviceMAC(ctx, "first_contact", d.ID, mac)
	}
	return d, nil
}

func (a *app) fcStoreAdopted(ctx context.Context, userID string, req bootstrapRequest, ciphertext []byte, mac string, follow bool) (device, error) {
	if a.firstContactDeps != nil && a.firstContactDeps.storeAdopted != nil {
		return a.firstContactDeps.storeAdopted(ctx, userID, req, ciphertext, mac, follow)
	}
	return a.storeAdoptedDevice(ctx, userID, req, ciphertext, mac, follow)
}

func (a *app) fcLoadFollowDevice(ctx context.Context, deviceID string) (followDevice, bool, error) {
	if a.firstContactDeps != nil && a.firstContactDeps.loadFollow != nil {
		return a.firstContactDeps.loadFollow(ctx, deviceID)
	}
	return a.loadFollowDevice(ctx, deviceID)
}

func (a *app) fcIncrementFollowMiss(ctx context.Context, deviceID string) error {
	if a.firstContactDeps != nil && a.firstContactDeps.incFollowMiss != nil {
		return a.firstContactDeps.incFollowMiss(ctx, deviceID)
	}
	if a.db == nil {
		return nil
	}
	_, err := a.db.Exec(ctx, `UPDATE devices SET follow_misses=follow_misses+1 WHERE id=$1`, deviceID)
	return err
}

func (a *app) fcResetFollowMisses(ctx context.Context, deviceID string) error {
	if a.firstContactDeps != nil && a.firstContactDeps.resetFollowMiss != nil {
		return a.firstContactDeps.resetFollowMiss(ctx, deviceID)
	}
	if a.db == nil {
		return nil
	}
	_, err := a.db.Exec(ctx, `UPDATE devices SET follow_misses=0 WHERE id=$1`, deviceID)
	return err
}

func (a *app) fcApplyFollowMove(ctx context.Context, d followDevice, newAddr string) bool {
	if a.firstContactDeps != nil && a.firstContactDeps.applyFollowMove != nil {
		return a.firstContactDeps.applyFollowMove(ctx, d, newAddr)
	}
	return a.applyFollowAddressMove(ctx, d, newAddr)
}

func (a *app) fcRecordHostKeyWarning(ctx context.Context, d followDevice, cand firstContactFound) {
	if a.firstContactDeps != nil && a.firstContactDeps.recordHostKeyWarn != nil {
		a.firstContactDeps.recordHostKeyWarn(ctx, d, cand)
		return
	}
	a.recordFollowHostKeyWarning(ctx, d, cand)
}

type firstContactRunState struct {
	expiresAt  time.Time
	firstStart time.Time // first pass of this run; new passes stop firstContactRescanWindow later
	subnet     string
	running    bool
	done       bool
	doneAt     time.Time // last pass finish, for the retry gap
	scanned    int
	fallback   string
	found      []firstContactFound
	triedHosts map[string]bool
	cancel     context.CancelFunc
}

// firstContactScanManager remembers per-run discovery progress, active singleflight scan, and
// tried-host sets in memory so each host gets at most one SSH auth attempt per run and poll
// POSTs return live progress without starting overlapping scans.
type firstContactScanManager struct {
	mu   sync.Mutex
	byID map[string]*firstContactRunState
	wg   sync.WaitGroup
}

func cloneFirstContactFound(in []firstContactFound) []firstContactFound {
	if len(in) == 0 {
		return []firstContactFound{}
	}
	out := make([]firstContactFound, len(in))
	copy(out, in)
	return out
}

func (m *firstContactScanManager) ensureMap() {
	if m.byID == nil {
		m.byID = map[string]*firstContactRunState{}
	}
}

func (m *firstContactScanManager) pruneExpiredLocked(now time.Time) {
	for id, st := range m.byID {
		if !st.expiresAt.IsZero() && now.After(st.expiresAt) {
			if st.cancel != nil {
				st.cancel()
			}
			delete(m.byID, id)
		}
	}
}

func (m *firstContactScanManager) pruneExpired(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneExpiredLocked(now)
}

func (m *firstContactScanManager) get(runID, mac string) (firstContactFound, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.byID[runID]
	if !ok {
		return firstContactFound{}, false
	}
	for _, f := range st.found {
		if strings.EqualFold(f.MAC, mac) {
			return f, true
		}
	}
	return firstContactFound{}, false
}

func (m *firstContactScanManager) delete(runID string) {
	m.mu.Lock()
	st, ok := m.byID[runID]
	if ok && st.cancel != nil {
		st.cancel()
	}
	delete(m.byID, runID)
	m.mu.Unlock()
}

func (m *firstContactScanManager) beginScan(runID, subnet string, expiresAt, now time.Time) (firstContactFindResponse, context.Context, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureMap()
	m.pruneExpiredLocked(now)
	st, ok := m.byID[runID]
	if ok {
		if st.running {
			return firstContactFindResponse{Found: cloneFirstContactFound(st.found), Scanned: st.scanned, Done: false}, nil, false
		}
		if st.done {
			withinWindow := st.firstStart.IsZero() || now.Sub(st.firstStart) < firstContactRescanWindow
			// A pass that found nothing starts again inside the window, so a device that
			// gets its lease after the scanner passed its address is still found. A pass
			// that found something stays cached; a different subnet is a new search.
			retryEmpty := st.subnet == subnet && len(st.found) == 0 && withinWindow &&
				(st.doneAt.IsZero() || now.Sub(st.doneAt) >= firstContactScanRetryGap)
			newSubnet := st.subnet != subnet && withinWindow
			if !retryEmpty && !newSubnet {
				return firstContactFindResponse{Found: cloneFirstContactFound(st.found), Scanned: st.scanned, Done: true, Fallback: st.fallback}, nil, false
			}
		}
	} else {
		st = &firstContactRunState{triedHosts: map[string]bool{}, firstStart: now}
		m.byID[runID] = st
	}
	scanCtx, cancel := context.WithTimeout(context.Background(), firstContactScanWindow)
	st.expiresAt = expiresAt
	st.subnet = subnet
	st.running = true
	st.done = false
	st.fallback = ""
	st.cancel = cancel
	m.wg.Add(1)
	return firstContactFindResponse{Found: cloneFirstContactFound(st.found), Scanned: st.scanned, Done: false}, scanCtx, true
}

func (m *firstContactScanManager) isTried(runID, host string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.byID[runID]
	return ok && st.triedHosts[host]
}

func (m *firstContactScanManager) markTried(runID, host string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.byID[runID]
	if !ok || st.triedHosts[host] {
		return false
	}
	st.triedHosts[host] = true
	return true
}

func (m *firstContactScanManager) incScanned(runID string) {
	m.mu.Lock()
	if st, ok := m.byID[runID]; ok {
		st.scanned++
	}
	m.mu.Unlock()
}

func (m *firstContactScanManager) addFound(runID string, f firstContactFound) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.byID[runID]
	if !ok {
		return
	}
	for i, existing := range st.found {
		if strings.EqualFold(existing.MAC, f.MAC) {
			st.found[i] = f
			return
		}
	}
	st.found = append(st.found, f)
}

func (m *firstContactScanManager) finish(runID string, now time.Time) (scanned, foundCount int, canceled bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer m.wg.Done()
	st, ok := m.byID[runID]
	if !ok {
		return 0, 0, true
	}
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.running = false
	st.done = true
	st.doneAt = now
	if len(st.found) == 0 {
		st.fallback = "type_address"
	} else {
		st.fallback = ""
	}
	return st.scanned, len(st.found), false
}

// firstContactScanHosts lists the usable host addresses of a private IPv4 subnet, capped at
// a /23. The network and broadcast addresses are skipped.
func firstContactScanHosts(subnet string) ([]string, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(subnet))
	if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() {
		return nil, errors.New("the scan needs a private IPv4 subnet")
	}
	if p.Bits() < 23 {
		return nil, errors.New("the scan is limited to a /23")
	}
	var out []string
	for a := p.Masked().Addr().Next(); p.Contains(a) && len(out) < firstContactScanMax; a = a.Next() {
		if a == p.Masked().Addr() || a == lastAddr(p) {
			continue
		}
		out = append(out, a.String())
	}
	return out, nil
}

func lastAddr(p netip.Prefix) netip.Addr {
	a := p.Masked().Addr()
	bits := a.BitLen()
	v := a.As4()
	hostBits := bits - p.Bits()
	n := uint32(0)
	for i := 0; i < hostBits; i++ {
		n = n<<1 | 1
	}
	u := uint32(v[0])<<24 | uint32(v[1])<<16 | uint32(v[2])<<8 | uint32(v[3])
	u |= n
	return netip.AddrFrom4([4]byte{byte(u >> 24), byte(u >> 16), byte(u >> 8), byte(u)})
}

// firstContactFactsCommand is fixed and read-only. It prints the MAC, hostname, board model
// and the LAN lease address in labelled sections.
const firstContactFactsCommand = `echo "##mac"; cat /sys/class/net/br-lan/address 2>/dev/null; ` +
	`echo "##hostname"; hostname 2>/dev/null; ` +
	`echo "##board"; cat /etc/board.json 2>/dev/null | head -c 4096; ` +
	`echo "##ubus"; ubus call system board 2>/dev/null | head -c 4096; ` +
	`echo "##lease"; ifstatus lan 2>/dev/null | head -c 4096; true`

// parseFirstContactFacts turns the labelled output into the found row. Malformed sections are
// skipped; the device is untrusted.
func parseFirstContactFacts(address string, output []byte, fingerprint string) firstContactFound {
	out := firstContactFound{Address: address, HostKeyFingerprint: fingerprint}
	section := ""
	var board, ubus, lease strings.Builder
	for _, line := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(line, "##") {
			section = strings.TrimSpace(strings.TrimPrefix(line, "##"))
			continue
		}
		switch section {
		case "mac":
			if mac, ok := normalizeMAC(strings.TrimSpace(line)); ok && out.MAC == "" {
				out.MAC = mac
			}
		case "hostname":
			if out.Hostname == "" && leaseNamePattern.MatchString(strings.TrimSpace(line)) {
				out.Hostname = strings.TrimSpace(line)
			}
		case "board":
			board.WriteString(line)
			board.WriteString("\n")
		case "ubus":
			ubus.WriteString(line)
			ubus.WriteString("\n")
		case "lease":
			lease.WriteString(line)
			lease.WriteString("\n")
		}
	}
	out.Model = firstContactModel(board.String(), ubus.String())
	if ip := firstContactLeaseAddress(lease.String()); ip != "" {
		out.Address = ip
	}
	return out
}

func firstContactModel(board, ubus string) string {
	var b struct {
		Model struct {
			Name string `json:"name"`
			ID   string `json:"id"`
		} `json:"model"`
	}
	if json.Unmarshal([]byte(board), &b) == nil {
		if b.Model.Name != "" {
			return b.Model.Name
		}
		if b.Model.ID != "" {
			return b.Model.ID
		}
	}
	var u struct {
		Model string `json:"model"`
	}
	if json.Unmarshal([]byte(ubus), &u) == nil {
		return u.Model
	}
	return ""
}

func firstContactLeaseAddress(ifstatus string) string {
	var st struct {
		IPv4 []struct {
			Address string `json:"address"`
		} `json:"ipv4-address"`
	}
	if json.Unmarshal([]byte(ifstatus), &st) != nil || len(st.IPv4) == 0 {
		return ""
	}
	if a, ok := v4(st.IPv4[0].Address); ok && a.IsPrivate() {
		return a.String()
	}
	return ""
}

// firstContactProbeAt tries the run's setup key (or management key when expectedFingerprint is
// set) on hostPort and reads the facts. The host-key algorithm loop retries ONLY on host-key
// negotiation errors (or host-key mismatch when pinned), NEVER on SSH authentication failure,
// so each host gets at most one auth attempt.
func firstContactProbeAt(ctx context.Context, address, hostPort string, privatePEM []byte, expectedFingerprint string) (firstContactFound, error) {
	signer, err := ssh.ParsePrivateKey(privatePEM)
	if err != nil {
		return firstContactFound{}, err
	}
	deadline := time.Now().Add(5 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	var client *ssh.Client
	var observed string
	if expectedFingerprint != "" {
		client, err = dialPinnedSSH(ctx, hostPort, "root", signer, expectedFingerprint, deadline)
		if err != nil {
			return firstContactFound{}, err
		}
		observed = expectedFingerprint
	} else {
		var lastErr error
		for _, algorithms := range hostKeyAlgorithmFamilies {
			if ctx.Err() != nil {
				return firstContactFound{}, ctx.Err()
			}
			keyOffered := false
			observed = ""
			config := &ssh.ClientConfig{
				User: "root",
				Auth: []ssh.AuthMethod{ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
					keyOffered = true
					return []ssh.Signer{signer}, nil
				})},
				HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
					observed = ssh.FingerprintSHA256(key)
					return nil
				},
				HostKeyAlgorithms: algorithms,
				Timeout:           time.Until(deadline),
			}
			dialer := net.Dialer{Deadline: deadline}
			conn, derr := dialer.DialContext(ctx, "tcp", hostPort)
			if derr != nil {
				return firstContactFound{}, &sshDialError{derr}
			}
			_ = conn.SetDeadline(deadline)
			sshConn, channels, requests, cerr := ssh.NewClientConn(conn, hostPort, config)
			if cerr != nil {
				conn.Close()
				lastErr = cerr
				if strings.Contains(cerr.Error(), "no common algorithm") {
					continue
				}
				// Authentication and post-key-exchange errors must stop immediately.
				return firstContactFound{}, cerr
			}
			_ = conn.SetDeadline(time.Time{})
			client = ssh.NewClient(sshConn, channels, requests)
			if !keyOffered && !keyInstalledOnDevice(ctx, client, signer) {
				_ = client.Close()
				return firstContactFound{}, errKeyNotUsed
			}
			break
		}
		if client == nil {
			if lastErr == nil {
				lastErr = errors.New("no SSH host key offered")
			}
			return firstContactFound{}, lastErr
		}
	}
	defer client.Close()
	sctx, scancel := context.WithTimeout(ctx, 5*time.Second)
	defer scancel()
	stop := context.AfterFunc(sctx, func() { _ = client.Close() })
	defer stop()
	session, err := client.NewSession()
	if err != nil {
		return firstContactFound{}, err
	}
	out, err := session.Output(firstContactFactsCommand)
	session.Close()
	if err != nil {
		return firstContactFound{}, err
	}
	return parseFirstContactFacts(address, out, observed), nil
}

// firstContactNetworkHints loads stored AP subnets (from IPAM/snapshots) and managed device
// addresses (for /24 fallback). It never inspects HTTP RemoteAddr.
func (a *app) firstContactNetworkHints(ctx context.Context) (apSubnets, deviceAddrs []string) {
	if a.db == nil {
		return nil, nil
	}
	rows, err := a.db.Query(ctx, `SELECT id::text, name, address, dhcp_host FROM devices ORDER BY name, id`)
	if err != nil {
		return nil, nil
	}
	type devRow struct {
		id, name, address string
		dhcpHost          bool
	}
	var devs []devRow
	for rows.Next() {
		var d devRow
		if rows.Scan(&d.id, &d.name, &d.address, &d.dhcpHost) == nil {
			devs = append(devs, d)
			deviceAddrs = append(deviceAddrs, d.address)
		}
	}
	rows.Close()
	seen := map[string]bool{}
	for _, d := range devs {
		if d.dhcpHost {
			continue
		}
		if cfg, _, found, err := a.latestSnapshotConfig(ctx, d.id); err == nil && found {
			if s, ok := apLANSubnet(cfg, d.id, d.name); ok && !seen[s.CIDR] {
				seen[s.CIDR] = true
				apSubnets = append(apSubnets, s.CIDR)
			}
		}
	}
	return apSubnets, deviceAddrs
}

// firstContactResolveSubnet chooses the subnet to scan in order: explicit request subnet >
// stored AP subnets > managed device addresses' /24. Returns "" when none is available.
func firstContactResolveSubnet(explicit string, apSubnets, deviceAddrs []string) string {
	if s := strings.TrimSpace(explicit); s != "" {
		return s
	}
	for _, s := range apSubnets {
		if _, err := firstContactScanHosts(s); err == nil {
			return s
		}
	}
	for _, addr := range deviceAddrs {
		if sub := firstContactSubnetOf(addr); sub != "" {
			if _, err := firstContactScanHosts(sub); err == nil {
				return sub
			}
		}
	}
	return ""
}

func (a *app) firstContactManagedAddresses(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if a.db == nil {
		return out
	}
	rows, err := a.db.Query(ctx, `SELECT address FROM devices WHERE address <> ''`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var addr string
		if rows.Scan(&addr) == nil {
			out[strings.TrimSpace(addr)] = true
		}
	}
	return out
}

func (a *app) deviceFactMACExists(ctx context.Context, mac string) (bool, error) {
	if a.db == nil {
		return false, nil
	}
	var exists bool
	err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM device_facts WHERE lower(mac)=lower($1))`, mac).Scan(&exists)
	return exists, err
}

func (a *app) storeAdoptedDevice(ctx context.Context, userID string, req bootstrapRequest, ciphertext []byte, mac string, follow bool) (device, error) {
	d, err := a.storeBootstrap(ctx, userID, req, ciphertext)
	if err != nil {
		return device{}, err
	}
	if follow {
		_, _ = a.db.Exec(ctx, `UPDATE devices SET address_mode='follow',follow_misses=0 WHERE id=$1`, d.ID)
	}
	if mac != "" {
		a.ingestDeviceMAC(ctx, "first_contact", d.ID, mac)
	}
	return d, nil
}

// firstContactFindHandler serves POST /api/first-contact/find. Admin only, private subnet
// only, TCP 22 only, bounded to a /23 and 90 s. The first call starts one background scan
// goroutine per run and returns immediately; poll POSTs return live progress.
func (a *app) firstContactFindHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "first_contact_find") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	var in firstContactFindRequest
	if err := decodeJSONBody(w, r, 2048, &in); err != nil || !validUUID(in.SetupRunID) {
		writeError(w, http.StatusBadRequest, "setup_run_id is required")
		return
	}
	run, privatePEM, err := a.fcLoadRun(r.Context(), in.SetupRunID)
	if err != nil {
		writeError(w, http.StatusConflict, "this setup run has expired; start again")
		return
	}
	handedOff := false
	defer func() {
		if !handedOff {
			zeroBytes(privatePEM)
		}
	}()

	explicit := strings.TrimSpace(in.Subnet)
	var hosts []string
	var subnet string
	if explicit != "" {
		hosts, err = firstContactScanHosts(explicit)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		subnet = explicit
	} else {
		apSubnets, deviceAddrs := a.fcNetworkHints(r.Context())
		subnet = firstContactResolveSubnet("", apSubnets, deviceAddrs)
		if subnet == "" {
			writeJSON(w, http.StatusOK, firstContactFindResponse{Found: []firstContactFound{}, Done: true, Fallback: "need_subnet"})
			return
		}
		hosts, err = firstContactScanHosts(subnet)
		if err != nil {
			writeJSON(w, http.StatusOK, firstContactFindResponse{Found: []firstContactFound{}, Done: true, Fallback: "need_subnet"})
			return
		}
	}

	skipIPs := a.fcManagedAddresses(r.Context())
	resp, scanCtx, shouldStart := a.firstContactScans.beginScan(run.ID, subnet, run.ExpiresAt, a.fcNow())
	resp.Subnet = subnet
	if !shouldStart {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	handedOff = true
	go a.runFirstContactScan(scanCtx, run.ID, user.ID, hosts, skipIPs, privatePEM)
	writeJSON(w, http.StatusOK, resp)
}

func (a *app) runFirstContactScan(ctx context.Context, runID, userID string, hosts []string, skipIPs map[string]bool, privatePEM []byte) {
	defer zeroBytes(privatePEM)
	deadline := a.fcNow().Add(firstContactScanWindow)
	for _, host := range hosts {
		if ctx.Err() != nil || !a.fcNow().Before(deadline) {
			break
		}
		if skipIPs[host] {
			continue
		}
		if a.firstContactScans.isTried(runID, host) {
			continue
		}
		a.firstContactScans.incScanned(runID)
		if hostPort, reachable := a.fcTargetAddr(host); reachable && probeTCPAddr(ctx, hostPort, firstContactProbeTimeout) == nil {
			if a.firstContactScans.markTried(runID, host) {
				if f, err := firstContactProbeAt(ctx, host, hostPort, privatePEM, ""); err == nil && f.MAC != "" {
					a.firstContactScans.addFound(runID, f)
				}
			}
		}
		if !a.fcSleep(ctx, a.fcScanPace()) {
			break
		}
	}
	scanned, foundCount, canceled := a.firstContactScans.finish(runID, a.fcNow())
	if !canceled {
		actx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		a.fcAudit(actx, userID, "first_contact.find", "setup_run", runID,
			map[string]any{"scanned": scanned, "found": foundCount})
	}
}

// firstContactAdoptHandler serves POST /api/first-contact/adopt. It pins the host key, installs
// the normal management key over the setup-key session, stores the device (and its MAC fact),
// removes the setup key over the new management-key session with read-back, and deletes the run.
func (a *app) firstContactAdoptHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "first_contact_adopt") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	var in struct {
		SetupRunID string `json:"setup_run_id"`
		MAC        string `json:"mac"`
		// KeepExisting re-adopts a factory-reset device into its old record (same MAC), so its
		// name, backups and history stay. Without it a known MAC answers 409 device_mac_exists.
		KeepExisting bool `json:"keep_existing"`
	}
	if err := decodeJSONBody(w, r, 2048, &in); err != nil || !validUUID(in.SetupRunID) {
		writeError(w, http.StatusBadRequest, "setup_run_id and mac are required")
		return
	}
	mac, ok := normalizeMAC(in.MAC)
	if !ok {
		writeError(w, http.StatusBadRequest, "mac is not a valid hardware address")
		return
	}
	run, privatePEM, err := a.fcLoadRun(r.Context(), in.SetupRunID)
	if err != nil {
		writeError(w, http.StatusConflict, "this setup run has expired; start again")
		return
	}
	defer zeroBytes(privatePEM)
	found, ok := a.firstContactScans.get(run.ID, mac)
	if !ok {
		writeError(w, http.StatusConflict, "find the device again before adding it")
		return
	}
	encKey, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "SSH enrollment is disabled: the server encryption key is not configured")
		return
	}
	existing, exists, err := a.fcMACDevice(r.Context(), mac)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check existing devices")
		return
	}
	if exists && !in.KeepExisting {
		msg := "A device with this hardware address is already managed"
		if existing.Name != "" {
			msg = existing.Name + " already has this hardware address"
		}
		writeErrorCode(w, http.StatusConflict, "device_mac_exists", msg+". If it was factory reset, reconnect it to keep its name and backups.")
		return
	}
	if !exists {
		in.KeepExisting = false
	}
	hostPort, reachable := a.fcTargetAddr(found.Address)
	if !reachable {
		writeError(w, http.StatusBadGateway, "the device did not accept the management key")
		return
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), bootstrapTimeout)
	defer cancel()
	managementPEM, authorizedLine, err := generateManagementKey()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not generate a management key")
		return
	}
	defer zeroBytes(managementPEM)
	if err := firstContactInstallKey(ctx, hostPort, privatePEM, found.HostKeyFingerprint, authorizedLine); err != nil {
		writeError(w, http.StatusBadGateway, "the device did not accept the management key")
		return
	}
	removeInstalledManagementKey := func() {
		rctx, rcancel := context.WithTimeout(context.WithoutCancel(r.Context()), bootstrapTimeout)
		defer rcancel()
		_ = firstContactRemoveKey(rctx, hostPort, privatePEM, found.HostKeyFingerprint, authorizedLine)
	}

	signer, err := ssh.ParsePrivateKey(managementPEM)
	if err != nil {
		removeInstalledManagementKey()
		writeError(w, http.StatusInternalServerError, "could not load the generated key")
		return
	}
	if _, err := verifyDeviceSSH(ctx, hostPort, "root", signer, found.HostKeyFingerprint); err != nil {
		removeInstalledManagementKey()
		writeError(w, http.StatusBadGateway, "the key was installed but key login did not verify")
		return
	}
	ciphertext, err := encryptSecret(encKey, managementPEM)
	if err != nil {
		removeInstalledManagementKey()
		writeError(w, http.StatusInternalServerError, "could not protect the SSH credential")
		return
	}
	name := found.Hostname
	if name == "" {
		name = found.Address
	}
	req := bootstrapRequest{
		Name: name, Address: found.Address, Role: "access_point", Username: "root",
		ExpectedFingerprint: found.HostKeyFingerprint,
	}
	var d device
	if in.KeepExisting {
		req.DeviceID = existing.ID
		d, err = a.fcReAdopt(ctx, user.ID, existing.ID, req, ciphertext, found.MAC, run.AddressMode == "follow")
	} else {
		d, err = a.fcStoreAdopted(ctx, user.ID, req, ciphertext, found.MAC, run.AddressMode == "follow")
	}
	if errors.Is(err, errDeviceAddressTaken) {
		removeInstalledManagementKey()
		writeErrorCode(w, http.StatusConflict, "device_exists", "A device with this address already exists.")
		return
	}
	if err != nil {
		removeInstalledManagementKey()
		writeError(w, http.StatusInternalServerError, "the key could not be saved")
		return
	}
	// Remove the temporary setup key over the new management-key session and read back
	// /etc/dropbear/authorized_keys to verify it is gone.
	warning := firstContactRemoveAndVerifySetupKey(ctx, hostPort, signer, found.HostKeyFingerprint, d.ID, run.PublicKey)
	a.fcDeleteRun(ctx, run.ID)
	details := map[string]any{"address": found.Address, "mac_hint": maskMAC(found.MAC)}
	if in.KeepExisting {
		details["re_adopt"] = true
	}
	if warning != "" {
		details["warning"] = warning
	}
	a.fcAudit(ctx, user.ID, "first_contact.adopt", "device", d.ID, details)
	writeJSON(w, http.StatusCreated, firstContactAdoptResponse{device: d, Warning: warning})
}

// auditFirstContact writes one audit row without a caller transaction. It carries no key text.
func (a *app) auditFirstContact(ctx context.Context, userID, action, kind, id string, details map[string]any) {
	if a.db == nil {
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if insertAuditEvent(ctx, tx, userID, action, kind, id, details) == nil {
		_ = tx.Commit(ctx)
	}
}

// firstContactInstallKey appends the management key over the setup-key session.
func firstContactInstallKey(ctx context.Context, hostPort string, privatePEM []byte, fingerprint, authorizedLine string) error {
	client, err := firstContactClient(ctx, hostPort, privatePEM, fingerprint)
	if err != nil {
		return err
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	session.Stdin = strings.NewReader(authorizedLine + "\n")
	return session.Run(installKeyCommand)
}

func firstContactRemoveKey(ctx context.Context, hostPort string, privatePEM []byte, fingerprint, publicLine string) error {
	client, err := firstContactClient(ctx, hostPort, privatePEM, fingerprint)
	if err != nil {
		return err
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	session.Stdin = strings.NewReader(strings.TrimSpace(publicLine) + "\n")
	return session.Run(removeKeyCommand)
}

func authorizedKeysContains(contents, keyLine string) bool {
	target := strings.TrimSpace(keyLine)
	if target == "" {
		return false
	}
	for _, line := range strings.Split(contents, "\n") {
		if strings.TrimSpace(line) == target {
			return true
		}
	}
	return false
}

// firstContactRemoveAndVerifySetupKey removes the temporary setup public key using the new
// management-key session and reads back /etc/dropbear/authorized_keys to verify it is absent.
// On failure it records an activity error and returns a plain-language warning (never key text).
func firstContactRemoveAndVerifySetupKey(ctx context.Context, hostPort string, signer ssh.Signer, fingerprint, deviceID, setupPublicKey string) string {
	started := time.Now()
	seq := deviceActivity.start(deviceID, removeSetupKeyActivity)
	finishErr := func(msg string) string {
		deviceActivity.finish(deviceID, seq, operationResult{
			Status: "error", Error: msg, Duration: time.Since(started).Milliseconds(),
		})
		return msg
	}

	deadline := time.Now().Add(bootstrapTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	client, err := dialPinnedSSH(ctx, hostPort, "root", signer, fingerprint, deadline)
	if err != nil {
		return finishErr(setupKeyRemovalWarning)
	}
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer stop()

	rmSession, err := client.NewSession()
	if err != nil {
		return finishErr(setupKeyRemovalWarning)
	}
	rmSession.Stdin = strings.NewReader(strings.TrimSpace(setupPublicKey) + "\n")
	rmErr := rmSession.Run(removeKeyCommand)
	_ = rmSession.Close()
	if rmErr != nil {
		return finishErr(setupKeyRemovalWarning)
	}

	readSession, err := client.NewSession()
	if err != nil {
		return finishErr(setupKeyRemovalWarning)
	}
	out, readErr := readSession.Output(readAuthorizedKeysCommand)
	_ = readSession.Close()
	if readErr != nil || authorizedKeysContains(string(out), setupPublicKey) {
		return finishErr(setupKeyRemovalWarning)
	}
	deviceActivity.finish(deviceID, seq, operationResult{
		Status: "ok", Duration: time.Since(started).Milliseconds(),
	})
	return ""
}

func firstContactClient(ctx context.Context, hostPort string, privatePEM []byte, fingerprint string) (*ssh.Client, error) {
	signer, err := ssh.ParsePrivateKey(privatePEM)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	return dialPinnedSSH(ctx, hostPort, "root", signer, fingerprint, deadline)
}
