package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/ssh"
)

// Password bootstrap: the administrator supplies the router's root password once.
// OpenManage uses it for a single pinned SSH login to install a freshly generated
// key, then verifies key login and forgets the password. The password is never
// stored, logged, or audited.

const bootstrapTimeout = 15 * time.Second

// bootstrapLimiter bounds root-password guesses per target address: five wrong
// passwords block that address for ten minutes.
var bootstrapLimiter = newLoginRateLimiter(5, 10*time.Minute, 10*time.Minute, 256)

const (
	bootstrapCodeNoPassword   = "no_root_password"
	bootstrapCodePasswordBad  = "ssh_password_rejected"
	bootstrapCodeInstallError = "key_install_failed"
)

// installKeyCommand is fixed. The public key arrives on stdin (never interpolated
// into the command), is appended to dropbear's authorized_keys once, and the file
// is kept private to root.
const installKeyCommand = `umask 077; f=/etc/dropbear/authorized_keys; mkdir -p /etc/dropbear && touch "$f" && chmod 600 "$f" && IFS= read -r k && [ -n "$k" ] && { grep -qxF "$k" "$f" || { [ -z "$(tail -c1 "$f")" ] || echo >> "$f"; printf '%s\n' "$k" >> "$f"; }; }`

// removeKeyCommand is the undo of installKeyCommand: the key line arrives on stdin and every
// exact copy is dropped from authorized_keys, keeping the file private to root. grep exits 1
// when nothing is left, which is fine; any other failure leaves the file untouched.
const removeKeyCommand = `umask 077; f=/etc/dropbear/authorized_keys; IFS= read -r k && [ -n "$k" ] && [ -f "$f" ] && { grep -vxF "$k" "$f" > "$f.om"; rc=$?; [ "$rc" -le 1 ] && cat "$f.om" > "$f"; r=$?; rm -f "$f.om"; [ "$r" -eq 0 ]; }`

var removeKeyActivity = operation{Label: "Remove management key", Class: operationWrite, command: removeKeyCommand}

// installKeyActivity names the key install in the device activity log.
var installKeyActivity = operation{Label: "Install management key", Class: operationWrite, command: installKeyCommand}

type bootstrapProbeRequest struct {
	Address string `json:"address"`
}

type bootstrapProbeResponse struct {
	Address     string `json:"address"`
	Fingerprint string `json:"host_key_fingerprint"`
	Algorithm   string `json:"algorithm"`
}

type bootstrapRequest struct {
	// DeviceID, when set, bootstraps an inventory device that has no credential yet
	// instead of creating a new one. Its address comes from the inventory.
	DeviceID            string `json:"device_id"`
	Name                string `json:"name"`
	Address             string `json:"address"`
	Role                string `json:"role"`
	DHCPHost            *bool  `json:"dhcp_host"` // nil keeps the stored value of an existing device
	Username            string `json:"username"`
	Password            string `json:"password"`
	ExpectedFingerprint string `json:"expected_fingerprint"`
	AdminPassword       string `json:"admin_password"` // OpenManage user's own password, not the device's
}

// generateManagementKey returns a new ed25519 key as an unencrypted OpenSSH private
// key plus the matching authorized_keys line.
func generateManagementKey() (privatePEM []byte, authorizedLine string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, "openmanage")
	if err != nil {
		return nil, "", err
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return nil, "", err
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " openmanage"
	return pem.EncodeToMemory(block), line, nil
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// probeHostKey reads the device's SSH host-key fingerprint without authenticating.
func probeHostKey(ctx context.Context, hostPort string) (fingerprint, algorithm string, err error) {
	deadline := time.Now().Add(bootstrapTimeout)
	var lastErr error
	for _, algorithms := range hostKeyAlgorithmFamilies {
		var seen, seenAlgo string
		config := &ssh.ClientConfig{
			User:              "root",
			HostKeyAlgorithms: algorithms,
			Timeout:           time.Until(deadline),
			HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
				seen, seenAlgo = ssh.FingerprintSHA256(key), key.Type()
				return errors.New("probe only")
			},
		}
		dialer := net.Dialer{Deadline: deadline}
		conn, derr := dialer.DialContext(ctx, "tcp", hostPort)
		if derr != nil {
			return "", "", &sshDialError{derr}
		}
		_ = conn.SetDeadline(deadline)
		_, _, _, herr := ssh.NewClientConn(conn, hostPort, config)
		conn.Close()
		if seen != "" {
			return seen, seenAlgo, nil
		}
		lastErr = herr
	}
	if lastErr == nil {
		lastErr = errors.New("no host key offered")
	}
	return "", "", lastErr
}

