package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
)

// Pillar 11 (docs/guided-care.md G8): per-user UI preferences. Each authenticated
// user reads and writes only their own row; no audit row is written because this is the
// user's own display setting, like the client-side theme.

const uiPrefsBodyLimit = 4096

type uiPrefs struct {
	// SimpleMode is the old Simple | Expert choice. The UI no longer sets it; it stays so a
	// stored value and an old client still read and write.
	SimpleMode bool `json:"simple_mode"`
	// FineTuneOpen opens every Fine-tune section and keeps technical errors and names.
	FineTuneOpen *bool `json:"fine_tune_open,omitempty"`
	// UX14 workspace preferences: pinned pages, Home card order and hidden cards, and the
	// visible columns per table. Values are short ids from the UI, never free text.
	Pins       []string            `json:"pins,omitempty"`
	HomeOrder  []string            `json:"home_order,omitempty"`
	HomeHidden []string            `json:"home_hidden,omitempty"`
	TableCols  map[string][]string `json:"table_cols,omitempty"`
}

var uiPrefID = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)

func validPrefIDs(ids []string, max int) bool {
	if len(ids) > max {
		return false
	}
	for _, id := range ids {
		if !uiPrefID.MatchString(id) {
			return false
		}
	}
	return true
}

// checkUIPrefs accepts exactly the known keys and validates each typed value. Unknown keys
// stay rejected even though the body is decoded into a map.
func checkUIPrefs(raw map[string]json.RawMessage) (uiPrefs, string) {
	var out uiPrefs
	for key, value := range raw {
		switch key {
		case "simple_mode":
			if err := json.Unmarshal(value, &out.SimpleMode); err != nil {
				return out, "simple_mode must be true or false"
			}
		case "fine_tune_open":
			var on bool
			if err := json.Unmarshal(value, &on); err != nil {
				return out, "fine_tune_open must be true or false"
			}
			out.FineTuneOpen = &on
		case "pins", "home_order", "home_hidden":
			var ids []string
			if err := json.Unmarshal(value, &ids); err != nil || !validPrefIDs(ids, 100) {
				return out, key + " must be a list of short page ids"
			}
			switch key {
			case "pins":
				out.Pins = ids
			case "home_order":
				out.HomeOrder = ids
			default:
				out.HomeHidden = ids
			}
		case "table_cols":
			var cols map[string][]string
			if err := json.Unmarshal(value, &cols); err != nil || len(cols) > 50 {
				return out, "table_cols must map a table id to a list of column ids"
			}
			for table, columns := range cols {
				if !uiPrefID.MatchString(table) || !validPrefIDs(columns, 50) {
					return out, "table_cols has an invalid table or column id"
				}
			}
			out.TableCols = cols
		default:
			return out, "unknown preference key"
		}
	}
	return out, ""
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
	if !require(w, r, "get_u_i_prefs") {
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
	if !require(w, r, "put_u_i_prefs") {
		return
	}
	var in map[string]json.RawMessage
	if err := decodeJSONBody(w, r, uiPrefsBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid preferences")
		return
	}
	if _, msg := checkUIPrefs(in); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	patch, _ := json.Marshal(in)
	user := r.Context().Value(userContextKey).(authUser)
	var raw []byte
	err := a.db.QueryRow(r.Context(), `UPDATE users
		SET ui_prefs = COALESCE(ui_prefs, '{}'::jsonb) || $2::jsonb
		WHERE id=$1 RETURNING ui_prefs`, user.ID, patch).Scan(&raw)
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
