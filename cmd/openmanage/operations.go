package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/ssh"
)

// Every SSH action against a device goes through this file. An operation is a named,
// server-owned definition; callers pick operations by name and never supply command
// text. Health checks and monitoring use the read-only operations below. Write
// operations run only through runWrite, from the controlled change workflows in
// config_changes.go and config_change_batch.go, which audit transactionally and
// arrange a timed rollback.
// Their parameters travel on stdin as one JSON line, never inside the command.

type operationClass string

const (
	operationRead  operationClass = "read"
	operationWrite operationClass = "write"
)

// auditPolicy says how an operation's outcome must be recorded. Read-only operations
// may audit best-effort, so a failed audit write never hides a device result. Write
// operations must audit in the same transaction as the state change they make.
type auditPolicy string

const (
	auditBestEffort    auditPolicy = "best_effort"
	auditTransactional auditPolicy = "transactional"
)

type operation struct {
	Name        string
	Label       string
	Class       operationClass
	Roles       []string // roles allowed to start it from the API; system jobs bypass this
	Timeout     time.Duration
	OutputLimit int
	Audit       auditPolicy
	command     string
}

const (
	healthCheckTimeout = 20 * time.Second
	healthOutputLimit  = 8 * 1024
	operationErrLimit  = 1024
)

var readOnlyRoles = rolesAll

func readOperation(name, label, command string) operation {
	return operation{
		Name: name, Label: label, Class: operationRead, Roles: readOnlyRoles,
		Timeout: healthCheckTimeout, OutputLimit: healthOutputLimit, Audit: auditBestEffort,
		command: command,
	}
}

// healthOperations is the read-only set run by on-demand health checks and monitoring. The LAN
// address is read separately and best effort (C9): a missing br-lan must never degrade health.
var healthOperations = []operation{
	readOperation("system_board", "System information", "ubus call system board"),
	readOperation("uptime", "Uptime and load", "uptime"),
	readOperation("memory", "Memory", "free"),
	readOperation("overlay_storage", "Overlay storage", "df -h /overlay"),
}

// bridgeMACOperation reads the LAN bridge's own hardware address (connections C9). Every stock
// OpenWrt device names its LAN bridge br-lan; the file is read-only and needs no package. It is
// best effort: a device without br-lan answers with an error, and that is not a health failure.
var bridgeMACOperation = readOperation("bridge_mac", "LAN address", "cat /sys/class/net/br-lan/address")

func (op operation) allows(role string) bool {
	for _, allowed := range op.Roles {
		if allowed == role {
			return true
		}
	}
	return false
}

// requireOperationRoles answers 401 or 403, as requireAnyRole does, unless the
// caller's role may start every operation in ops.
func requireOperationRoles(w http.ResponseWriter, r *http.Request, ops []operation) bool {
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return false
	}
	for _, op := range ops {
		if !op.allows(user.Role) {
			writeError(w, http.StatusForbidden, "insufficient role for this action")
			return false
		}
	}
	return true
}

type operationResult struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Status   string `json:"status"`
	Output   string `json:"output,omitempty"`
	Error    string `json:"error,omitempty"`
	Duration int64  `json:"duration_ms"`
	// Stderr is the device's own error text (bounded) for a failed command. It never goes to the
	// API; callers that surface it must trim it and use it only for operations whose errors
	// cannot echo a secret (a section name, not a value).
	Stderr string `json:"-"`
}

// errConnectionDropped is the result when the link closes before the command reports an
// exit status. A restart that cuts its own SSH channel ends this way.
const errConnectionDropped = "connection closed before the device reported a result"

var errWriteOperationDisabled = errors.New("write operations are not enabled")

// Errors from loadDeviceTarget. Each caller maps them to its own response.
var (
	errTargetNotFound       = errors.New("device not found")
	errTargetNotPrivate     = errors.New("device address is not a private IP")
	errTargetNotEnrolled    = errors.New("device is not enrolled")
	errTargetKeyUnavailable = errors.New("server encryption key is unavailable")
	errTargetDecrypt        = errors.New("stored credential could not be decrypted")
	errTargetBadCredential  = errors.New("stored credential is not a supported private key")
)

type deviceTarget struct {
	ID          string
	Name        string
	Address     string
	Username    string
	Fingerprint string
	signer      ssh.Signer
}

