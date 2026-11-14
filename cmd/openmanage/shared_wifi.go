package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"
)

func (a *app) auditSharedWifi(ctx context.Context, userID, action, resourceID string, details any) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if insertAuditEvent(ctx, tx, userID, action, "shared_settings", resourceID, details) == nil {
		_ = tx.Commit(ctx)
	}
}

// Fleet-shared Wi-Fi network (pillar 7, F2/F3). The profile entry lives in shared_settings
// under wifi-network:<ssid base64>:<band>, with its passphrase sealed in shared_wifi_secrets.
// A preview creates one ordinary S4 wifi_secret_changes row per device; apply runs those
// rows one device at a time, access points first and the router last, and stops at the first
// failure. F3 compares a keyed hash of the passphrase, never the passphrase itself.

type sharedWifiProfile struct {
	Key        string `json:"key"`
	SSID       string `json:"ssid"`
	Band       string `json:"band"`
	Encryption string `json:"encryption"`
	ScopeKind  string `json:"scope_kind"`
	ScopeRef   string `json:"scope_ref"`
	HasSecret  bool   `json:"has_secret"`
}

type sharedWifiRunEntry struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Section    string `json:"section"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	ChangeID   int64  `json:"change_id,omitempty"`
}

type sharedWifiRun struct {
	ID         int64                `json:"id"`
	Status     string               `json:"status"`
	Entries    []sharedWifiRunEntry `json:"entries"`
	Warnings   []string             `json:"warnings"`
	Detail     string               `json:"detail"`
	CreatedAt  time.Time            `json:"created_at"`
	StartedAt  *time.Time           `json:"started_at,omitempty"`
	FinishedAt *time.Time           `json:"finished_at,omitempty"`
}

type sharedWifiPreviewRequest struct {
	Key string `json:"key"`
}

func sharedWifiKey(ssid, band string) string {
	return "wifi-network:" + base64.RawURLEncoding.EncodeToString([]byte(ssid)) + ":" + band
}

func parseSharedWifiKey(key string) (ssid, band string, ok bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 3 || parts[0] != "wifi-network" || (parts[2] != "2g" && parts[2] != "5g" && parts[2] != "6g") {
		return "", "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(raw) == 0 || len(raw) > 32 {
		return "", "", false
	}
	return string(raw), parts[2], true
}

func sharedWifiAAD(key string) string { return "openmanage:shared-wifi:" + key }

func sharedWifiFingerprint(key []byte, passphrase string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(passphrase))
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *app) loadSharedWifiProfiles(ctx context.Context) ([]sharedWifiProfile, error) {
	rows, err := a.db.Query(ctx, `SELECT s.key,s.scope_kind,s.scope_ref,s.value,sec.ciphertext IS NOT NULL
		FROM shared_settings s LEFT JOIN shared_wifi_secrets sec ON sec.profile_key=s.key
		WHERE s.key LIKE 'wifi-network:%' ORDER BY s.key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sharedWifiProfile{}
	for rows.Next() {
		var p sharedWifiProfile
		if err := rows.Scan(&p.Key, &p.ScopeKind, &p.ScopeRef, &p.Encryption, &p.HasSecret); err != nil {
			return nil, err
		}
		if ssid, band, ok := parseSharedWifiKey(p.Key); ok {
			p.SSID, p.Band = ssid, band
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

func (a *app) sharedWifiSecret(ctx context.Context, key string) (string, error) {
	var ciphertext []byte
	if err := a.db.QueryRow(ctx, `SELECT ciphertext FROM shared_wifi_secrets WHERE profile_key=$1`, key).Scan(&ciphertext); err != nil {
		return "", err
	}
	raw, err := encryptionKey()
	if err != nil {
		return "", err
	}
	plain, err := openSecret(raw, ciphertext, sharedWifiAAD(key))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// sharedWifiWinner returns the narrowest-scope profile entry for one device, so a
// device- or role-scoped profile only touches the devices it names.
func sharedWifiWinner(profiles []sharedWifiProfile, key, role, deviceID string) *sharedWifiProfile {
	best := 0
	var out *sharedWifiProfile
	for i := range profiles {
		p := &profiles[i]
		if p.Key != key {
			continue
		}
		rank := 0
		switch {
		case p.ScopeKind == scopeDevice && p.ScopeRef == deviceID:
			rank = 3
		case p.ScopeKind == scopeRole && p.ScopeRef == sharedRoleRef(role):
			rank = 2
		case p.ScopeKind == scopeAll:
			rank = 1
		}
		if rank > best {
			best, out = rank, p
		}
	}
	return out
}

func (a *app) listSharedWifi(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	profiles, err := a.loadSharedWifiProfiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared Wi-Fi networks")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": profiles})
}

type sharedWifiRequest struct {
	SSID       string `json:"ssid"`
	Band       string `json:"band"`
	Encryption string `json:"encryption"`
	Passphrase string `json:"passphrase"`
	ScopeKind  string `json:"scope_kind"`
	ScopeRef   string `json:"scope_ref"`
}

func (a *app) putSharedWifi(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var in sharedWifiRequest
	if err := decodeJSONBody(w, r, 16*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid shared Wi-Fi network")
		return
	}
	if len(in.SSID) < 1 || len(in.SSID) > 32 || strings.IndexFunc(in.SSID, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		writeError(w, http.StatusBadRequest, "SSID must be 1 to 32 printable characters")
		return
	}
	if in.Band != "2g" && in.Band != "5g" && in.Band != "6g" {
		writeError(w, http.StatusBadRequest, "band must be 2g, 5g or 6g")
		return
	}
	switch in.Encryption {
	case "psk2", "psk2+ccmp", "psk-mixed", "sae", "sae-mixed":
	default:
		writeError(w, http.StatusBadRequest, "only WPA2/WPA3 personal networks can be shared")
		return
	}
	in.ScopeRef = normalizeSharedScope(in.ScopeKind, in.ScopeRef)
	if msg := validateSharedScope(in.ScopeKind, in.ScopeRef); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "shared Wi-Fi is disabled: server encryption key is not configured")
		return
	}
	profileKey := sharedWifiKey(in.SSID, in.Band)
	// The sealed passphrase belongs to the SSID+band, not to one scope. A role- or
	// device-scoped entry may reuse it (blank passphrase) but must not silently rotate the
	// fleet passphrase for every other scope.
	var sealed []byte
	if in.ScopeKind == scopeAll {
		if !validWifiPassphrase(in.Passphrase) {
			writeError(w, http.StatusBadRequest, "the passphrase must be 8 to 63 printable characters")
			return
		}
		sealed, err = sealSecret(key, []byte(in.Passphrase), sharedWifiAAD(profileKey))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the shared Wi-Fi network")
			return
		}
	} else if existing, openErr := a.sharedWifiSecret(r.Context(), profileKey); openErr == nil {
		if in.Passphrase != "" && subtle.ConstantTimeCompare([]byte(existing), []byte(in.Passphrase)) != 1 {
			writeError(w, http.StatusConflict, "this network already has a passphrase; change it on the all-devices entry, or leave the passphrase blank for a scoped entry")
			return
		}
	} else {
		if !validWifiPassphrase(in.Passphrase) {
			writeError(w, http.StatusBadRequest, "the passphrase must be 8 to 63 printable characters")
			return
		}
		sealed, err = sealSecret(key, []byte(in.Passphrase), sharedWifiAAD(profileKey))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the shared Wi-Fi network")
			return
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the shared Wi-Fi network")
		return
	}
	defer tx.Rollback(r.Context())
	if in.ScopeKind == scopeDevice {
		var one int
		if err := tx.QueryRow(r.Context(), `SELECT 1 FROM devices WHERE id=$1`, in.ScopeRef).Scan(&one); err != nil {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO shared_settings (key,scope_kind,scope_ref,value,updated_by) VALUES($1,$2,$3,$4,$5)
		ON CONFLICT (key,scope_kind,scope_ref) DO UPDATE SET value=EXCLUDED.value,updated_by=EXCLUDED.updated_by,updated_at=NOW()`,
		profileKey, in.ScopeKind, in.ScopeRef, in.Encryption, user.ID)
	if err == nil && sealed != nil {
		_, err = tx.Exec(r.Context(), `INSERT INTO shared_wifi_secrets (profile_key,ciphertext) VALUES($1,$2)
			ON CONFLICT (profile_key) DO UPDATE SET ciphertext=EXCLUDED.ciphertext,updated_at=NOW()`, profileKey, sealed)
	}
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "shared_settings.wifi_network.set", "shared_settings", profileKey,
			map[string]any{"ssid": in.SSID, "band": in.Band, "encryption": in.Encryption, "scope_kind": in.ScopeKind, "scope_ref": in.ScopeRef})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the shared Wi-Fi network")
		return
	}
	writeJSON(w, http.StatusCreated, sharedWifiProfile{Key: profileKey, SSID: in.SSID, Band: in.Band, Encryption: in.Encryption, ScopeKind: in.ScopeKind, ScopeRef: in.ScopeRef, HasSecret: true})
}

func (a *app) deleteSharedWifi(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var in struct {
		Key       string `json:"key"`
		ScopeKind string `json:"scope_kind"`
		ScopeRef  string `json:"scope_ref"`
	}
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid shared Wi-Fi network")
		return
	}
	if _, _, ok := parseSharedWifiKey(in.Key); !ok {
		writeError(w, http.StatusBadRequest, "invalid shared Wi-Fi network")
		return
	}
	in.ScopeRef = normalizeSharedScope(in.ScopeKind, in.ScopeRef)
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the shared Wi-Fi network")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `DELETE FROM shared_settings WHERE key=$1 AND scope_kind=$2 AND scope_ref=$3`, in.Key, in.ScopeKind, in.ScopeRef); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the shared Wi-Fi network")
		return
	}
	var remaining bool
	if err = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM shared_settings WHERE key=$1)`, in.Key).Scan(&remaining); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the shared Wi-Fi network")
		return
	}
	if !remaining {
		if _, err = tx.Exec(r.Context(), `DELETE FROM shared_wifi_secrets WHERE profile_key=$1`, in.Key); err != nil {
			writeError(w, http.StatusInternalServerError, "could not remove the shared Wi-Fi network")
			return
		}
	}
	_ = insertAuditEvent(r.Context(), tx, user.ID, "shared_settings.wifi_network.remove", "shared_settings", in.Key,
		map[string]any{"scope_kind": in.ScopeKind, "scope_ref": in.ScopeRef})
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the shared Wi-Fi network")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const sharedWifiPrepareTimeout = 5 * time.Minute

