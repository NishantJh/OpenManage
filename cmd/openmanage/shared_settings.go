package main

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Shared settings (plan.md Section 14, slice S1). A profile entry is one curated safe setting
// key with a value and a scope: all devices, a role (router or ap) or one device; the narrowest
// scope wins. The profile is stored in shared_settings. docs/shared-settings-design.md has the
// full model. S1 carries timezone, zone name and NTP only; the DNS domain waits for DNS-service
// detection. Management and disruptive keys stay per-device.

const (
	sharedBodyLimit = 8 * 1024
	scopeAll        = "all"
	scopeRole       = "role"
	scopeDevice     = "device"
)

type sharedSetting struct {
	Key       string    `json:"key"`
	ScopeKind string    `json:"scope_kind"`
	ScopeRef  string    `json:"scope_ref"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

// sharedItem is one option change on one device. Before is nil when the option was absent;
// After is nil when an undo deletes the option.
type sharedItem struct {
	Setting string  `json:"setting"`
	Label   string  `json:"label"`
	Before  *string `json:"before"`
	After   *string `json:"after"`
}

type sharedKeyInfo struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Help  string `json:"help"`
}

type sharedDriftItem struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Profile string  `json:"profile"`
	Current *string `json:"current"`
}

type sharedDriftEntry struct {
	DeviceID   string            `json:"device_id"`
	DeviceName string            `json:"device_name"`
	Role       string            `json:"role"`
	Status     string            `json:"status"` // in_sync, drifted, no_snapshot, no_profile
	Reason     string            `json:"reason,omitempty"`
	SnapshotAt *time.Time        `json:"snapshot_at,omitempty"`
	Items      []sharedDriftItem `json:"items"`
}

// planSharedDrift compares the resolved profile with the device's latest stored snapshot.
// It is a cheap read-only view; the fleet preview still reads the live device before apply.
func planSharedDrift(d sharedDevice, cfg uciConfig, profile []sharedSetting) sharedDriftEntry {
	e := sharedDriftEntry{DeviceID: d.ID, DeviceName: d.Name, Role: d.Role, Items: []sharedDriftItem{}}
	drifted := false
	for _, key := range sharedSettingKeys {
		want, ok := resolveShared(profile, key, d.Role, d.ID)
		if !ok {
			continue
		}
		f, _ := settingsField(key)
		cur, exists := readSettingFromConfig(cfg, f)
		item := sharedDriftItem{Key: key, Label: f.Label, Profile: want}
		if exists {
			item.Current = strPtr(cur)
		}
		if !exists || cur != want {
			drifted = true
		}
		e.Items = append(e.Items, item)
	}
	switch {
	case len(e.Items) == 0:
		e.Status = "no_profile"
		e.Reason = "No shared setting applies to this device."
	case drifted:
		e.Status = "drifted"
	default:
		e.Status = "in_sync"
	}
	return e
}

func (a *app) sharedSettingsDrift(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	profile, err := a.loadSharedProfile(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared settings")
		return
	}
	devices, err := a.loadSharedDevices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	out := []sharedDriftEntry{}
	for _, d := range devices {
		cfg, captured, found, err := a.latestSnapshotConfig(r.Context(), d.ID)
		if err != nil || !found {
			out = append(out, sharedDriftEntry{DeviceID: d.ID, DeviceName: d.Name, Role: d.Role, Status: "no_snapshot", Reason: "No configuration snapshot is stored for this device yet.", Items: []sharedDriftItem{}})
			continue
		}
		e := planSharedDrift(d, cfg, profile)
		e.SnapshotAt = &captured
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

type sharedAdoptRequest struct {
	DeviceID string `json:"device_id"`
	Key      string `json:"key"`
}

// adoptSharedSetting makes the device's current value the profile for that device, as a
// device-scoped entry. Other devices keep their existing profile.
func (a *app) adoptSharedSetting(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var in sharedAdoptRequest
	if err := decodeJSONBody(w, r, sharedBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid adopt request")
		return
	}
	if !validUUID(in.DeviceID) || !sharedKeyAllowed(in.Key) {
		writeError(w, http.StatusBadRequest, "invalid device or setting")
		return
	}
	f, ok := settingsField(in.Key)
	if !ok {
		writeError(w, http.StatusBadRequest, "this setting cannot be shared")
		return
	}
	cfg, _, found, err := a.latestSnapshotConfig(r.Context(), in.DeviceID)
	if err != nil || !found {
		writeError(w, http.StatusBadRequest, "no configuration snapshot is stored for this device yet")
		return
	}
	value, exists := readSettingFromConfig(cfg, f)
	if !exists {
		writeError(w, http.StatusBadRequest, "this device does not have a value for that setting")
		return
	}
	if msg := f.validate(value); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not adopt the device value")
		return
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO shared_settings (key,scope_kind,scope_ref,value,updated_by) VALUES($1,$2,$3,$4,$5)
		ON CONFLICT (key,scope_kind,scope_ref) DO UPDATE SET value=EXCLUDED.value,updated_by=EXCLUDED.updated_by,updated_at=NOW()`,
		in.Key, scopeDevice, strings.ToLower(in.DeviceID), value, user.ID)
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "shared_settings.adopt", "shared_setting", in.Key,
			map[string]any{"key": in.Key, "device_id": in.DeviceID})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not adopt the device value")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func sharedKeyAllowed(key string) bool {
	for _, k := range sharedSettingKeys {
		if k == key {
			return true
		}
	}
	return false
}

