package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Pillar 11 (plan.md Section 17, docs/guided-care.md G1): one ranked attention feed across
// the fleet. Everything is computed from data OpenManage already holds; no source contacts a
// device. Items are safe for every signed-in role: no MACs, passphrases, keys or raw UCI.
//
// The base list is cached for 30 seconds. Dismissals are per user and applied after the
// cache, so one user hiding an item never hides it for anyone else.

const (
	attentionCacheTTL     = 30 * time.Second
	attentionBuildTimeout = 20 * time.Second
	// Retry may rebuild at most this often.
	attentionRefreshFloor   = 2 * time.Second
	attentionDismissBodyMax = 1024
	attentionMaxDismissDays = 30
)

type attentionDevice struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

type attentionFigure struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit,omitempty"`
}

type attentionEvidence struct {
	From    *time.Time        `json:"from,omitempty"`
	To      *time.Time        `json:"to,omitempty"`
	Figures []attentionFigure `json:"figures,omitempty"`
}

type attentionAction struct {
	Kind  string `json:"kind"` // navigate, preview or repair
	Path  string `json:"path"`
	Label string `json:"label,omitempty"`
	Radio string `json:"radio,omitempty"` // repair: the radio to restart
}

type attentionItem struct {
	Key      string            `json:"key"`
	Severity string            `json:"severity"` // problem, warning or note
	Source   string            `json:"source"`
	Title    string            `json:"title"`
	Detail   string            `json:"detail"`
	Devices  []attentionDevice `json:"devices,omitempty"`
	Evidence attentionEvidence `json:"evidence"`
	Action   attentionAction   `json:"action"`
	// Since is the stored timestamp behind the item (when the condition started, the
	// snapshot/poll it came from, or when no earlier time exists, the check time). Equally
	// severe items are ordered by it.
	Since       time.Time `json:"since"`
	Dismissible bool      `json:"dismissible"`
	// Ask carries the connection question for source "connections" so the feed can offer its
	// answers in place. Other sources leave it nil.
	Ask *connectionAsk `json:"ask,omitempty"`
	// detailNoValues replaces Detail for every role but Admin when Detail quotes setting values.
	detailNoValues string
}

type attentionDismissed struct {
	attentionItem
	DismissedUntil time.Time `json:"dismissed_until"`
}

type attentionResponse struct {
	Items       []attentionItem      `json:"items"`
	Dismissed   []attentionDismissed `json:"dismissed"`
	Unavailable []string             `json:"unavailable,omitempty"`
	// Reasons says, in plain words, why each unavailable check could not run.
	Reasons     []attentionFailure `json:"unavailable_reasons,omitempty"`
	GeneratedAt time.Time          `json:"generated_at"`
	// FirmwareCheck says whether "no update item" means "up to date": on, off (the build
	// server is turned off, so nothing was compared) or failed.
	FirmwareCheck string `json:"firmware_check"`
}

// attentionCache holds the base feed. It is not keyed by user because the items contain no
// per-user data; dismissals are applied on top.
type attentionCache struct {
	mu          sync.Mutex
	at          time.Time
	items       []attentionItem
	unavailable []string
	reasons     []attentionFailure
}

// attentionFailure is one check that could not run, with a plain reason for the user.
type attentionFailure struct {
	Source string `json:"source"`
	Label  string `json:"label"`
	Reason string `json:"reason"`
}

// invalidate drops the cached feed so the next read rebuilds it.
func (c *attentionCache) invalidate() {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
}