// previewSharedWifi starts the device read in the background. The run row exists at once
// as "previewing", so a slow fleet never runs into the HTTP request deadline, and a failed
// read cannot leave orphaned per-device change rows behind.
func (a *app) previewSharedWifi(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var in sharedWifiPreviewRequest
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid shared Wi-Fi preview")
		return
	}
	if _, _, ok := parseSharedWifiKey(in.Key); !ok {
		writeError(w, http.StatusBadRequest, "invalid shared Wi-Fi network")
		return
	}
	profiles, err := a.loadSharedWifiProfiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared Wi-Fi networks")
		return
	}
	hasSecret := false
	for i := range profiles {
		if profiles[i].Key == in.Key && profiles[i].HasSecret {
			hasSecret = true
		}
	}
	if !hasSecret {
		writeError(w, http.StatusBadRequest, "this shared Wi-Fi network has no passphrase yet")
		return
	}
	if _, err := a.sharedWifiSecret(r.Context(), in.Key); err != nil {
		writeError(w, http.StatusInternalServerError, "could not open the shared passphrase")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var runID int64
	if err := a.db.QueryRow(r.Context(), `INSERT INTO shared_wifi_runs (status,entries,warnings,created_by)
		VALUES('previewing','[]','[]',$1) RETURNING id`, user.ID).Scan(&runID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the shared Wi-Fi preview")
		return
	}
	go a.buildSharedWifiPreview(runID, in.Key, user.ID)
	writeJSON(w, http.StatusAccepted, sharedWifiRun{ID: runID, Status: "previewing", Entries: []sharedWifiRunEntry{},
		Warnings: []string{"Every access point that carries this network restarts its Wi-Fi and its clients disconnect."}})
}