// loadDeviceTarget loads a device and its decrypted credential, enforcing the
// private-address boundary before any credential is read.
func (a *app) loadDeviceTarget(ctx context.Context, deviceID string) (deviceTarget, error) {
	var address string
	err := a.db.QueryRow(ctx, "SELECT address FROM devices WHERE id=$1", deviceID).Scan(&address)
	if errors.Is(err, pgx.ErrNoRows) {
		return deviceTarget{ID: deviceID}, errTargetNotFound
	}
	if err != nil {
		return deviceTarget{ID: deviceID}, err
	}
	if !isPrivateDeviceIP(address) {
		return deviceTarget{ID: deviceID, Address: address}, errTargetNotPrivate
	}
	return a.loadDeviceTargetAt(ctx, deviceID, address)
}

// deviceSession is one pinned SSH connection used for a sequence of operations.
type deviceSession struct {
	client    *ssh.Client
	done      chan struct{}
	closeOnce sync.Once
	deviceID  string // set by openDeviceSession; names the device in the activity log
	// Set only by openPooledDeviceSession (ssh_pool.go).
	ctx     context.Context
	pool    *pooledConn
	target  deviceTarget
	timeout time.Duration
}

// openDeviceSession dials the target with its pinned host key. The connection is
// closed when ctx ends, so a hung device cannot hold a worker past its deadline.
// Network failures return *sshDialError, as dialPinnedSSH does.
func openDeviceSession(ctx context.Context, target deviceTarget, timeout time.Duration) (*deviceSession, error) {
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	client, err := dialPinnedSSH(ctx, net.JoinHostPort(target.Address, "22"), target.Username, target.signer, target.Fingerprint, deadline)
	if err != nil {
		return nil, err
	}
	s := watchDeviceSession(ctx, client)
	s.deviceID = target.ID
	return s, nil
}

func watchDeviceSession(ctx context.Context, client *ssh.Client) *deviceSession {
	s := &deviceSession{client: client, done: make(chan struct{})}
	go func() {
		select {
		case <-ctx.Done():
			_ = client.Close()
		case <-s.done:
		}
	}()
	return s
}

func (s *deviceSession) Close() {
	s.closeOnce.Do(func() {
		close(s.done)
		if s.pool != nil {
			s.pool.release() // the connection stays pooled for the next poll
			return
		}
		if s.client != nil {
			_ = s.client.Close()
		}
	})
}

// run executes one read operation with its own timeout and output limit. Results
// never include stderr or raw SSH errors.
func (s *deviceSession) run(op operation) operationResult {
	if op.Class != operationRead {
		return operationResult{Name: op.Name, Label: op.Label, Status: "error", Error: errWriteOperationDisabled.Error()}
	}
	return s.execute(op, nil)
}

// runWrite executes a write operation with input marshalled to a single JSON line
// on stdin. Only the controlled change workflow calls it.
func (s *deviceSession) runWrite(op operation, input any) operationResult {
	if op.Class != operationWrite {
		return operationResult{Name: op.Name, Label: op.Label, Status: "error", Error: "not a write operation"}
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return operationResult{Name: op.Name, Label: op.Label, Status: "error", Error: "invalid operation input"}
	}
	return s.execute(op, append(payload, '\n'))
}

// runReadInput executes a read operation whose target or parameters travel as one JSON
// line on stdin. The operation itself stays fixed and server-owned; callers validate the
// values, and no command text comes from the browser.
func (s *deviceSession) runReadInput(op operation, input any) operationResult {
	if op.Class != operationRead {
		return operationResult{Name: op.Name, Label: op.Label, Status: "error", Error: errWriteOperationDisabled.Error()}
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return operationResult{Name: op.Name, Label: op.Label, Status: "error", Error: "invalid operation input"}
	}
	return s.execute(op, append(payload, '\n'))
}

func (s *deviceSession) execute(op operation, stdin []byte) operationResult {
	raw, result := s.executeRaw(op, stdin)
	result.Output = strings.TrimSpace(string(raw))
	return result
}

// runWriteFixed executes a write operation that takes no input. It sends no stdin, so a
// command that exits at once cannot fail on a write to a closed channel.
func (s *deviceSession) runWriteFixed(op operation) operationResult {
	if op.Class != operationWrite {
		return operationResult{Name: op.Name, Label: op.Label, Status: "error", Error: "not a write operation"}
	}
	return s.execute(op, nil)
}

