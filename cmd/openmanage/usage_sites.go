package main

import (
	"context"
	"encoding/hex"
	"net"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

const (
	siteHistoryKeepDays     = 14
	siteHistoryMaxPerDevDay = 20
	siteHistoryHardRowCap   = 5000
	siteHistoryTopDisplay   = 10
)

var twoPartPublicSuffixes = map[string]bool{
	"co.uk": true, "org.uk": true, "gov.uk": true, "ac.uk": true,
	"com.au": true, "net.au": true, "org.au": true,
	"co.jp": true, "ne.jp": true, "or.jp": true,
	"co.in": true, "net.in": true, "org.in": true,
	"com.br": true, "com.mx": true, "co.nz": true, "co.za": true,
}

// registrableDomain normalizes a hostname to eTLD+1 (no paths, no ports, lowercase).
// IP addresses are kept as-is only when no domain name was resolved.
func registrableDomain(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.Trim(s, "[] .")
	if s == "" {
		return ""
	}
	if ip := net.ParseIP(s); ip != nil {
		return ip.String()
	}
	if d, err := publicsuffix.EffectiveTLDPlusOne(s); err == nil && d != "" {
		return d
	}
	parts := strings.Split(s, ".")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			clean = append(clean, p)
		}
	}
	if len(clean) <= 2 {
		return strings.Join(clean, ".")
	}
	tail2 := clean[len(clean)-2] + "." + clean[len(clean)-1]
	if twoPartPublicSuffixes[tail2] && len(clean) >= 3 {
		return clean[len(clean)-3] + "." + tail2
	}
	return tail2
}

type siteDailyRollup struct {
	ClientKeyHex string
	Site         string
	UpBytes      int64
	DownBytes    int64
}

// foldSiteRollups aggregates per-client flow bytes by registrable domain, skips excluded clients,
// and caps each client to at most siteHistoryMaxPerDevDay (20) sites sorted by total bytes desc.
func foldSiteRollups(rows []siteDailyRollup, excluded map[string]bool) []siteDailyRollup {
	type key struct{ client, site string }
	sums := map[key]*siteDailyRollup{}
	for _, r := range rows {
		if r.ClientKeyHex == "" || excluded[r.ClientKeyHex] {
			continue
		}
		site := registrableDomain(r.Site)
		if site == "" {
			continue
		}
		if r.UpBytes < 0 || r.DownBytes < 0 {
			continue
		}
		k := key{r.ClientKeyHex, site}
		cur, ok := sums[k]
		if !ok {
			cur = &siteDailyRollup{ClientKeyHex: r.ClientKeyHex, Site: site}
			sums[k] = cur
		}
		cur.UpBytes += r.UpBytes
		cur.DownBytes += r.DownBytes
	}
	byClient := map[string][]siteDailyRollup{}
	for _, v := range sums {
		byClient[v.ClientKeyHex] = append(byClient[v.ClientKeyHex], *v)
	}
	clients := make([]string, 0, len(byClient))
	for c := range byClient {
		clients = append(clients, c)
	}
	sort.Strings(clients)

	out := []siteDailyRollup{}
	for _, c := range clients {
		list := byClient[c]
		sort.Slice(list, func(i, j int) bool {
			ti := list[i].UpBytes + list[i].DownBytes
			tj := list[j].UpBytes + list[j].DownBytes
			if ti != tj {
				return ti > tj
			}
			return list[i].Site < list[j].Site
		})
		if len(list) > siteHistoryMaxPerDevDay {
			list = list[:siteHistoryMaxPerDevDay]
		}
		out = append(out, list...)
	}
	return out
}