// validateSharedSetting checks a profile entry against the allowed keys, the field's own
// validation and the scope rules.
func validateSharedSetting(s sharedSetting) string {
	if !sharedKeyAllowed(s.Key) {
		return "this setting cannot be shared"
	}
	f, ok := settingsField(s.Key)
	if !ok {
		return "this setting cannot be shared"
	}
	if msg := f.validate(s.Value); msg != "" {
		return msg
	}
	return validateSharedScope(s.ScopeKind, s.ScopeRef)
}

// validateSharedScope checks the scope kind and reference.
func validateSharedScope(kind, ref string) string {
	switch kind {
	case scopeAll:
		if ref != "" {
			return "a setting for all devices has no scope reference"
		}
	case scopeRole:
		if ref != "router" && ref != "ap" {
			return "role must be router or ap"
		}
	case scopeDevice:
		if !validUUID(ref) {
			return "invalid device ID"
		}
	default:
		return "scope must be all, role or device"
	}
	return ""
}

// normalizeSharedScope lowercases a device ID so it matches PostgreSQL's canonical UUID text.
func normalizeSharedScope(kind, ref string) string {
	if kind == scopeDevice {
		return strings.ToLower(ref)
	}
	return ref
}

func sharedRoleRef(role string) string {
	if role == "router" {
		return "router"
	}
	return "ap"
}

// resolveShared returns the value that applies to a device for one key: device scope beats
// role scope beats all.
func resolveShared(profile []sharedSetting, key, role, deviceID string) (string, bool) {
	best, rank := "", 0
	for _, s := range profile {
		if s.Key != key {
			continue
		}
		r := 0
		switch {
		case s.ScopeKind == scopeDevice && s.ScopeRef == deviceID:
			r = 3
		case s.ScopeKind == scopeRole && s.ScopeRef == sharedRoleRef(role):
			r = 2
		case s.ScopeKind == scopeAll:
			r = 1
		}
		if r > rank {
			best, rank = s.Value, r
		}
	}
	return best, rank > 0
}

type sharedDevice struct {
	ID   string
	Name string
	Role string
}

