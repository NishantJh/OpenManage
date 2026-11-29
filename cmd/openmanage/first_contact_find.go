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

	"golang.org/x/crypto/ssh"
)

// AE2 (docs/handoffs/ext-ao-easy.md): find the AP the person just prepared. The app scans a
// private subnet, tries the run's setup key on TCP 22 only, and reads a few facts. It never
// writes to a device here; adopt does the one write (the normal management key) after the
// person taps "Add it".

const (
	firstContactScanWindow = 90 * time.Second
	firstContactScanMax    = 510 // a /23
	firstContactProbePort  = "22"
)

// Vars so a test can pace the scan without waiting a real minute.
var (
	firstContactScanPace     = 50 * time.Millisecond // 20 hosts/s
	firstContactProbeTimeout = 300 * time.Millisecond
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
}

// firstContactFindCache remembers the last find per run so adopt can use the address the
// person saw. In memory only; a restart just means finding again.
type firstContactFindCache struct {
	mu   sync.Mutex
	byID map[string][]firstContactFound
}

func (c *firstContactFindCache) set(runID string, found []firstContactFound) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byID == nil {
		c.byID = map[string][]firstContactFound{}
	}
	c.byID[runID] = found
}

func (c *firstContactFindCache) get(runID, mac string) (firstContactFound, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, f := range c.byID[runID] {
		if strings.EqualFold(f.MAC, mac) {
			return f, true
		}
	}
	return firstContactFound{}, false
}

var firstContactFinds firstContactFindCache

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

// firstContactProbe tries the run's setup key on one host and reads the facts. A host that
// does not accept the key is not a match and is not tried again.
func firstContactProbe(ctx context.Context, address string, privatePEM []byte, expectedFingerprint string) (firstContactFound, error) {
	signer, err := ssh.ParsePrivateKey(privatePEM)
	if err != nil {
		return firstContactFound{}, err
	}
	hostPort := net.JoinHostPort(address, firstContactProbePort)
	var lastErr error
	for _, algorithms := range hostKeyAlgorithmFamilies {
		var observed string
		// Discovery learns the host key; adopt and AE3 pin the exact fingerprint.
		callback := func(_ string, _ net.Addr, key ssh.PublicKey) error {
			observed = ssh.FingerprintSHA256(key)
			return nil
		}
		if expectedFingerprint != "" {
			callback = pinnedHostKeyCallback(expectedFingerprint, &observed)
		}
		config := &ssh.ClientConfig{
			User:              "root",
			Auth:              []ssh.AuthMethod{ssh.PublicKeys(signer)},
			HostKeyCallback:   callback,
			HostKeyAlgorithms: algorithms,
			Timeout:           5 * time.Second,
		}
		dialer := net.Dialer{Timeout: 5 * time.Second}
		conn, err := dialer.DialContext(ctx, "tcp", hostPort)
		if err != nil {
			return firstContactFound{}, err
		}
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		sshConn, channels, requests, err := ssh.NewClientConn(conn, hostPort, config)
		if err != nil {
			conn.Close()
			lastErr = err
			continue
		}
		client := ssh.NewClient(sshConn, channels, requests)
		session, err := client.NewSession()
		if err != nil {
			client.Close()
			lastErr = err
			continue
		}
		out, err := session.Output(firstContactFactsCommand)
		session.Close()
		client.Close()
		if err != nil {
			lastErr = err
			continue
		}
		return parseFirstContactFacts(address, out, observed), nil
	}
	if lastErr == nil {
		lastErr = errors.New("no SSH host key offered")
	}
	return firstContactFound{}, lastErr
}

// firstContactFindHandler serves POST /api/first-contact/find. Admin only, private subnet
// only, TCP 22 only, bounded to a /23 and 90 s. It writes nothing.
func (a *app) firstContactFindHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "first_contact_find") {
		return
	}
	var in firstContactFindRequest
	if err := decodeJSONBody(w, r, 2048, &in); err != nil || !validUUID(in.SetupRunID) {
		writeError(w, http.StatusBadRequest, "setup_run_id is required")
		return
	}
	run, privatePEM, err := a.loadFirstContactRun(r.Context(), in.SetupRunID)
	if err != nil {
		writeError(w, http.StatusConflict, "this setup run has expired; start again")
		return
	}
	defer zeroBytes(privatePEM)
	subnet := strings.TrimSpace(in.Subnet)
	if subnet == "" {
		subnet = firstContactPCSubnet(r.RemoteAddr)
	}
	hosts, err := firstContactScanHosts(subnet)
	if err != nil {
		writeJSON(w, http.StatusOK, firstContactFindResponse{Found: []firstContactFound{}, Fallback: "type_address"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), firstContactScanWindow)
	defer cancel()
	found := []firstContactFound{}
	scanned := 0
	for _, host := range hosts {
		if ctx.Err() != nil {
			break
		}
		scanned++
		if probeTCP(ctx, host, firstContactProbePort, firstContactProbeTimeout) == nil {
			if f, err := firstContactProbe(ctx, host, privatePEM, ""); err == nil && f.MAC != "" {
				found = append(found, f)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(firstContactScanPace):
		}
	}
	firstContactFinds.set(run.ID, found)
	user := r.Context().Value(userContextKey).(authUser)
	a.auditFirstContact(r.Context(), user.ID, "first_contact.find", "setup_run", run.ID,
		map[string]any{"scanned": scanned, "found": len(found)})
	resp := firstContactFindResponse{Found: found, Scanned: scanned, Done: true}
	if len(found) == 0 {
		resp.Fallback = "type_address"
	}
	writeJSON(w, http.StatusOK, resp)
}

// firstContactPCSubnet is the PC's own /24 from the request source, or "" when it is not a
// private IPv4 address.
func firstContactPCSubnet(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return ""
	}
	p, err := ip.Prefix(24)
	if err != nil {
		return ""
	}
	return p.String()
}

