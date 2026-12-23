package main

import (
	"context"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// L11: SSH keys and device password (docs/dev/settings-full.md 5.7, P2/P9).
//
// Only fixed, typed operations run on the device: read authorized_keys, append one key line,
// remove one exact key line, set the root password from stdin. Every change needs the signed-in
// admin's password. OpenManage's own key can never be removed. The device password is generated
// here, shown once, and never stored, logged or audited. Audits carry key fingerprints only.

const authorizedKeysFile = "/etc/dropbear/authorized_keys"

var (
	opReadAuthorizedKeys = readOperation("read_authorized_keys", "Read SSH keys",
		`head -c 65536 `+authorizedKeysFile+` 2>/dev/null; true`)
	opAddAuthorizedKey    = ubusWriteOperation("add_ssh_key", "Add SSH key", installKeyCommand)
	opRemoveAuthorizedKey = ubusWriteOperation("remove_ssh_key", "Remove SSH key", removeKeyCommand)
)

var sshKeyCommentPattern = regexp.MustCompile(`^[A-Za-z0-9 _.@:+=/-]{0,64}$`)

// sshKeyView is one key on the device. The key itself is public, but only its fingerprint is
// ever returned, audited or logged.
type sshKeyView struct {
	Fingerprint string `json:"fingerprint"`
	Type        string `json:"type"`
	Comment     string `json:"comment"`
	OpenManage  bool   `json:"openmanage"`
	Options     bool   `json:"has_options,omitempty"`
}

type sshKeyEntry struct {
	view sshKeyView
	line string // exact file line, used only to remove it
}

// parseAuthorizedKeys lists the readable keys. Comment lines and lines that do not parse are
// skipped; unreadable counts the latter so the page can say so.
func parseAuthorizedKeys(content, ownFingerprint string) (keys []sshKeyEntry, unreadable int) {
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pub, comment, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			unreadable++
			continue
		}
		fp := ssh.FingerprintSHA256(pub)
		keys = append(keys, sshKeyEntry{
			view: sshKeyView{Fingerprint: fp, Type: pub.Type(), Comment: comment, OpenManage: fp == ownFingerprint, Options: len(options) > 0},
			line: raw,
		})
	}
	return keys, unreadable
}

// normalizeNewSSHKey accepts one plain public key line (no options) and returns the line to
// append, with a comment of safe characters only.
func normalizeNewSSHKey(input string) (line, fingerprint string, problem string) {
	input = strings.TrimSpace(input)
	if input == "" || strings.ContainsAny(input, "\r\n\x00") || len(input) > 8192 {
		return "", "", "paste one public key on a single line"
	}
	pub, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(input))
	if err != nil || len(rest) > 0 {
		return "", "", "that is not a public SSH key; it starts with ssh-ed25519, ssh-rsa or ecdsa-sha2"
	}
	if len(options) > 0 {
		return "", "", "keys with options (command=, from=) are not added here; add a plain key"
	}
	switch pub.Type() {
	case ssh.KeyAlgoED25519, ssh.KeyAlgoRSA, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521:
	default:
		return "", "", "this key type is not supported"
	}
	comment = strings.TrimSpace(comment)
	if !sshKeyCommentPattern.MatchString(comment) {
		return "", "", "the key comment may only use letters, digits and . _ @ : + = / -"
	}
	line = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if comment != "" {
		line += " " + comment
	}
	return line, ssh.FingerprintSHA256(pub), ""
}

type deviceAccessView struct {
	Keys        []sshKeyView `json:"keys"`
	Unreadable  int          `json:"unreadable"`
	PasswordSet *bool        `json:"password_set,omitempty"`
	// PasswordFileDamaged: the device web page cannot sign in until a new password is made.
	PasswordFileDamaged bool `json:"password_file_damaged,omitempty"`
	// Known is false until the first read of this device has been stored.
	Known bool `json:"known"`
}