// planSharedDevice compares the resolved profile with one device's live configuration.
// Values that already match are dropped (the batch code rejects a no-op), options the device
// does not have are reported as skipped.
func planSharedDevice(d sharedDevice, cfg uciConfig, profile []sharedSetting) roamingEntry {
	e := roamingEntry{DeviceID: d.ID, DeviceName: d.Name, Variant: variantUnknown, Items: []sharedItem{}, Sections: []roamingSectionPlan{}}
	var skipped []string
	resolved := 0
	for _, key := range sharedSettingKeys {
		want, ok := resolveShared(profile, key, d.Role, d.ID)
		if !ok {
			continue
		}
		resolved++
		f, _ := settingsField(key)
		cur, exists := readSettingFromConfig(cfg, f)
		if !exists {
			skipped = append(skipped, f.Label+" is not available on this device.")
			continue
		}
		_, present := cfg[f.Config+"."+f.Section+"."+f.Option]
		if present && cur == want {
			continue
		}
		if present && f.validate(cur) != "" {
			// The undo batch must pass the same validation, so a value it could not put back
			// is left for the device page instead of being overwritten without a way back.
			skipped = append(skipped, f.Label+" has a value that cannot be restored by undo; change it on the device page.")
			continue
		}
		item := sharedItem{Setting: key, Label: f.Label, After: strPtr(want)}
		if present {
			item.Before = strPtr(cur)
		}
		e.Items = append(e.Items, item)
	}
	switch {
	case len(e.Items) > 0:
		e.Status = entryReady
		e.Warnings = skipped
	case len(skipped) > 0:
		e.Status = entrySkipped
		e.Reason = skipped[0]
	case resolved == 0:
		e.Status = entrySkipped
		e.Reason = "No shared setting applies to this device."
	default:
		e.Status = entryUnchanged
	}
	return e
}

// planSharedUndo restores the backed-up values of one applied entry against the live
// configuration. Options already at their backed-up value are left alone; the warnings name
// options that were changed after the run.
func planSharedUndo(applied roamingEntry, cfg uciConfig) ([]sharedItem, []string) {
	var out []sharedItem
	var warnings []string
	for _, it := range applied.Items {
		f, ok := settingsField(it.Setting)
		if !ok {
			continue
		}
		cur, exists := readSettingFromConfig(cfg, f)
		if !exists {
			warnings = append(warnings, applied.DeviceName+": "+it.Label+" is no longer available; it was skipped.")
			continue
		}
		_, present := cfg[f.Config+"."+f.Section+"."+f.Option]
		if it.After != nil && (!present || cur != *it.After) {
			warnings = append(warnings, applied.DeviceName+": "+it.Label+" was changed after the run; it is restored to the original anyway.")
		}
		undo := sharedItem{Setting: it.Setting, Label: it.Label}
		if present {
			undo.Before = strPtr(cur)
		}
		switch {
		case it.Before == nil && !present:
			continue
		case it.Before == nil:
			undo.After = nil
		case present && cur == *it.Before:
			continue
		default:
			undo.After = strPtr(*it.Before)
		}
		out = append(out, undo)
	}
	return out, warnings
}

// sharedInputs turns items into batch changes. A nil After deletes the option.
func sharedInputs(items []sharedItem) []configBatchInput {
	out := make([]configBatchInput, 0, len(items))
	for _, it := range items {
		in := configBatchInput{Setting: it.Setting}
		if it.After == nil {
			in.Remove = true
		} else {
			in.Value = *it.After
		}
		out = append(out, in)
	}
	return out
}

// sortSharedEntries puts access points first and the router last, so a mistake on the router
// never strands access points that were already changed. Ties sort by name.
func sortSharedEntries(entries []roamingEntry, roles map[string]string) {
	sort.SliceStable(entries, func(i, j int) bool {
		ri, rj := roles[entries[i].DeviceID] == "router", roles[entries[j].DeviceID] == "router"
		if ri != rj {
			return rj
		}
		return entries[i].DeviceName < entries[j].DeviceName
	})
}