// firstContactAdoptHandler serves POST /api/first-contact/adopt. It pins the host key, installs
// the normal management key over the setup-key session, stores the device, removes the setup
// key and deletes the run.
func (a *app) firstContactAdoptHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "first_contact_adopt") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var in struct {
		SetupRunID string `json:"setup_run_id"`
		MAC        string `json:"mac"`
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
	run, privatePEM, err := a.loadFirstContactRun(r.Context(), in.SetupRunID)
	if err != nil {
		writeError(w, http.StatusConflict, "this setup run has expired; start again")
		return
	}
	defer zeroBytes(privatePEM)
	found, ok := firstContactFinds.get(run.ID, mac)
	if !ok {
		writeError(w, http.StatusConflict, "find the device again before adding it")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), bootstrapTimeout)
	defer cancel()
	hostPort := net.JoinHostPort(found.Address, "22")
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
	signer, err := ssh.ParsePrivateKey(managementPEM)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the generated key")
		return
	}
	if _, err := verifyDeviceSSH(ctx, hostPort, "root", signer, found.HostKeyFingerprint); err != nil {
		writeError(w, http.StatusBadGateway, "the key was installed but key login did not verify")
		return
	}
	encKey, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "SSH enrollment is disabled: the server encryption key is not configured")
		return
	}
	ciphertext, err := encryptSecret(encKey, managementPEM)
	if err != nil {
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
	d, err := a.storeBootstrap(ctx, user.ID, req, ciphertext)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the key could not be saved")
		return
	}
	if run.AddressMode == "follow" {
		_, _ = a.db.Exec(ctx, `UPDATE devices SET address_mode='follow',follow_misses=0 WHERE id=$1`, d.ID)
	}
	// The normal key works now; take the setup key back off the device.
	_ = firstContactRemoveKey(ctx, hostPort, privatePEM, found.HostKeyFingerprint, run.PublicKey)
	a.deleteFirstContactRun(ctx, run.ID)
	a.auditFirstContact(ctx, user.ID, "first_contact.adopt", "device", d.ID,
		map[string]any{"address": found.Address, "mac_hint": maskMAC(found.MAC)})
	writeJSON(w, http.StatusCreated, d)
}

// auditFirstContact writes one audit row without a caller transaction. It carries no key text.
func (a *app) auditFirstContact(ctx context.Context, userID, action, kind, id string, details map[string]any) {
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
	session.Stdin = strings.NewReader(publicLine + "\n")
	return session.Run(removeKeyCommand)
}

func firstContactClient(ctx context.Context, hostPort string, privatePEM []byte, fingerprint string) (*ssh.Client, error) {
	signer, err := ssh.ParsePrivateKey(privatePEM)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, algorithms := range hostKeyAlgorithmFamilies {
		var observed string
		config := &ssh.ClientConfig{
			User:              "root",
			Auth:              []ssh.AuthMethod{ssh.PublicKeys(signer)},
			HostKeyCallback:   pinnedHostKeyCallback(fingerprint, &observed),
			HostKeyAlgorithms: algorithms,
			Timeout:           5 * time.Second,
		}
		dialer := net.Dialer{Timeout: 5 * time.Second}
		conn, err := dialer.DialContext(ctx, "tcp", hostPort)
		if err != nil {
			return nil, err
		}
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		sshConn, channels, requests, err := ssh.NewClientConn(conn, hostPort, config)
		if err != nil {
			conn.Close()
			lastErr = err
			continue
		}
		return ssh.NewClient(sshConn, channels, requests), nil
	}
	if lastErr == nil {
		lastErr = errors.New("no SSH host key offered")
	}
	return nil, lastErr
}