// buildSharedWifiPreview reads every device and stores all per-device change rows together
// with the finished run in one transaction.
func (a *app) buildSharedWifiPreview(runID int64, profileKey, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), sharedWifiPrepareTimeout)
	defer cancel()
	fail := func(msg string) {
		sctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, _ = a.db.Exec(sctx, `UPDATE shared_wifi_runs SET status='failed',detail=$2,finished_at=NOW()
			WHERE id=$1 AND status='previewing'`, runID, msg)
	}
	ssid, band, ok := parseSharedWifiKey(profileKey)
	if !ok {
		fail("the shared Wi-Fi network is no longer valid")
		return
	}
	profiles, err := a.loadSharedWifiProfiles(ctx)
	if err != nil {
		fail("could not load shared Wi-Fi networks")
		return
	}
	newPass, err := a.sharedWifiSecret(ctx, profileKey)
	if err != nil {
		fail("could not open the shared passphrase")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		fail("shared Wi-Fi is disabled: server encryption key is not configured")
		return
	}
	devices, err := a.loadSharedDevices(ctx)
	if err != nil {
		fail("could not load devices")
		return
	}
	rd := make([]roamingDevice, len(devices))
	roles := map[string]string{}
	for i, d := range devices {
		rd[i] = roamingDevice{ID: d.ID, Name: d.Name}
		roles[d.ID] = d.Role
	}
	live := a.readRoamingLiveAll(ctx, rd, false)
	warnings := []string{"Every access point that carries this network restarts its Wi-Fi and its clients disconnect."}
	entries := []sharedWifiRunEntry{}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		fail("could not prepare the shared Wi-Fi preview")
		return
	}
	defer tx.Rollback(ctx)
	for _, l := range live {
		winner := sharedWifiWinner(profiles, profileKey, roles[l.ID], l.ID)
		if winner == nil {
			continue
		}
		name := ""
		for _, d := range devices {
			if d.ID == l.ID {
				name = d.Name
			}
		}
		if l.ReadErr != "" {
			entries = append(entries, sharedWifiRunEntry{DeviceID: l.ID, DeviceName: name, Status: "skipped", Reason: l.ReadErr})
			continue
		}
		var matching []apSection
		for _, sec := range apSectionsFor(l.Cfg, ssid) {
			if sec.Band == band && !sec.Disabled {
				matching = append(matching, sec)
			}
		}
		if len(matching) == 0 {
			entries = append(entries, sharedWifiRunEntry{DeviceID: l.ID, DeviceName: name, Status: "skipped", Reason: "This device does not carry the network on that band."})
			continue
		}
		if len(matching) > 1 {
			entries = append(entries, sharedWifiRunEntry{DeviceID: l.ID, DeviceName: name, Status: "skipped", Reason: "The network is on more than one radio on that band; change it on the device page."})
			continue
		}
		sec := matching[0]
		if strings.SplitN(sec.Encryption, "+", 2)[0] != strings.SplitN(winner.Encryption, "+", 2)[0] {
			entries = append(entries, sharedWifiRunEntry{DeviceID: l.ID, DeviceName: name, Section: sec.Name, Status: "skipped", Reason: "The network uses a different security mode on this device; change it on the device page first."})
			continue
		}
		_, oldOptions, current, reason := wifiSecretOptions(l.Cfg, sec.Name)
		if reason != "" {
			entries = append(entries, sharedWifiRunEntry{DeviceID: l.ID, DeviceName: name, Section: sec.Name, Status: "skipped", Reason: reason})
			continue
		}
		// One working copy per device and section: expire the previous preview so sealed
		// passphrases do not accumulate when the button is pressed again.
		if _, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='expired', finished_at=NOW(),
			new_ciphertext=NULL, old_ciphertext=NULL
			WHERE device_id=$1 AND section=$2 AND status='previewed'`, l.ID, sec.Name); err != nil {
			fail("could not prepare the shared Wi-Fi preview")
			return
		}
		var changeID int64
		var created time.Time
		err = tx.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,section,ssid,options,generated,status,created_by,new_ssid,new_encryption)
			VALUES($1,$2,$3,$4,false,'previewed',$5,$3,$6) RETURNING id,created_at`,
			l.ID, sec.Name, ssid, oldOptions, userID, winner.Encryption).Scan(&changeID, &created)
		if err == nil {
			newCT, e := sealSecret(key, []byte(newPass), wifiSecretAAD("new", l.ID, changeID))
			if e != nil {
				err = e
			} else {
				oldCT, e := sealSecret(key, []byte(current[oldOptions[0]]), wifiSecretAAD("old", l.ID, changeID))
				if e != nil {
					err = e
				} else {
					_, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET new_ciphertext=$2,old_ciphertext=$3 WHERE id=$1`, changeID, newCT, oldCT)
				}
			}
		}
		if err != nil {
			fail("could not prepare the shared Wi-Fi preview")
			return
		}
		entries = append(entries, sharedWifiRunEntry{DeviceID: l.ID, DeviceName: name, Section: sec.Name, Status: "ready", ChangeID: changeID})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		ri, rj := roles[entries[i].DeviceID] == "router", roles[entries[j].DeviceID] == "router"
		if ri != rj {
			return rj
		}
		return entries[i].DeviceName < entries[j].DeviceName
	})
	encodedEntries, _ := json.Marshal(entries)
	encodedWarnings, _ := json.Marshal(warnings)
	if _, err := tx.Exec(ctx, `UPDATE shared_wifi_runs SET status='previewed',entries=$2,warnings=$3
		WHERE id=$1 AND status='previewing'`, runID, encodedEntries, encodedWarnings); err != nil {
		fail("could not record the shared Wi-Fi preview")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		fail("could not record the shared Wi-Fi preview")
		return
	}
	a.auditSharedWifi(ctx, userID, "shared_settings.wifi_network.preview", profileKey,
		map[string]any{"run_id": runID, "devices": len(entries)})
}

func (a *app) listSharedWifiRuns(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	a.sweepSharedWifiRuns(r.Context())
	rows, err := a.db.Query(r.Context(), `SELECT id,status,entries,warnings,detail,created_at,started_at,finished_at
		FROM shared_wifi_runs ORDER BY created_at DESC, id DESC LIMIT 50`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared Wi-Fi history")
		return
	}
	defer rows.Close()
	out := []sharedWifiRun{}
	for rows.Next() {
		var run sharedWifiRun
		var entries, warnings []byte
		if err := rows.Scan(&run.ID, &run.Status, &entries, &warnings, &run.Detail, &run.CreatedAt, &run.StartedAt, &run.FinishedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load shared Wi-Fi history")
			return
		}
		_ = json.Unmarshal(entries, &run.Entries)
		_ = json.Unmarshal(warnings, &run.Warnings)
		out = append(out, run)
	}
	writeJSON(w, http.StatusOK, out)
}

// sweepSharedWifiRuns ends runs that can no longer finish and wipes passphrase working
// copies older than their lifetime. It runs before listing or starting work, and once at
// startup, so a crashed run never blocks the card or keeps sealed values around.
func (a *app) sweepSharedWifiRuns(ctx context.Context) {
	_, _ = a.db.Exec(ctx, `UPDATE shared_wifi_runs SET status='failed', detail='interrupted before it finished', finished_at=NOW()
		WHERE status='previewing' AND created_at < NOW() - INTERVAL '15 minutes'`)
	_, _ = a.db.Exec(ctx, `UPDATE shared_wifi_runs SET status='failed', detail='interrupted before it finished', finished_at=NOW()
		WHERE status='applying' AND COALESCE(started_at,created_at) < NOW() - INTERVAL '50 minutes'`)
	_, _ = a.db.Exec(ctx, `UPDATE template_runs SET status='failed', detail='interrupted before it finished', finished_at=NOW()
		WHERE status='applying' AND started_at < NOW() - INTERVAL '1 hour'`)
	_, _ = a.db.Exec(ctx, `UPDATE wifi_secret_changes SET status='expired', finished_at=NOW(), new_ciphertext=NULL, old_ciphertext=NULL
		WHERE status='previewed' AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int(changePreviewTTL.Seconds()))
}

// recoverChangeRunsAtStartup clears everything a restart interrupted. No background worker
// survives a restart, so any run still marked running is dead.
func (a *app) recoverChangeRunsAtStartup(ctx context.Context) {
	sctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = a.db.Exec(sctx, `UPDATE shared_wifi_runs SET status='failed', detail='interrupted by a server restart', finished_at=NOW()
		WHERE status IN ('previewing','applying')`)
	_, _ = a.db.Exec(sctx, `UPDATE template_runs SET status='failed', detail='interrupted by a server restart', finished_at=NOW()
		WHERE status='applying'`)
	_, _ = a.db.Exec(sctx, `UPDATE wifi_secret_changes SET status='expired', finished_at=NOW(), new_ciphertext=NULL, old_ciphertext=NULL
		WHERE status='previewed' AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int(changePreviewTTL.Seconds()))
}

func (a *app) applySharedWifi(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	runID, ok := pathInt64(r, "run")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid shared Wi-Fi run")
		return
	}
	a.sweepSharedWifiRuns(r.Context())
	var in struct {
		AcknowledgeDisconnect bool `json:"acknowledge_disconnect"`
	}
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil || !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "tick the confirmation: clients on these networks will disconnect")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the shared Wi-Fi run")
		return
	}
	defer tx.Rollback(r.Context())
	var status string
	var entries []byte
	if err = tx.QueryRow(r.Context(), `SELECT status,entries FROM shared_wifi_runs WHERE id=$1 FOR UPDATE`, runID).Scan(&status, &entries); err != nil {
		writeError(w, http.StatusNotFound, "shared Wi-Fi run not found")
		return
	}
	if status != "previewed" {
		writeError(w, http.StatusConflict, "this preview was already used or expired; preview again")
		return
	}
	var prepared []sharedWifiRunEntry
	_ = json.Unmarshal(entries, &prepared)
	ready := false
	for _, e := range prepared {
		if e.Status == "ready" && e.ChangeID != 0 {
			ready = true
		}
	}
	if !ready {
		writeError(w, http.StatusConflict, "no device needs this change; preview again")
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE shared_wifi_runs SET status='applying',started_at=NOW() WHERE id=$1`, runID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the shared Wi-Fi run")
		return
	}
	if err = insertAuditEvent(r.Context(), tx, user.ID, "shared_settings.wifi_network.apply", "shared_settings", "",
		map[string]any{"run_id": runID, "phase": "started"}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the shared Wi-Fi run")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the shared Wi-Fi run")
		return
	}
	go a.runSharedWifiRun(runID, user.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{"id": runID, "status": "applying"})
}