// attentionKeyRe matches the keys the sources produce. A segment cannot contain a slash, so
// the key always fits one URL path value.
var attentionKeyRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:@\[\],-]{0,199}$`)

// listAttention serves GET /api/attention. Every signed-in role may read the feed; the
// response includes the caller's own dismissed items so the UI can offer Restore.
func (a *app) listAttention(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_attention") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	// Read the caller's dismissals first: if building the feed takes a while, the request
	// still has budget left to answer instead of failing after the build.
	dismissed, err := a.loadAttentionDismissals(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load dismissed items")
		return
	}
	items, unavailable, at, err := a.cachedAttention(r.Context(), r.URL.Query().Get("refresh") == "1")
	reasons := a.attentionReasons()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not build the attention list")
		return
	}
	// Connection questions depend on this user's snoozes, so they are added after the shared
	// cache instead of being cached with it. Copy the cached slice first: append must never
	// write into the array another request is reading. They are notes: they never hide a problem.
	askItem, askHidden, askErr := a.connectionAskAttention(r.Context(), dismissed)
	if askErr != nil {
		unavailable = append(append(make([]string, 0, len(unavailable)+1), unavailable...), "connections")
	} else if askItem != nil {
		merged := make([]attentionItem, 0, len(items)+1)
		merged = append(merged, items...)
		merged = append(merged, *askItem)
		items = sortAttention(merged)
	}
	visible := make([]attentionItem, 0, len(items))
	hidden := make([]attentionDismissed, 0)
	for _, item := range items {
		// Best-practice findings are derived from configuration snapshots, which are
		// admin-only (the config-export role). Only admins see them in the feed.
		if item.Source == "best_practice" && !configExportOperation.allows(user.Role) {
			continue
		}
		// Setting values in outside-change lines are for Admin only (store review R8).
		if item.detailNoValues != "" && user.Role != roleAdmin {
			item.Detail = item.detailNoValues
		}
		// Read-only users cannot write a dismissal, so do not advertise one.
		if user.Role == "readonly" {
			item.Dismissible = false
		}
		// A dismissal only hides the note it was made for. If the same key later turns into
		// a warning (for example a nearly full DHCP pool becoming full), show it.
		if until, ok := dismissed[item.Key]; ok && item.Severity == "note" {
			hidden = append(hidden, attentionDismissed{attentionItem: item, DismissedUntil: until})
			continue
		}
		visible = append(visible, item)
	}
	hidden = append(hidden, askHidden...)
	writeJSON(w, http.StatusOK, attentionResponse{Items: visible, Dismissed: hidden, Unavailable: unavailable, Reasons: reasons, GeneratedAt: at, FirmwareCheck: a.firmwareCheckState(r.Context(), unavailable)})
}

// dismissAttention serves POST /api/attention/{key}/dismiss with {"days": 1..30}.
func (a *app) dismissAttention(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "dismiss_attention") {
		return
	}
	key := r.PathValue("key")
	if !attentionKeyRe.MatchString(key) {
		writeError(w, http.StatusBadRequest, "invalid attention item")
		return
	}
	var in struct {
		Days int `json:"days"`
	}
	if err := decodeJSONBody(w, r, attentionDismissBodyMax, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if in.Days < 1 || in.Days > attentionMaxDismissDays {
		writeError(w, http.StatusBadRequest, "days must be between 1 and 30")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	items, _, _, err := a.cachedAttention(ctx, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the attention list")
		return
	}
	found, dismissible := false, false
	for _, item := range items {
		if item.Key != key {
			continue
		}
		// Match the list's role filter so a non-admin cannot probe admin-only items.
		if item.Source == "best_practice" && !configExportOperation.allows(user.Role) {
			break
		}
		found, dismissible = true, item.Dismissible
		break
	}
	if !found {
		writeError(w, http.StatusNotFound, "attention item not found")
		return
	}
	if !dismissible {
		writeError(w, http.StatusBadRequest, "only note items can be dismissed")
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the dismissal")
		return
	}
	defer tx.Rollback(ctx)
	// Expired rows are ignored by the read path; clean them when a dismissal is written so
	// the table cannot grow without bound.
	if _, err = tx.Exec(ctx, `DELETE FROM attention_dismissals WHERE dismissed_until <= NOW()`); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the dismissal")
		return
	}
	var until time.Time
	err = tx.QueryRow(ctx, `INSERT INTO attention_dismissals (user_id, item_key, dismissed_until)
		VALUES ($1, $2, NOW() + make_interval(days => $3))
		ON CONFLICT (user_id, item_key) DO UPDATE
		SET dismissed_until=EXCLUDED.dismissed_until
		RETURNING dismissed_until`, user.ID, key, in.Days).Scan(&until)
	if err == nil {
		err = setUserFact(ctx, tx, ufDismissal, "attention:"+user.ID+":"+key, user.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "attention.dismiss", "attention", key, map[string]any{"days": in.Days})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the dismissal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dismissed": true, "dismissed_until": until})
}

// restoreAttention serves DELETE /api/attention/{key} and makes the item visible again.
func (a *app) restoreAttention(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "restore_attention") {
		return
	}
	key := r.PathValue("key")
	if !attentionKeyRe.MatchString(key) {
		writeError(w, http.StatusBadRequest, "invalid attention item")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not restore the item")
		return
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM attention_dismissals WHERE user_id=$1 AND item_key=$2`, user.ID, key)
	if err == nil && tag.RowsAffected() > 0 {
		err = insertAuditEvent(ctx, tx, user.ID, "attention.restore", "attention", key, map[string]string{})
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufDismissal, "attention:"+user.ID+":"+key, user.ID, true)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not restore the item")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"dismissed": false})
}

