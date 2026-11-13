package main

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// Pillar 11 (docs/updateplan-build.md S8a): per-user UI preferences. Each authenticated
// user reads and writes only their own row; no audit row is written because this is the
// user's own display setting, like the client-side theme.

const uiPrefsBodyLimit = 1024

type uiPrefs struct {
	SimpleMode bool `json:"simple_mode"`
}

func uiPrefsFromJSON(raw []byte) uiPrefs {
	prefs := uiPrefs{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &prefs) // stored by this API; a bad object falls back to defaults
	}
	return prefs
}

// getUIPrefs serves GET /api/preferences/ui for the signed-in user.
func (a *app) getUIPrefs(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, readOnlyRoles...) {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var raw []byte
	err := a.db.QueryRow(r.Context(), `SELECT ui_prefs FROM users WHERE id=$1`, user.ID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load preferences")
		return
	}
	writeJSON(w, http.StatusOK, uiPrefsFromJSON(raw))
}

// putUIPrefs serves PUT /api/preferences/ui. Only the caller's row is updated, and only the
// keys in this request are merged, so a later preference does not erase simple_mode.
func (a *app) putUIPrefs(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, readOnlyRoles...) {
		return
	}
	var in uiPrefs
	if err := decodeJSONBody(w, r, uiPrefsBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid preferences")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var raw []byte
	err := a.db.QueryRow(r.Context(), `UPDATE users
		SET ui_prefs = jsonb_set(COALESCE(ui_prefs, '{}'::jsonb), '{simple_mode}', to_jsonb($2::boolean), true)
		WHERE id=$1 RETURNING ui_prefs`, user.ID, in.SimpleMode).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save preferences")
		return
	}
	writeJSON(w, http.StatusOK, uiPrefsFromJSON(raw))
}