// claimFleetWifiChange takes the per-device lock and marks one S4 change row applying.
func (a *app) claimFleetWifiChange(ctx context.Context, changeID int64, deviceID, userID string) (int, string) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return http.StatusInternalServerError, "could not start the device change"
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, lockDeviceSQL, deviceID); err != nil {
		return http.StatusNotFound, "device not found"
	}
	if _, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='failed', finished_at=NOW(),
		detail='interrupted while applying; the device rolled back on its own timer', new_ciphertext=NULL, old_ciphertext=NULL
		WHERE device_id=$1 AND status='applying' AND COALESCE(applied_at,created_at) < NOW() - ($2 * INTERVAL '1 second')`,
		deviceID, int(staleApplyAfter.Seconds())); err != nil {
		return http.StatusInternalServerError, "could not start the device change"
	}
	if _, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='expired', finished_at=NOW(), new_ciphertext=NULL, old_ciphertext=NULL
		WHERE device_id=$1 AND status='previewed' AND created_at < NOW() - ($2 * INTERVAL '1 second')`,
		deviceID, int(changePreviewTTL.Seconds())); err != nil {
		return http.StatusInternalServerError, "could not start the device change"
	}
	var busy bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM device_restores WHERE device_id=$1 AND status='running')`, deviceID).Scan(&busy); err == nil && busy {
		return http.StatusConflict, "a backup restore is running on this device"
	}
	if err = tx.QueryRow(ctx, openUpgradeSQL, deviceID).Scan(&busy); err == nil && busy {
		return http.StatusConflict, openUpgradeMessage
	}
	if err = tx.QueryRow(ctx, `SELECT `+packageInstallRunningSQL, deviceID).Scan(&busy); err == nil && busy {
		return http.StatusConflict, packageInstallBusyMessage
	}
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM config_changes WHERE device_id=$1 AND status='applying')`, deviceID).Scan(&busy); err == nil && busy {
		return http.StatusConflict, "another settings change is being applied to this device"
	}
	if err != nil {
		return http.StatusInternalServerError, "could not start the device change"
	}
	ct, err := tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='applying', applied_at=NOW() WHERE id=$1 AND device_id=$2 AND status='previewed'`, changeID, deviceID)
	if err != nil || ct.RowsAffected() == 0 {
		return http.StatusConflict, "this preview was already used or expired; preview again"
	}
	if err = insertAuditEvent(ctx, tx, userID, "device.wifi_secret.apply", "device", deviceID, map[string]any{"change_id": changeID, "fleet": true}); err != nil {
		return http.StatusInternalServerError, "could not start the device change"
	}
	if err = tx.Commit(ctx); err != nil {
		return http.StatusInternalServerError, "could not start the device change"
	}
	return 0, ""
}

func (a *app) runSharedWifiRun(runID int64, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	var run sharedWifiRun
	var entries, warnings []byte
	if err := a.db.QueryRow(ctx, `SELECT id,status,entries,warnings,detail,created_at,started_at,finished_at FROM shared_wifi_runs WHERE id=$1`, runID).
		Scan(&run.ID, &run.Status, &entries, &warnings, &run.Detail, &run.CreatedAt, &run.StartedAt, &run.FinishedAt); err != nil {
		return
	}
	_ = json.Unmarshal(entries, &run.Entries)
	_ = json.Unmarshal(warnings, &run.Warnings)
	failed := false
	applied := 0
	for i := range run.Entries {
		e := &run.Entries[i]
		if e.Status != "ready" || e.ChangeID == 0 || failed {
			if failed && e.Status == "ready" {
				e.Status, e.Reason = "not_attempted", "an earlier device failed"
			}
			continue
		}
		if code, msg := a.claimFleetWifiChange(ctx, e.ChangeID, e.DeviceID, userID); code != 0 {
			e.Status, e.Reason = "failed", msg
			failed = true
			continue
		}
		a.runWifiSecretChange(e.ChangeID, userID)
		var status, detail string
		if err := a.db.QueryRow(ctx, `SELECT status,detail FROM wifi_secret_changes WHERE id=$1`, e.ChangeID).Scan(&status, &detail); err != nil {
			status, detail = "failed", "could not read the result"
		}
		e.Status, e.Reason = status, detail
		if status == "applied" {
			applied++
		} else {
			failed = true
		}
	}
	status := "applied"
	detail := "all selected devices were updated"
	switch {
	case failed && applied == 0:
		status, detail = "failed", "the first device failed; nothing else was changed"
	case failed:
		status, detail = "partial", "stopped after a device failed"
	}
	data, _ := json.Marshal(run.Entries)
	_, _ = a.db.Exec(ctx, `UPDATE shared_wifi_runs SET status=$2,entries=$3,detail=$4,finished_at=NOW() WHERE id=$1`, runID, status, data, detail)
	a.auditSharedWifi(ctx, userID, "shared_settings.wifi_network.apply", "",
		map[string]any{"run_id": runID, "phase": "finished", "status": status})
}

type sharedWifiDriftItem struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Key        string `json:"key"`
	SSID       string `json:"ssid"`
	Band       string `json:"band"`
	Section    string `json:"section"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
}