func (a *app) bootstrapProbe(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "bootstrap_probe") {
		return
	}
	var req bootstrapProbeRequest
	if err := decodeJSONBody(w, r, deviceBodyLimit, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, enrollCodeInvalidRequest, "Invalid request")
		return
	}
	req.Address = strings.TrimSpace(req.Address)
	if !isPrivateDeviceIP(req.Address) {
		writeErrorCode(w, http.StatusUnprocessableEntity, enrollCodeAddressRejected, "Only private IP addresses are accepted; DNS names, link-local, and public addresses are rejected")
		return
	}
	fp, algo, err := probeHostKey(r.Context(), net.JoinHostPort(req.Address, "22"))
	if err != nil {
		status, code, message := classifyEnrollmentSSHError(err)
		writeErrorCode(w, status, code, message)
		return
	}
	writeJSON(w, http.StatusOK, bootstrapProbeResponse{Address: req.Address, Fingerprint: fp, Algorithm: algo})
}

func (a *app) bootstrapDevice(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "bootstrap_device") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	encKey, err := encryptionKey()
	if errors.Is(err, errEncryptionKeyInvalid) {
		writeErrorCode(w, http.StatusServiceUnavailable, enrollCodeKeyInvalid, "SSH enrollment is disabled: server encryption key is not a base64-encoded 32-byte key")
		return
	}
	if err != nil {
		writeErrorCode(w, http.StatusServiceUnavailable, enrollCodeKeyMissing, "SSH enrollment is disabled: server encryption key is not configured")
		return
	}
	var req bootstrapRequest
	if err := decodeJSONBody(w, r, enrollmentBodyLimit, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, enrollCodeInvalidRequest, "Invalid request")
		return
	}
	password := []byte(req.Password)
	req.Password = ""
	defer zeroBytes(password)

	req.Name = strings.TrimSpace(req.Name)
	req.Address = strings.TrimSpace(req.Address)
	req.Username = strings.TrimSpace(req.Username)
	req.ExpectedFingerprint = strings.TrimSpace(req.ExpectedFingerprint)
	if req.Username != "" && req.Username != "root" {
		writeErrorCode(w, http.StatusBadRequest, enrollCodeInvalidRequest, "Only the root account is supported; its key file is /etc/dropbear/authorized_keys")
		return
	}
	req.Username = "root"
	if req.Role == "" {
		req.Role = "access_point"
	}
	if req.Name == "" {
		req.Name = req.Address
	}
	if !validDeviceRole(req.Role) || len(req.Name) > maxDeviceFieldLength || len(req.Username) > 128 || len(password) > 512 ||
		!strings.HasPrefix(req.ExpectedFingerprint, "SHA256:") || len(req.ExpectedFingerprint) > 100 {
		writeErrorCode(w, http.StatusBadRequest, enrollCodeInvalidRequest, "Address and the confirmed host-key fingerprint are required")
		return
	}
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	if req.DeviceID != "" {
		if !validUUID(req.DeviceID) {
			writeErrorCode(w, http.StatusBadRequest, enrollCodeInvalidRequest, "Invalid device ID")
			return
		}
		var enrolled bool
		err := a.db.QueryRow(r.Context(), `SELECT d.name, d.address, EXISTS(SELECT 1 FROM device_credentials c WHERE c.device_id=d.id) FROM devices d WHERE d.id=$1`, req.DeviceID).Scan(&req.Name, &req.Address, &enrolled)
		if errors.Is(err, pgx.ErrNoRows) {
			writeErrorCode(w, http.StatusNotFound, "device_not_found", "Device not found")
			return
		}
		if err != nil {
			writeErrorCode(w, http.StatusInternalServerError, enrollCodeServerError, "Could not load the device")
			return
		}
		if enrolled {
			writeErrorCode(w, http.StatusConflict, "already_enrolled", "This device already has an OpenManage key")
			return
		}
	}
	if !isPrivateDeviceIP(req.Address) {
		writeErrorCode(w, http.StatusUnprocessableEntity, enrollCodeAddressRejected, "Only private IP addresses are accepted; DNS names, link-local, and public addresses are rejected")
		return
	}

	if !a.verifyUserPassword(w, r, user.ID, req.AdminPassword, "your password is incorrect") {
		return
	}
	req.AdminPassword = ""

	if blocked, wait := bootstrapLimiter.isBlocked(req.Address, time.Now()); blocked {
		writeLoginRateLimited(w, wait)
		return
	}
	var existing int
	if req.DeviceID == "" {
		if err := a.db.QueryRow(r.Context(), "SELECT count(*) FROM devices WHERE address=$1", req.Address).Scan(&existing); err != nil {
			writeErrorCode(w, http.StatusInternalServerError, enrollCodeServerError, "Could not check existing devices")
			return
		}
	}
	if existing > 0 {
		writeErrorCode(w, http.StatusConflict, "device_exists", "A device with this address already exists. Remove it first, or use Enroll on its row.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), bootstrapTimeout)
	defer cancel()
	hostPort := net.JoinHostPort(req.Address, "22")

	privatePEM, authorizedLine, err := generateManagementKey()
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, enrollCodeServerError, "Could not generate a management key")
		return
	}
	defer zeroBytes(privatePEM)

	if status, code, message := installManagementKey(ctx, hostPort, req.Username, password, req.ExpectedFingerprint, authorizedLine, strings.ToLower(req.DeviceID)); code != "" {
		if code == bootstrapCodePasswordBad {
			bootstrapLimiter.recordFailure(req.Address, time.Now())
		}
		writeErrorCode(w, status, code, message)
		return
	}
	bootstrapLimiter.clear(req.Address)
	// The key is on the device now, so finish verifying and saving even if the
	// browser goes away, rather than leaving an untracked key behind.
	ctx, cancel = context.WithTimeout(context.WithoutCancel(r.Context()), bootstrapTimeout)
	defer cancel()
	// The password stays in memory (zeroed by the deferred call above) until the key is saved,
	// because a failed bootstrap uses it once more to take the key back off the device.
	removeKey := func() {
		rctx, rcancel := context.WithTimeout(context.WithoutCancel(r.Context()), bootstrapTimeout)
		defer rcancel()
		_, _, _ = removeManagementKey(rctx, hostPort, req.Username, password, req.ExpectedFingerprint, authorizedLine, strings.ToLower(req.DeviceID))
	}

	signer, err := ssh.ParsePrivateKey(privatePEM)
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, enrollCodeServerError, "Could not load the generated key")
		return
	}
	if _, err := verifyDeviceSSH(ctx, hostPort, req.Username, signer, req.ExpectedFingerprint); err != nil {
		status, code, message := classifyEnrollmentSSHError(err)
		removeKey()
		writeErrorCode(w, status, code, "The key was installed but key login did not verify, so it was taken off the device again: "+message)
		return
	}

	ciphertext, err := encryptSecret(encKey, privatePEM)
	if err != nil {
		removeKey()
		writeErrorCode(w, http.StatusInternalServerError, enrollCodeServerError, "Could not protect SSH credential")
		return
	}
	d, err := a.storeBootstrap(ctx, user.ID, req, ciphertext)
	if errors.Is(err, errDeviceAddressTaken) {
		removeKey()
		writeErrorCode(w, http.StatusConflict, "device_exists", "A device with this address was added at the same time. The new key was taken off the device again.")
		return
	}
	if err != nil {
		removeKey()
		writeErrorCode(w, http.StatusInternalServerError, enrollCodeServerError, "The key could not be saved, so it was taken off the device again; try again")
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

// installManagementKey logs in with the password against the pinned host key and
// appends authorizedLine to the device's authorized_keys. It returns a non-empty
// code on failure. The password is only handed to the SSH library.
func installManagementKey(ctx context.Context, hostPort, username string, password []byte, fingerprint, authorizedLine, deviceID string) (int, string, string) {
	return runKeyCommand(ctx, hostPort, username, password, fingerprint, authorizedLine, deviceID, installKeyActivity, installKeyCommand)
}

// removeManagementKey takes authorizedLine back out of authorized_keys over a password login.
// It is the clean-up after a bootstrap that installed the key but could not finish (S12).
func removeManagementKey(ctx context.Context, hostPort, username string, password []byte, fingerprint, authorizedLine, deviceID string) (int, string, string) {
	return runKeyCommand(ctx, hostPort, username, password, fingerprint, authorizedLine, deviceID, removeKeyActivity, removeKeyCommand)
}

func runKeyCommand(ctx context.Context, hostPort, username string, password []byte, fingerprint, authorizedLine, deviceID string, activity operation, command string) (int, string, string) {
	deadline := time.Now().Add(bootstrapTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	sawMismatch := false
	for _, algorithms := range hostKeyAlgorithmFamilies {
		var observed string
		passwordAsked := false
		config := &ssh.ClientConfig{
			User: username,
			Auth: []ssh.AuthMethod{ssh.PasswordCallback(func() (string, error) {
				passwordAsked = true
				return string(password), nil
			})},
			HostKeyCallback:   pinnedHostKeyCallback(fingerprint, &observed),
			HostKeyAlgorithms: algorithms,
			Timeout:           time.Until(deadline),
		}
		dialer := net.Dialer{Deadline: deadline}
		conn, err := dialer.DialContext(ctx, "tcp", hostPort)
		if err != nil {
			return http.StatusBadGateway, enrollCodeUnreachable, "Could not connect to SSH on the device"
		}
		_ = conn.SetDeadline(deadline)
		sshConn, channels, requests, err := ssh.NewClientConn(conn, hostPort, config)
		if err != nil {
			conn.Close()
			switch {
			case errors.Is(err, errHostKeyMismatch):
				sawMismatch = true
				continue
			case strings.Contains(err.Error(), "no common algorithm"):
				continue
			case isSSHTransportFailure(err):
				return http.StatusBadGateway, enrollCodeUnreachable, "Connected to TCP/22, but the SSH handshake did not complete"
			default:
				if len(password) == 0 {
					return http.StatusUnprocessableEntity, bootstrapCodePasswordBad, "This device has a root password set. Enter it, then try again"
				}
				return http.StatusUnprocessableEntity, bootstrapCodePasswordBad, "The device rejected the username or password"
			}
		}
		client := ssh.NewClient(sshConn, channels, requests)
		defer client.Close()
		stop := context.AfterFunc(ctx, func() { _ = client.Close() })
		defer stop()
		// A fresh OpenWrt device has no root password, so SSH lets the client in without one: that
		// is the expected path when the administrator left the password empty. When a password
		// was typed but never asked for, refuse as before (the typed password would be unused).
		if !passwordAsked && len(password) > 0 {
			return http.StatusUnprocessableEntity, bootstrapCodeNoPassword, "The device let OpenManage in without a password; set a root password first"
		}
		session, err := client.NewSession()
		if err != nil {
			return http.StatusBadGateway, bootstrapCodeInstallError, "Could not open an SSH session to install the key"
		}
		defer session.Close()
		session.Stdin = strings.NewReader(authorizedLine + "\n")
		session.Stderr = &boundedBuffer{limit: operationErrLimit}
		session.Stdout = &boundedBuffer{limit: operationErrLimit}
		// The key line travels on stdin and is never recorded; deviceID is empty for a
		// device that is not yet in the inventory, which records nothing.
		started := time.Now()
		seq := deviceActivity.start(deviceID, activity)
		err = session.Run(command)
		result := operationResult{Status: "ok", Duration: time.Since(started).Milliseconds()}
		if err != nil {
			result.Status, result.Error = "error", "the device refused to store the key"
		}
		deviceActivity.finish(deviceID, seq, result)
		if err != nil {
			return http.StatusBadGateway, bootstrapCodeInstallError, "The device refused to store the key"
		}
		return 0, "", ""
	}
	if sawMismatch {
		return http.StatusUnprocessableEntity, enrollCodeHostKeyMismatch, "The device's SSH host key did not match the confirmed fingerprint"
	}
	return http.StatusBadGateway, enrollCodeUnreachable, "The SSH handshake did not complete"
}

// storeBootstrap creates the device, its credential, and the audit event in one
// transaction. The audit details never include the password or key.
func (a *app) storeBootstrap(ctx context.Context, userID string, req bootstrapRequest, ciphertext []byte) (device, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := a.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return device{}, err
	}
	defer tx.Rollback(ctx)
	var d device
	if req.DeviceID != "" {
		err = tx.QueryRow(ctx, `UPDATE devices SET status='online', role=$2, dhcp_host=COALESCE($3,dhcp_host), last_seen_at=NOW() WHERE id=$1 RETURNING id::text,name,address,model,firmware,status,last_seen_at,created_at,FALSE,role,dhcp_host,FALSE`,
			req.DeviceID, req.Role, req.DHCPHost).
			Scan(&d.ID, &d.Name, &d.Address, &d.Model, &d.Firmware, &d.Status, &d.LastSeenAt, &d.CreatedAt, &d.ConfigDrift, &d.Role, &d.DHCPHost, &d.WifiAbsent)
	} else if err = claimDeviceAddress(ctx, tx, req.Address); err == nil {
		err = tx.QueryRow(ctx, `INSERT INTO devices(name,address,model,firmware,status,role,dhcp_host,last_seen_at) VALUES($1,$2,'','','online',$3,COALESCE($4,FALSE),NOW()) RETURNING id::text,name,address,model,firmware,status,last_seen_at,created_at,FALSE,role,dhcp_host,FALSE`,
			req.Name, req.Address, req.Role, req.DHCPHost).
			Scan(&d.ID, &d.Name, &d.Address, &d.Model, &d.Firmware, &d.Status, &d.LastSeenAt, &d.CreatedAt, &d.ConfigDrift, &d.Role, &d.DHCPHost, &d.WifiAbsent)
	}
	if err == nil {
		_, err = tx.Exec(ctx,
			"INSERT INTO device_credentials (device_id, username, private_key_ciphertext, host_key_fingerprint, updated_at) VALUES ($1,$2,$3,$4,NOW())",
			d.ID, req.Username, ciphertext, req.ExpectedFingerprint)
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufDevice, d.ID, userID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, userID, "device.bootstrapped", "device", d.ID, map[string]string{
			"username": req.Username, "host_key_fingerprint": req.ExpectedFingerprint, "address": req.Address,
		})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	d.Enrollable = true
	d.HasKey = err == nil
	return d, err
}