// recordSiteDaily writes folded daily site rows only when site_history_enabled is true and
// enforces the 14-day retention window and 5,000-row hard cap.
func (a *app) recordSiteDaily(ctx context.Context, day time.Time, rows []siteDailyRollup) error {
	var enabled bool
	if err := a.db.QueryRow(ctx, `SELECT site_history_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&enabled); err != nil || !enabled {
		return err
	}
	// One transaction: the exclusion check and the upsert are the same statement, so a client
	// excluded mid-fold never gets rows. A failed exclusion read fails closed (nothing written).
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	excluded := map[string]bool{}
	erows, err := tx.Query(ctx, `SELECT encode(client_key,'hex') FROM usage_site_excluded`)
	if err != nil {
		return err
	}
	for erows.Next() {
		var k string
		if erows.Scan(&k) == nil {
			excluded[k] = true
		}
	}
	erows.Close()
	if err := erows.Err(); err != nil {
		return err
	}
	folded := foldSiteRollups(rows, excluded)
	dayStr := day.UTC().Format("2006-01-02")
	touched := map[string][]byte{}
	for _, r := range folded {
		ck, err := hex.DecodeString(r.ClientKeyHex)
		if err != nil {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO usage_site_daily (client_key, day, site, up_bytes, down_bytes)
			SELECT $1::bytea, $2::date, $3, $4, $5
			WHERE NOT EXISTS (SELECT 1 FROM usage_site_excluded WHERE client_key=$1::bytea)
			ON CONFLICT (client_key, day, site) DO UPDATE SET
				up_bytes = GREATEST(usage_site_daily.up_bytes, EXCLUDED.up_bytes),
				down_bytes = GREATEST(usage_site_daily.down_bytes, EXCLUDED.down_bytes)`,
			ck, dayStr, r.Site, r.UpBytes, r.DownBytes); err != nil {
			return err
		}
		touched[r.ClientKeyHex] = ck
	}
	// Per-device-day cap: a fold only caps its own batch, so earlier folds plus this one can
	// exceed it. Keep the top siteHistoryMaxPerDevDay sites by bytes.
	for _, ck := range touched {
		if _, err := tx.Exec(ctx, `DELETE FROM usage_site_daily WHERE client_key=$1 AND day=$2::date AND site NOT IN (
			SELECT site FROM usage_site_daily WHERE client_key=$1 AND day=$2::date
			ORDER BY (up_bytes + down_bytes) DESC, site ASC LIMIT $3)`,
			ck, dayStr, siteHistoryMaxPerDevDay); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	// Retention: 14 days + hard cap 5,000 rows total (trim lowest-bytes rows).
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_site_daily WHERE day < CURRENT_DATE - $1::int`, siteHistoryKeepDays)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_site_daily WHERE (client_key, day, site) NOT IN (
		SELECT client_key, day, site FROM usage_site_daily
		ORDER BY (up_bytes + down_bytes) DESC, day DESC
		LIMIT $1
	)`, siteHistoryHardRowCap)
	return nil
}

// siteRows turns one device's connections into site rows. Home-network and multicast
// destinations are not sites.
func siteRows(clientKeyHex string, top []usageFlowTop) []siteDailyRollup {
	var rows []siteDailyRollup
	for _, t := range top {
		if ip := net.ParseIP(t.Dst); ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			continue
		}
		site := t.DstName
		if site == "" {
			site = t.Dst
		}
		rows = append(rows, siteDailyRollup{ClientKeyHex: clientKeyHex, Site: site, UpBytes: t.Up, DownBytes: t.Down})
	}
	return rows
}

const siteCollectEvery = 5 * time.Minute

// siteNamesState says how the last connection reading named addresses and why it may have
// counted no bytes, so the page can say it. Memory only; empty until the first reading.
type siteNamesState struct {
	// From is "dns_server", "adguard", "router_log" or "off".
	From     string `json:"names_from,omitempty"`
	Error    string `json:"names_error,omitempty"`
	RouterID string `json:"router_id,omitempty"`
	// Uncounted is "accounting" or "offload".
	Uncounted string `json:"uncounted,omitempty"`
}

type siteNamesStatus struct {
	mu    sync.Mutex
	state siteNamesState
}

func (s *siteNamesStatus) set(v siteNamesState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = v
}

func (s *siteNamesStatus) get() siteNamesState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func uncountedReason(accounting bool, rows []usageFlowRow) string {
	if !accounting {
		return "accounting"
	}
	if slices.ContainsFunc(rows, func(r usageFlowRow) bool { return r.Offloaded }) {
		return "offload"
	}
	return ""
}

// siteCollector spaces the background reads.
type siteCollector struct {
	mu   sync.Mutex
	last time.Time
}

func (c *siteCollector) due(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.last.IsZero() && now.Sub(c.last) < siteCollectEvery {
		return false
	}
	c.last = now
	return true
}