func (a *app) sharedWifiDrift(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	profiles, err := a.loadSharedWifiProfiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared Wi-Fi networks")
		return
	}
	devices, err := a.loadSharedDevices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	rawKey, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "shared Wi-Fi is disabled: server encryption key is not configured")
		return
	}
	out := []sharedWifiDriftItem{}
	seen := map[string]bool{}
	for _, p := range profiles {
		if seen[p.Key] {
			continue
		}
		seen[p.Key] = true
		profilePass, err := a.sharedWifiSecret(r.Context(), p.Key)
		if err != nil {
			continue
		}
		want := sharedWifiFingerprint(rawKey, profilePass)
		for _, d := range devices {
			if sharedWifiWinner(profiles, p.Key, d.Role, d.ID) == nil {
				continue
			}
			cfg, _, found, err := a.latestSnapshotConfig(r.Context(), d.ID)
			if err != nil || !found {
				out = append(out, sharedWifiDriftItem{DeviceID: d.ID, DeviceName: d.Name, Key: p.Key, SSID: p.SSID, Band: p.Band, Status: "no_snapshot", Reason: "No saved snapshot yet."})
				continue
			}
			var sec *apSection
			for _, s := range apSectionsFor(cfg, p.SSID) {
				if s.Band == p.Band && !s.Disabled {
					c := s
					sec = &c
					break
				}
			}
			if sec == nil {
				continue
			}
			_, options, current, reason := wifiSecretOptions(cfg, sec.Name)
			if reason != "" {
				out = append(out, sharedWifiDriftItem{DeviceID: d.ID, DeviceName: d.Name, Key: p.Key, SSID: p.SSID, Band: p.Band, Section: sec.Name, Status: "skipped", Reason: reason})
				continue
			}
			status := "in_sync"
			if !hmac.Equal([]byte(want), []byte(sharedWifiFingerprint(rawKey, current[options[0]]))) {
				status = "drifted"
			}
			out = append(out, sharedWifiDriftItem{DeviceID: d.ID, DeviceName: d.Name, Key: p.Key, SSID: p.SSID, Band: p.Band, Section: sec.Name, Status: status})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}