func (a *app) loadAttentionDismissals(ctx context.Context, userID string) (map[string]time.Time, error) {
	rows, err := a.db.Query(ctx, `SELECT item_key, dismissed_until
		FROM attention_dismissals WHERE user_id=$1 AND dismissed_until > NOW()`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var key string
		var until time.Time
		if err := rows.Scan(&key, &until); err != nil {
			return nil, err
		}
		out[key] = until
	}
	return out, rows.Err()
}

// cachedAttention returns the base feed, the sources that could not run, and when the feed
// was computed. A cache miss computes the feed while holding the lock, so one slow source
// cannot stampede the database. The build uses a detached context: a caller that disconnects
// should not leave the cache empty for the next caller.
// force (the Retry button) skips the cache, but never rebuilds more than once per
// attentionRefreshFloor, so a double click or a busy page cannot stampede the sources.
func (a *app) cachedAttention(ctx context.Context, force bool) ([]attentionItem, []string, time.Time, error) {
	a.attention.mu.Lock()
	defer a.attention.mu.Unlock()
	ttl := attentionCacheTTL
	if force {
		ttl = attentionRefreshFloor
	}
	if !a.attention.at.IsZero() && time.Since(a.attention.at) < ttl {
		return a.attention.items, a.attention.unavailable, a.attention.at, nil
	}
	buildCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), attentionBuildTimeout)
	defer cancel()
	if force {
		buildCtx = withFreshBuildServer(buildCtx)
	}
	items, unavailable, reasons, err := a.buildAttentionDetailed(buildCtx)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	a.attention.reasons = reasons
	a.attention.at = time.Now()
	a.attention.items = items
	a.attention.unavailable = unavailable
	return items, unavailable, a.attention.at, nil
}

// firmwareCheckState reports whether the feed compared devices with the release list.
func (a *app) firmwareCheckState(ctx context.Context, unavailable []string) string {
	if slices.Contains(unavailable, "firmware") {
		return "failed"
	}
	if _, err := a.firmwareBuildServer(ctx); err != nil {
		if errors.Is(err, errBuildServerDisabled) {
			return "off"
		}
		return "failed"
	}
	return "on"
}

// attentionReasons returns the plain reasons the last build recorded.
func (a *app) attentionReasons() []attentionFailure {
	a.attention.mu.Lock()
	defer a.attention.mu.Unlock()
	return append([]attentionFailure(nil), a.attention.reasons...)
}