// runWriteRaw executes a write operation with raw bytes on stdin (for example a backup archive,
// tagged crontab block, or passphrase sent out of argv). Only controlled server workflows call it.
func (s *deviceSession) runWriteRaw(op operation, stdin []byte) operationResult {
	if op.Class != operationWrite {
		return operationResult{Name: op.Name, Label: op.Label, Status: "error", Error: "not a write operation"}
	}
	if stdin == nil {
		stdin = []byte{}
	}
	return s.execute(op, stdin)
}

// runBinary executes a read operation whose output is binary (a backup archive). The
// bytes are returned untouched and never placed in the result, so they cannot reach a
// log or an API response by accident.
func (s *deviceSession) runBinary(op operation) ([]byte, operationResult) {
	if op.Class != operationRead {
		return nil, operationResult{Name: op.Name, Label: op.Label, Status: "error", Error: errWriteOperationDisabled.Error()}
	}
	return s.executeRaw(op, nil)
}

func (s *deviceSession) executeRaw(op operation, stdin []byte) ([]byte, operationResult) {
	result := operationResult{Name: op.Name, Label: op.Label}
	start := time.Now()
	var raw []byte
	seq := deviceActivity.start(s.deviceID, op)
	finish := func(status, msg string) ([]byte, operationResult) {
		result.Status, result.Error = status, msg
		result.Duration = time.Since(start).Milliseconds()
		deviceActivity.finish(s.deviceID, seq, result)
		return raw, result
	}
	session, err := s.client.NewSession()
	if err != nil && s.reconnect() {
		session, err = s.client.NewSession() // pooled link was dropped: one fresh login
	}
	if err != nil {
		return finish("error", "could not open SSH session")
	}
	defer session.Close()
	stdout := &boundedBuffer{limit: op.OutputLimit}
	session.Stdout = stdout
	stderr := &boundedBuffer{limit: operationErrLimit}
	session.Stderr = stderr
	if stdin != nil {
		session.Stdin = bytes.NewReader(stdin)
	}
	err, timedOut := s.waitRun(session, op)
	raw = []byte(stdout.String())
	switch {
	case err == nil:
		return finish("ok", "")
	case timedOut:
		return finish("error", "command timed out")
	case errors.As(err, new(*ssh.ExitMissingError)):
		return finish("error", errConnectionDropped)
	case strings.Contains(err.Error(), "output limit exceeded"):
		return finish("error", "device output exceeded the allowed limit")
	default:
		result.Stderr = strings.TrimSpace(stderr.String())
		if msg := feedGuardError(result.Stderr); msg != "" {
			return finish("error", msg)
		}
		return finish("error", "command failed or is unsupported by this firmware")
	}
}

// abandonGrace is how long a read may take to end after its session is closed.
const abandonGrace = 2 * time.Second

// writeGraceMax caps the extra wait for a slow write.
const writeGraceMax = 30 * time.Second

var errCommandAbandoned = errors.New("command did not end")

// waitRun runs op and returns when it ends, or when its time limit (or, on a pooled
// link, the poll's context) passes. Closing a session does not end a stuck command:
// dropbear answers only when the process exits. So after the close this waits a short
// grace and then leaves the command behind. A write gets a longer grace (its limit,
// at most writeGraceMax), so a slow change is not overtaken by the next step.
func (s *deviceSession) waitRun(session *ssh.Session, op operation) (error, bool) {
	done := make(chan error, 1)
	go func() { done <- session.Run(op.command) }()
	var cancelled <-chan struct{} // a pooled link is not closed on cancel
	if s.pool != nil && s.ctx != nil {
		cancelled = s.ctx.Done()
	}
	timer := time.NewTimer(op.Timeout)
	defer timer.Stop()
	timedOut := false
	select {
	case err := <-done:
		return err, false
	case <-timer.C:
		timedOut = true
	case <-cancelled:
	}
	grace := abandonGrace
	if op.Class == operationWrite {
		grace = min(op.Timeout, writeGraceMax) // stays inside the route limits
	}
	go func() { _ = session.Close() }()
	select {
	case err := <-done:
		return err, timedOut
	case <-time.After(grace):
		if timedOut {
			return errCommandAbandoned, true
		}
		return &ssh.ExitMissingError{}, false
	}
}