// readDeviceAccess reads the key file and the password state in one session and stores both
// (`system / ssh key`, `system / device access`), so every consumer reads the store.
func (a *app) readDeviceAccess(ctx context.Context, source string, session *deviceSession, target deviceTarget) ([]sshKeyEntry, int, rootPassword, string) {
	res := session.run(opReadAuthorizedKeys)
	if res.Status != "ok" {
		return nil, 0, rootPassword{}, "could not read the SSH keys from the device"
	}
	keys, unreadable := parseAuthorizedKeys(res.Output, ownKeyFingerprint(target))
	var root rootPassword
	if pr := session.run(opRootPasswordState); pr.Status == "ok" {
		v := strings.Contains(pr.Output, "root_password_set=yes")
		root = rootPassword{Set: &v, Damaged: passwordFileDamaged(pr.Output)}
	}
	a.storeDeviceAccess(ctx, source, target.ID, keys, unreadable, root)
	return keys, unreadable, root, ""
}

const (
	sshKeyEntity       = "ssh key"
	deviceAccessEntity = "device access"
)

// rootPassword is what a read learned about the root password. Set is nil when unknown.
type rootPassword struct {
	Set     *bool
	Damaged bool // see opRootPasswordState
}

func accessRecords(keys []sshKeyEntry, unreadable int, root rootPassword) []deviceRecord {
	state := "unknown"
	if root.Set != nil {
		state = "no"
		if *root.Set {
			state = "yes"
		}
	}
	recs := []deviceRecord{{Category: "system", Entity: deviceAccessEntity, Key: "root", Fields: map[string]string{
		"password_set": state, "unreadable_lines": strconv.Itoa(unreadable),
		"password_file_damaged": strconv.FormatBool(root.Damaged),
	}}}
	for _, k := range keys {
		recs = append(recs, deviceRecord{Category: "system", Entity: sshKeyEntity, Key: k.view.Fingerprint, Fields: map[string]string{
			"type": k.view.Type, "comment": k.view.Comment, "openmanage": strconv.FormatBool(k.view.OpenManage),
			"has_options": strconv.FormatBool(k.view.Options),
		}})
	}
	return recs
}

func (a *app) storeDeviceAccess(ctx context.Context, source, deviceID string, keys []sshKeyEntry, unreadable int, root rootPassword) {
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	err := a.ingestRecords(ictx, source, deviceID, recordWrite{
		Records: accessRecords(keys, unreadable, root),
		Replace: func(c, e string) bool { return c == "system" && (e == sshKeyEntity || e == deviceAccessEntity) },
	})
	if err != nil {
		log.Printf("the access facts could not be stored for device %s", deviceID)
	}
}

// loadDeviceAccessFromStore builds the Access view from the store only. known is false until
// the first read.
func (a *app) loadDeviceAccessFromStore(ctx context.Context, deviceID string) (deviceAccessView, error) {
	rows, err := a.db.Query(ctx, `SELECT entity, key, fields FROM device_records
		WHERE device_id=$1 AND category='system' AND entity IN ($2,$3) ORDER BY entity, key`, deviceID, sshKeyEntity, deviceAccessEntity)
	if err != nil {
		return deviceAccessView{}, err
	}
	defer rows.Close()
	out := deviceAccessView{Keys: []sshKeyView{}}
	for rows.Next() {
		var entity, key string
		var f map[string]string
		if err := rows.Scan(&entity, &key, &f); err != nil {
			return deviceAccessView{}, err
		}
		applyAccessRecord(&out, entity, key, f)
	}
	return out, rows.Err()
}

func applyAccessRecord(out *deviceAccessView, entity, key string, f map[string]string) {
	switch entity {
	case deviceAccessEntity:
		out.Known = true
		out.Unreadable, _ = strconv.Atoi(f["unreadable_lines"])
		out.PasswordFileDamaged = f["password_file_damaged"] == "true"
		switch f["password_set"] {
		case "yes":
			v := true
			out.PasswordSet = &v
		case "no":
			v := false
			out.PasswordSet = &v
		}
	case sshKeyEntity:
		out.Keys = append(out.Keys, sshKeyView{Fingerprint: key, Type: f["type"], Comment: f["comment"],
			OpenManage: f["openmanage"] == "true", Options: f["has_options"] == "true"})
	}
}

func ownKeyFingerprint(t deviceTarget) string {
	if t.signer == nil {
		return ""
	}
	return ssh.FingerprintSHA256(t.signer.PublicKey())
}