func (a *app) loadSharedProfile(ctx context.Context) ([]sharedSetting, error) {
	rows, err := a.db.Query(ctx, `SELECT key, scope_kind, scope_ref, value, updated_at FROM shared_settings ORDER BY key, scope_kind, scope_ref`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sharedSetting{}
	for rows.Next() {
		var s sharedSetting
		if err := rows.Scan(&s.Key, &s.ScopeKind, &s.ScopeRef, &s.Value, &s.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (a *app) loadSharedDevices(ctx context.Context) ([]sharedDevice, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, d.role FROM devices d
		JOIN device_credentials c ON c.device_id=d.id ORDER BY d.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sharedDevice
	for rows.Next() {
		var d sharedDevice
		if err := rows.Scan(&d.ID, &d.Name, &d.Role); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// listSharedSettings serves GET /api/shared-settings: the profile and the keys it may carry.
func (a *app) listSharedSettings(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	profile, err := a.loadSharedProfile(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared settings")
		return
	}
	keys := []sharedKeyInfo{}
	for _, k := range sharedSettingKeys {
		f, _ := settingsField(k)
		keys = append(keys, sharedKeyInfo{Key: k, Label: f.Label, Kind: string(f.Kind), Help: f.Help})
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": profile, "keys": keys})
}

type sharedSettingRequest struct {
	Key       string `json:"key"`
	ScopeKind string `json:"scope_kind"`
	ScopeRef  string `json:"scope_ref"`
	Value     string `json:"value"`
}

// putSharedSetting serves PUT /api/shared-settings: set or replace one profile entry.
func (a *app) putSharedSetting(w http.ResponseWriter, r *http.Request) {
	a.changeSharedSetting(w, r, true)
}

// deleteSharedSetting serves DELETE /api/shared-settings: remove one profile entry. Devices
// keep their current values; the profile just stops asking for them.
func (a *app) deleteSharedSetting(w http.ResponseWriter, r *http.Request) {
	a.changeSharedSetting(w, r, false)
}

func (a *app) changeSharedSetting(w http.ResponseWriter, r *http.Request, set bool) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var in sharedSettingRequest
	if err := decodeJSONBody(w, r, sharedBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid shared setting request")
		return
	}
	s := sharedSetting{Key: in.Key, ScopeKind: in.ScopeKind, ScopeRef: normalizeSharedScope(in.ScopeKind, in.ScopeRef), Value: in.Value}
	msg := ""
	if set {
		msg = validateSharedSetting(s)
	} else if !sharedKeyAllowed(s.Key) {
		msg = "this setting cannot be shared"
	} else {
		msg = validateSharedScope(s.ScopeKind, s.ScopeRef)
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the shared setting")
		return
	}
	defer tx.Rollback(ctx)
	action := "shared_settings.set"
	if set {
		if s.ScopeKind == scopeDevice {
			var one int
			if err = tx.QueryRow(ctx, `SELECT 1 FROM devices WHERE id=$1`, s.ScopeRef).Scan(&one); errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "device not found")
				return
			}
		}
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO shared_settings (key,scope_kind,scope_ref,value,updated_by) VALUES($1,$2,$3,$4,$5)
				ON CONFLICT (key,scope_kind,scope_ref) DO UPDATE SET value=EXCLUDED.value,updated_by=EXCLUDED.updated_by,updated_at=NOW()`,
				s.Key, s.ScopeKind, s.ScopeRef, s.Value, user.ID)
		}
	} else {
		action = "shared_settings.remove"
		var ct pgconn.CommandTag
		ct, err = tx.Exec(ctx, `DELETE FROM shared_settings WHERE key=$1 AND scope_kind=$2 AND scope_ref=$3`, s.Key, s.ScopeKind, s.ScopeRef)
		if err == nil && ct.RowsAffected() == 0 {
			writeError(w, http.StatusNotFound, "shared setting not found")
			return
		}
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, action, "shared_setting", s.Key,
			map[string]any{"key": s.Key, "scope_kind": s.ScopeKind, "scope_ref": s.ScopeRef})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the shared setting")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