// buildAttentionDetailed collects the sources. Devices are required: without them the feed would
// silently look healthy. A failing optional source is logged (by name only), reported in
// `unavailable`, and skipped so one broken check cannot hide the rest.
func (a *app) buildAttentionDetailed(ctx context.Context) ([]attentionItem, []string, []attentionFailure, error) {
	now := time.Now()
	items, err := a.attentionDeviceItems(ctx, now)
	if err != nil {
		return nil, nil, nil, err
	}
	var reasons []attentionFailure
	unavailable := []string{}
	sources := []struct {
		name string
		run  func(context.Context, time.Time) ([]attentionItem, error)
	}{
		{"drift", a.attentionDriftItems},
		{"config_check", a.attentionConfigCheckItems},
		{"best_practice", a.attentionBestPracticeItems},
		{"firmware", a.attentionFirmwareItems},
		{"ipam", a.attentionIPAMItems},
		{"advisor", a.attentionAdvisorItems},
		{"backups", a.attentionBackupItems},
		{"guest_keys", a.attentionGuestKeyItems},
		{"setup", a.attentionSetupItems},
		{"watchcat", a.attentionWatchcatItems},
		{"igmp", a.attentionIGMPItems},
		{"https_cert", a.attentionHTTPSCertItems},
		{"guest_bot", a.attentionGuestBotItems},
		{"wifi_on_air", a.attentionOffAirItems},
		{"wifi_heard", a.attentionNotHeardItems},
	}
	for _, source := range sources {
		more, err := source.run(ctx, now)
		if err != nil {
			log.Printf("attention: the %s source could not be read", source.name)
			unavailable = append(unavailable, source.name)
			reasons = append(reasons, attentionFailureFor(source.name, err))
			continue
		}
		items = append(items, more...)
	}
	return sortAttention(items), unavailable, reasons, nil
}

var attentionSourceLabels = map[string]string{
	"firmware": "Firmware updates", "drift": "Outside changes", "config_check": "Configuration check",
	"best_practice": "Best-practice check", "ipam": "Addresses", "advisor": "Wi-Fi advisor",
	"backups": "Backups", "guest_keys": "Guest keys", "setup": "Setup", "watchcat": "Watchcat",
	"igmp": "Multicast", "https_cert": "HTTPS certificate", "guest_bot": "Guest bot", "wifi_on_air": "Wi-Fi broadcasting", "wifi_heard": "Wi-Fi neighbour check", "connections": "Connections",
}

// attentionFailureFor turns a source error into a plain reason. Only fixed wording is used,
// never the raw error, so no address or secret can leak into the feed.
func attentionFailureFor(source string, err error) attentionFailure {
	label := attentionSourceLabels[source]
	if label == "" {
		label = source
	}
	reason := "OpenManage could not read this check. Try again; if it keeps failing, see the server log."
	if source == "firmware" {
		switch {
		case errors.Is(err, errBuildServerTimeout):
			reason = "The firmware release server did not answer in time. Check this server's internet connection."
		case errors.Is(err, errBuildServerDNS):
			reason = "This OpenManage server cannot look up the firmware release server's name. Check its DNS and internet."
		case errors.Is(err, errBuildServerUnreachable):
			reason = "This OpenManage server cannot reach the firmware release server. Check its internet connection or firewall."
		case errors.Is(err, errBuildServerNotFound):
			reason = "The firmware release server has no release list at the saved address. Check the address in Updates."
		default:
			var m string
			if err != nil {
				m = err.Error()
			}
			if strings.Contains(m, "HTTP ") {
				reason = "The firmware release server answered with an error. Try again in a few minutes."
			} else if strings.Contains(m, "address is invalid") {
				reason = "The saved firmware release server address is not valid. Fix it in Updates."
			}
		}
	}
	return attentionFailure{Source: source, Label: label, Reason: reason}
}

// sortAttention orders by severity, then by how long the condition has been present
// (oldest first), then by title and key for a stable order.
func sortAttention(items []attentionItem) []attentionItem {
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := attentionSeverityRank(items[i].Severity), attentionSeverityRank(items[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if !items[i].Since.Equal(items[j].Since) {
			return items[i].Since.Before(items[j].Since)
		}
		if items[i].Title != items[j].Title {
			return items[i].Title < items[j].Title
		}
		return items[i].Key < items[j].Key
	})
	return items
}

func attentionSeverityRank(severity string) int {
	switch severity {
	case "problem":
		return 0
	case "warning":
		return 1
	case "note":
		return 2
	default:
		return 3
	}
}

func attentionTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