func (a *app) openAccessSession(w http.ResponseWriter, r *http.Request) (deviceTarget, *deviceSession, bool) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return deviceTarget{}, nil, false
	}
	target, err := a.loadDeviceTarget(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found or not reachable")
		return deviceTarget{}, nil, false
	}
	session, err := openDeviceSession(r.Context(), target, changeStepTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not reach the device")
		return deviceTarget{}, nil, false
	}
	return target, session, true
}

// GET /api/devices/{id}/access: SSH keys (fingerprints only) and whether root has a password,
// read from the store only. No SSH session is opened.
func (a *app) getDeviceAccess(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "device_access_read") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	view, err := a.loadDeviceAccessFromStore(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the access settings")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// POST /api/devices/{id}/access/refresh: one live read, stored, then returned from the store.
func (a *app) refreshDeviceAccess(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "device_access_read") {
		return
	}
	target, session, ok := a.openAccessSession(w, r)
	if !ok {
		return
	}
	defer session.Close()
	if _, _, _, msg := a.readDeviceAccess(r.Context(), ingestSourceRefresh, session, target); msg != "" {
		writeError(w, http.StatusBadGateway, msg)
		return
	}
	view, err := a.loadDeviceAccessFromStore(r.Context(), target.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the access settings")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func accessViewOf(keys []sshKeyEntry, unreadable int, root rootPassword) deviceAccessView {
	out := deviceAccessView{Keys: []sshKeyView{}, Unreadable: unreadable, PasswordSet: root.Set, PasswordFileDamaged: root.Damaged, Known: true}
	for _, k := range keys {
		out.Keys = append(out.Keys, k.view)
	}
	return out
}

type sshKeyAddRequest struct {
	PublicKey string `json:"public_key"`
	Password  string `json:"password"`
}

// POST /api/devices/{id}/ssh-keys: add one key after the admin password re-check.
func (a *app) addDeviceSSHKey(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "device_access_write") {
		return
	}
	var in sshKeyAddRequest
	if err := decodeJSONBody(w, r, 16384, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	line, fp, problem := normalizeNewSSHKey(in.PublicKey)
	if problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	if !a.verifyUserPassword(w, r, user.ID, in.Password, "your password is incorrect") {
		return
	}
	in.Password = ""
	releaseOp, claimed := a.claimOpsOrReply(w, r, "ssh_access", r.PathValue("id"))
	if !claimed {
		return
	}
	defer releaseOp()
	target, session, ok := a.openAccessSession(w, r)
	if !ok {
		return
	}
	defer session.Close()
	keys, _, _, msg := a.readDeviceAccess(r.Context(), ingestSourceApply, session, target)
	if msg != "" {
		writeError(w, http.StatusBadGateway, msg)
		return
	}
	for _, k := range keys {
		if k.view.Fingerprint == fp {
			writeError(w, http.StatusConflict, "that key is already on the device")
			return
		}
	}
	if res := session.runWriteRaw(opAddAuthorizedKey, keyLineStdin(line)); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "the device did not accept the key")
		return
	}
	after, unreadable2, root2, msg := a.readDeviceAccess(r.Context(), ingestSourceApply, session, target)
	if msg != "" || !hasFingerprint(after, fp) {
		writeError(w, http.StatusBadGateway, "OpenManage could not confirm the key was added")
		return
	}
	a.auditAccessChange(r.Context(), user.ID, "device.ssh_key_add", target.ID, fp)
	writeJSON(w, http.StatusOK, accessViewOf(after, unreadable2, root2))
}

// Removing a key needs no password re-check: it only takes access away, and OpenManage's own
// key is refused. The click is confirmed in the page.
type sshKeyRemoveRequest struct {
	Fingerprint string `json:"fingerprint"`
}