// collectSiteHistory reads the main router's connections in the background while site history is
// on, so the list fills without anyone opening Live connections. Read-only.
func (a *app) collectSiteHistory(ctx context.Context) {
	var enabled bool
	if err := a.db.QueryRow(ctx, `SELECT site_history_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&enabled); err != nil || !enabled {
		return
	}
	var deviceID string
	if err := a.db.QueryRow(ctx, `SELECT device_id::text FROM usage_counters WHERE is_wan ORDER BY read_at DESC LIMIT 1`).Scan(&deviceID); err != nil {
		return
	}
	now := time.Now().UTC()
	if !a.siteCollect.due(now) || a.scheduledJobBusy(ctx, deviceID) {
		return
	}
	_, _ = a.loadUsageFlows(ctx, deviceID, now)
}

// recordFlowSiteHistory extracts per-client site rollups from a live flows view and persists
// them when site_history_enabled is on. Best-effort and bounded.
func (a *app) recordFlowSiteHistory(ctx context.Context, now time.Time, devices []usageFlowDevice) {
	if a.db == nil || len(devices) == 0 {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		return
	}
	hexByIP := map[string]string{}
	for mac, ip := range a.clientIPs.all() {
		hexByIP[ip] = hex.EncodeToString(clientKey(key, mac))
	}
	var rows []siteDailyRollup
	for _, d := range devices {
		ckHex := hexByIP[d.IP]
		if ckHex == "" {
			continue
		}
		rows = append(rows, siteRows(ckHex, d.Top)...)
	}
	if len(rows) > 0 {
		_ = a.recordSiteDaily(ctx, now, rows)
	}
}

type clientSiteRow struct {
	Site string `json:"site"`
	// Kind is "name" (a looked-up site name), "owner" (only the address owner is known) or
	// "unnamed". Addresses counts the addresses an owner or unnamed row stands for.
	Kind      string `json:"kind"`
	Addresses int    `json:"addresses,omitempty"`
	UpBytes   int64  `json:"up_bytes"`
	DownBytes int64  `json:"down_bytes"`
}

type clientSitesResponse struct {
	ClientID string          `json:"client_id"`
	Days     int             `json:"days"`
	Enabled  bool            `json:"enabled"`
	Excluded bool            `json:"excluded"`
	Sites    []clientSiteRow `json:"sites"`
	siteNamesState
}

// wifiClientSites handles GET /api/wifi-clients/{id}/sites?days=1|7.
// Pure store-only read; side-effect free.
func (a *app) wifiClientSites(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_client_usage") {
		return
	}
	id := r.PathValue("id")
	if !clientIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	days := 1
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n == 7 {
			days = 7
		}
	}
	res := clientSitesResponse{ClientID: id, Days: days, Sites: []clientSiteRow{}}
	ctx := r.Context()
	if err := a.db.QueryRow(ctx, `SELECT site_history_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&res.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read site history settings")
		return
	}
	_ = a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM usage_site_excluded WHERE client_key=decode($1,'hex'))`, id).Scan(&res.Excluded)
	if !res.Enabled || res.Excluded {
		writeJSON(w, http.StatusOK, res)
		return
	}
	rows, err := a.db.Query(ctx, `SELECT site, SUM(up_bytes)::bigint, SUM(down_bytes)::bigint
		FROM usage_site_daily
		WHERE client_key=decode($1,'hex') AND day >= CURRENT_DATE - $2::int
		GROUP BY site
		ORDER BY SUM(up_bytes + down_bytes) DESC, site ASC`, id, max(days-1, 1))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read site history")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var row clientSiteRow
		if err := rows.Scan(&row.Site, &row.UpBytes, &row.DownBytes); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read site history")
			return
		}
		res.Sites = append(res.Sites, row)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read site history")
		return
	}
	res.Sites = groupSiteRows(res.Sites, addressOwner, siteHistoryTopDisplay)
	res.siteNamesState = a.siteNames.get()
	writeJSON(w, http.StatusOK, res)
}

// updateClientSiteExclude handles PUT /api/wifi-clients/{id}/sites/exclude (admin only).
func (a *app) updateClientSiteExclude(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "update_monitoring_settings") {
		return
	}
	id := r.PathValue("id")
	if !clientIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	var body struct {
		Excluded bool `json:"excluded"`
	}
	if err := decodeJSONBody(w, r, 4096, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	user := currentUser(r)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save preference")
		return
	}
	defer tx.Rollback(ctx)
	if body.Excluded {
		if _, err := tx.Exec(ctx, `INSERT INTO usage_site_excluded(client_key) VALUES(decode($1,'hex')) ON CONFLICT DO NOTHING`, id); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save preference")
			return
		}
		_, _ = tx.Exec(ctx, `DELETE FROM usage_site_daily WHERE client_key=decode($1,'hex')`, id)
	} else {
		if _, err := tx.Exec(ctx, `DELETE FROM usage_site_excluded WHERE client_key=decode($1,'hex')`, id); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save preference")
			return
		}
	}
	_ = insertAuditEvent(ctx, tx, user.ID, "usage.sites.exclude", "wifi_client", id, map[string]any{"excluded": body.Excluded})
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save preference")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"client_id": id, "excluded": body.Excluded})
}

// clearSiteHistory handles DELETE /api/usage/sites (admin only).
func (a *app) clearSiteHistory(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "clear_usage") {
		return
	}
	user := currentUser(r)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear site history")
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM usage_site_daily`); err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear site history")
		return
	}
	_ = insertAuditEvent(ctx, tx, user.ID, "usage.sites.clear", "usage", "sites", map[string]any{"cleared": true})
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear site history")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
}