// POST /api/devices/{id}/ssh-keys/remove: remove one key by fingerprint. OpenManage's own key is refused.
func (a *app) removeDeviceSSHKey(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "device_access_write") {
		return
	}
	var in sshKeyRemoveRequest
	if err := decodeJSONBody(w, r, 2048, &in); err != nil || !strings.HasPrefix(in.Fingerprint, "SHA256:") || len(in.Fingerprint) > 80 {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	releaseOp, claimed := a.claimOpsOrReply(w, r, "ssh_access", r.PathValue("id"))
	if !claimed {
		return
	}
	defer releaseOp()
	target, session, ok := a.openAccessSession(w, r)
	if !ok {
		return
	}
	defer session.Close()
	own := ownKeyFingerprint(target)
	if in.Fingerprint == own {
		writeError(w, http.StatusConflict, "this is the key OpenManage uses to reach the device; removing it would cut management")
		return
	}
	keys, _, _, msg := a.readDeviceAccess(r.Context(), ingestSourceApply, session, target)
	if msg != "" {
		writeError(w, http.StatusBadGateway, msg)
		return
	}
	line, found := "", false
	for _, k := range keys {
		if k.view.Fingerprint == in.Fingerprint {
			line, found = strings.TrimRight(k.line, "\r"), true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "that key is not on the device")
		return
	}
	if !hasFingerprint(keys, own) {
		// OpenManage's own key is not in the file (it may log in another way); never remove the
		// last key then, so the device is not left with none.
		if len(keys) <= 1 {
			writeError(w, http.StatusConflict, "this is the only key on the device; removing it could lock everyone out")
			return
		}
	}
	if res := session.runWriteRaw(opRemoveAuthorizedKey, keyLineStdin(line)); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "the device did not remove the key")
		return
	}
	after, unreadable, root2, msg := a.readDeviceAccess(r.Context(), ingestSourceApply, session, target)
	if msg != "" || hasFingerprint(after, in.Fingerprint) {
		writeError(w, http.StatusBadGateway, "OpenManage could not confirm the key was removed")
		return
	}
	a.auditAccessChange(r.Context(), user.ID, "device.ssh_key_remove", target.ID, in.Fingerprint)
	writeJSON(w, http.StatusOK, accessViewOf(after, unreadable, root2))
}

type devicePasswordRequest struct {
	Password    string `json:"password"`
	ConfirmName string `json:"confirm_name"`
}

// POST /api/devices/{id}/device-password: generate a new root password, set it, and return it
// once. Needs the admin password re-check and the typed device name. SSH key login keeps working.
func (a *app) changeDevicePassword(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "device_access_write") {
		return
	}
	var in devicePasswordRequest
	if err := decodeJSONBody(w, r, 2048, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	releaseOp, claimed := a.claimOpsOrReply(w, r, "ssh_access", r.PathValue("id"))
	if !claimed {
		return
	}
	defer releaseOp()
	target, session, ok := a.openAccessSession(w, r)
	if !ok {
		return
	}
	defer session.Close()
	if strings.TrimSpace(in.ConfirmName) == "" || in.ConfirmName != target.Name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm")
		return
	}
	if !a.verifyUserPassword(w, r, user.ID, in.Password, "your password is incorrect") {
		return
	}
	in.Password = ""
	password, err := generateDevicePassword()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not make a password")
		return
	}
	if res := session.runWriteRaw(opSetRootPassword, []byte(password)); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "the device did not accept the password")
		return
	}
	// The write succeeded, so the password is returned even if the read-back fails: a retry
	// would generate another one and this one could never be shown again.
	out := map[string]any{"password_set": true, "password": password}
	if _, _, root, msg := a.readDeviceAccess(r.Context(), ingestSourceApply, session, target); msg != "" || root.Set == nil || !*root.Set {
		out["warning"] = "OpenManage could not confirm the password. Save it, then try signing in to the device web page with it."
	}
	a.auditAccessChange(r.Context(), user.ID, "device.password_change", target.ID, "")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func hasFingerprint(keys []sshKeyEntry, fp string) bool {
	for _, k := range keys {
		if k.view.Fingerprint == fp {
			return true
		}
	}
	return false
}

func (a *app) auditAccessChange(ctx context.Context, userID, action, deviceID, fingerprint string) {
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	details := map[string]any{}
	if fingerprint != "" {
		details["fingerprint"] = fingerprint
	}
	a.fcAudit(actx, userID, action, "device", deviceID, details)
}

// keyLineStdin is the one key line the key scripts read with `read -r`. The shell's read
// fails on a line with no newline, so the script would exit 1 before it touched the file.
func keyLineStdin(line string) []byte {
	return []byte(strings.TrimRight(line, "\r\n") + "\n")
}
