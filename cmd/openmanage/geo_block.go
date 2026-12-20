package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Network-wide country blocking (docs/dev/design/geo-block.md). OpenManage keeps the
// country list in geo_blocks and sends runtime nftables rules to the main router. The
// router stores no country sets on flash: the table inet openmanage_geo lives in memory
// only and is lost on reboot. The admin re-applies it from the stored list.
//
// The router rules are one set per blocked country and one drop rule per set in a
// forward chain. The whole table is replaced atomically with `nft -f -`. Before the
// write the current chain is read so a failed apply can put the previous rules back.

const (
	geoBlockBodyLimit      = 4 << 10
	geoBlockApplyTimeout   = 90 * time.Second
	geoBlockRouteTimeout   = 120 * time.Second
	geoBlockLargeCIDRs     = 10000
	geoBlockLargeBytes     = 1 << 20
	geoBlockAttribution    = "IP Geolocation by DB-IP"
	geoBlockAttributionURL = "https://db-ip.com"
)

var geoBlockApplyOperation = operation{
	Name: "geo_block_apply", Label: "Apply country block rules", Class: operationWrite,
	Roles: rolesAdmin, Timeout: geoBlockApplyTimeout, OutputLimit: 8 * 1024, Audit: auditTransactional,
	command: "nft -f -",
}

// geoBlockReadOperation prints the forward chain of the OpenManage geo table, or
// "missing" when the table is not there. It never prints the set elements, so a large
// country set does not flood the SSH output.
var geoBlockReadOperation = withTimeout(10*time.Second, readOperation("geo_block_table", "Country block rules",
	`command -v nft >/dev/null 2>&1 || { echo nft-missing; exit 0; }; `+
		`nft list chain inet openmanage_geo forward 2>/dev/null || echo missing`))

type geoBlockRequest struct {
	CountryCode string `json:"country_code"`
	Block       bool   `json:"block"`
	Acknowledge bool   `json:"acknowledge,omitempty"`
}

type geoBlockEntry struct {
	CountryCode   string     `json:"country_code"`
	CountryName   string     `json:"country_name"`
	CreatedAt     time.Time  `json:"created_at"`
	CreatedByName string     `json:"created_by_name,omitempty"`
	AppliedAt     *time.Time `json:"applied_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

type geoBlocksView struct {
	Available      bool            `json:"available"`
	RouterID       string          `json:"router_id,omitempty"`
	RouterName     string          `json:"router_name,omitempty"`
	Blocks         []geoBlockEntry `json:"blocks"`
	Attribution    string          `json:"attribution"`
	AttributionURL string          `json:"attribution_url"`
	Source         string          `json:"source,omitempty"`
}

type geoCountriesView struct {
	Countries      []geoCountryInfo `json:"countries"`
	Attribution    string           `json:"attribution"`
	AttributionURL string           `json:"attribution_url"`
	Source         string           `json:"source,omitempty"`
}

type geoBlockPreview struct {
	CountryCode    string   `json:"country_code"`
	CountryName    string   `json:"country_name"`
	Block          bool     `json:"block"`
	CIDRCount      int      `json:"cidr_count"`
	RulesetBytes   int      `json:"ruleset_bytes"`
	ActiveAfter    []string `json:"active_after"`
	Warnings       []string `json:"warnings"`
	RequiresAck    bool     `json:"requires_ack"`
	Attribution    string   `json:"attribution"`
	AttributionURL string   `json:"attribution_url"`
	Source         string   `json:"source,omitempty"`
}

type geoBlockResult struct {
	Detail string        `json:"detail"`
	Blocks geoBlocksView `json:"blocks"`
}

func normalizeGeoCode(raw string) (string, error) {
	cc := strings.ToUpper(strings.TrimSpace(raw))
	if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
		return "", errors.New("choose a country")
	}
	if cc == "ZZ" {
		return "", errors.New("choose a country")
	}
	if _, ok := geoCountries[cc]; !ok {
		return "", errors.New("unknown country code")
	}
	return cc, nil
}

func geoCountryName(cc string) string {
	if info, ok := geoCountries[cc]; ok && info.Name != "" {
		return info.Name
	}
	return cc
}

func sortedUniqueGeoCodes(active []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(active))
	for _, raw := range active {
		cc := strings.ToUpper(strings.TrimSpace(raw))
		if cc == "" || seen[cc] {
			continue
		}
		seen[cc] = true
		out = append(out, cc)
	}
	sort.Strings(out)
	return out
}

// geoBlockRuleset builds the nftables script that replaces the OpenManage geo table.
// An empty active list removes the table. The add-then-delete pair makes the replace
// work whether or not the table already exists.
func geoBlockRuleset(active []string) (string, int, error) {
	codes := make([]string, 0, len(active))
	seen := map[string]bool{}
	for _, raw := range active {
		cc, err := normalizeGeoCode(raw)
		if err != nil {
			return "", 0, err
		}
		if !seen[cc] {
			seen[cc] = true
			codes = append(codes, cc)
		}
	}
	sort.Strings(codes)
	var b strings.Builder
	b.WriteString("add table inet openmanage_geo\n")
	b.WriteString("delete table inet openmanage_geo\n")
	if len(codes) == 0 {
		return b.String(), 0, nil
	}
	b.WriteString("table inet openmanage_geo {\n")
	total := 0
	for _, cc := range codes {
		cidrs, err := geoCountryCIDRs(cc)
		if err != nil {
			return "", 0, err
		}
		total += len(cidrs)
		fmt.Fprintf(&b, "  set om_geo_%s {\n", cc)
		b.WriteString("    type ipv4_addr\n")
		b.WriteString("    flags interval\n")
		b.WriteString("    auto-merge\n")
		b.WriteString("    elements = {\n")
		for i, cidr := range cidrs {
			b.WriteString("      ")
			b.WriteString(cidr)
			if i < len(cidrs)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString("    }\n")
		b.WriteString("  }\n")
	}
	b.WriteString("  chain forward {\n")
	b.WriteString("    type filter hook forward priority -10; policy accept;\n")
	for _, cc := range codes {
		fmt.Fprintf(&b, "    ip daddr @om_geo_%s drop\n", cc)
	}
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String(), total, nil
}

var geoBlockRuleRe = regexp.MustCompile(`ip daddr @om_geo_([A-Z]{2}) drop`)

// parseGeoBlockChain reads the output of geoBlockReadOperation. present is false when
// the table or chain is missing. codes are the countries with a drop rule, sorted.
func parseGeoBlockChain(output string) (present bool, codes []string, err error) {
	trimmed := strings.TrimSpace(output)
	if strings.Contains(trimmed, "nft-missing") {
		return false, nil, errors.New("nft is not installed on the router")
	}
	if trimmed == "" || trimmed == "missing" {
		return false, nil, nil
	}
	present = strings.Contains(trimmed, "chain forward")
	seen := map[string]bool{}
	for _, m := range geoBlockRuleRe.FindAllStringSubmatch(trimmed, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			codes = append(codes, m[1])
		}
	}
	sort.Strings(codes)
	return present, codes, nil
}

func geoBlockTableMatches(present bool, codes, expected []string) bool {
	if len(expected) == 0 {
		return !present
	}
	if !present || len(codes) != len(expected) {
		return false
	}
	for i := range expected {
		if codes[i] != expected[i] {
			return false
		}
	}
	return true
}

func geoBlockSizeText(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d bytes", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%d KB", (n+1023)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}

func geoBlockWarnings(cc string, block bool, cidrCount, rulesetBytes int) []string {
	name := geoCountryName(cc)
	if block {
		w := []string{
			"Blocking " + name + " can break apps and websites whose CDN, VPN or shared-hosting IP addresses are in that country, even when the app itself is not from there.",
			"Existing connections to addresses in " + name + " stop working immediately.",
			"The router itself is not blocked; only traffic forwarded from your devices is filtered.",
			"IPv4 only: IPv6 destinations are not blocked in this version.",
			"Runtime only: the rules live in the router's memory and are lost on reboot. Use Re-apply after a reboot.",
			"If flow offloading is on, established connections may bypass the block until they close.",
		}
		if cidrCount > geoBlockLargeCIDRs || rulesetBytes > geoBlockLargeBytes {
			w = append(w, fmt.Sprintf("This country has %d IPv4 ranges (about %s of rules). Small routers may take longer to apply it or run low on memory.", cidrCount, geoBlockSizeText(rulesetBytes)))
		}
		return w
	}
	return []string{
		"Traffic to " + name + " will be allowed again. Existing connections were not kept and must reconnect.",
		"Runtime only: the rules live in the router's memory and are lost on reboot. Use Re-apply after a reboot.",
	}
}

func buildGeoBlockPreview(cc string, block bool, active []string) (geoBlockPreview, int, string) {
	info, ok := geoCountries[cc]
	if !ok {
		return geoBlockPreview{}, http.StatusBadRequest, "unknown country code"
	}
	activeSet := map[string]bool{}
	for _, c := range active {
		activeSet[strings.ToUpper(c)] = true
	}
	if block && activeSet[cc] {
		return geoBlockPreview{}, http.StatusConflict, info.Name + " is already blocked"
	}
	if !block && !activeSet[cc] {
		return geoBlockPreview{}, http.StatusConflict, info.Name + " is not blocked"
	}
	after := make([]string, 0, len(activeSet)+1)
	for c := range activeSet {
		if c == cc && !block {
			continue
		}
		after = append(after, c)
	}
	if block {
		after = append(after, cc)
	}
	sort.Strings(after)
	cidrs, err := geoCountryCIDRs(cc)
	if err != nil {
		return geoBlockPreview{}, http.StatusBadRequest, err.Error()
	}
	ruleset, _, err := geoBlockRuleset(after)
	if err != nil {
		return geoBlockPreview{}, http.StatusBadRequest, err.Error()
	}
	return geoBlockPreview{
		CountryCode:    cc,
		CountryName:    info.Name,
		Block:          block,
		CIDRCount:      len(cidrs),
		RulesetBytes:   len(ruleset),
		ActiveAfter:    after,
		Warnings:       geoBlockWarnings(cc, block, len(cidrs), len(ruleset)),
		RequiresAck:    block,
		Attribution:    geoBlockAttribution,
		AttributionURL: geoBlockAttributionURL,
		Source:         geoDataSource,
	}, 0, ""
}

// mainRouterDevice returns the router with the most recently read WAN port. Country
// blocking is network-wide, so there is one target and no per-device picker.
func (a *app) mainRouterDevice(ctx context.Context) (id, name string, ok bool) {
	err := a.db.QueryRow(ctx, `SELECT d.id::text, d.name FROM usage_counters u JOIN devices d ON d.id=u.device_id
		WHERE u.is_wan ORDER BY u.read_at DESC LIMIT 1`).Scan(&id, &name)
	if err != nil {
		return "", "", false
	}
	return id, name, true
}

func (a *app) loadGeoBlocks(ctx context.Context, deviceID string) ([]geoBlockEntry, error) {
	rows, err := a.db.Query(ctx, `SELECT g.country_code, g.created_at, COALESCE(u.username,''), g.applied_at, g.last_error
		FROM geo_blocks g LEFT JOIN users u ON u.id = g.created_by
		WHERE g.device_id=$1 ORDER BY g.country_code`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []geoBlockEntry{}
	for rows.Next() {
		var e geoBlockEntry
		if err := rows.Scan(&e.CountryCode, &e.CreatedAt, &e.CreatedByName, &e.AppliedAt, &e.LastError); err != nil {
			return nil, err
		}
		e.CountryName = geoCountryName(e.CountryCode)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (a *app) geoBlocksView(ctx context.Context, deviceID string) (geoBlocksView, error) {
	view := geoBlocksView{Available: true, RouterID: deviceID, Blocks: []geoBlockEntry{},
		Attribution: geoBlockAttribution, AttributionURL: geoBlockAttributionURL, Source: geoDataSource}
	if err := a.db.QueryRow(ctx, `SELECT name FROM devices WHERE id=$1`, deviceID).Scan(&view.RouterName); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return view, err
	}
	blocks, err := a.loadGeoBlocks(ctx, deviceID)
	if err != nil {
		return view, err
	}
	view.Blocks = blocks
	return view, nil
}

func (a *app) openGeoBlockSession(ctx context.Context, deviceID string) (*deviceSession, error) {
	if a.geoBlockOpenSession != nil {
		return a.geoBlockOpenSession(ctx, deviceID)
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return openDeviceSession(ctx, target, changeStepTimeout)
}

func (a *app) readGeoBlockChain(ctx context.Context, deviceID string) (bool, []string, error) {
	session, err := a.openGeoBlockSession(ctx, deviceID)
	if err != nil {
		return false, nil, errors.New("could not open a verified SSH session to the router")
	}
	defer session.Close()
	res := session.run(geoBlockReadOperation)
	if res.Status != "ok" {
		return false, nil, errors.New("could not read the router's country block rules")
	}
	return parseGeoBlockChain(res.Output)
}

// restoreGeoBlockBaseline puts the chain back to the state read before an apply. It
// returns true when the restore command succeeded.
func (a *app) restoreGeoBlockBaseline(ctx context.Context, deviceID string, present bool, codes []string) bool {
	if !present {
		codes = nil
	}
	ruleset, _, err := geoBlockRuleset(codes)
	if err != nil {
		return false
	}
	session, err := a.openGeoBlockSession(ctx, deviceID)
	if err != nil {
		return false
	}
	defer session.Close()
	return session.runWriteRaw(geoBlockApplyOperation, []byte(ruleset)).Status == "ok"
}

// applyGeoBlockRules replaces the router's geo table with the rules for active. It reads
// the current chain first, writes the new table, reads it back over a fresh connection,
// and restores the previous chain when the write or the read-back fails.
func (a *app) applyGeoBlockRules(ctx context.Context, deviceID string, active []string) (string, error) {
	expected := sortedUniqueGeoCodes(active)
	ruleset, cidrCount, err := geoBlockRuleset(expected)
	if err != nil {
		return "", err
	}
	session, err := a.openGeoBlockSession(ctx, deviceID)
	if err != nil {
		return "", errors.New("could not open a verified SSH session to the router")
	}
	baselineRes := session.run(geoBlockReadOperation)
	if baselineRes.Status != "ok" {
		session.Close()
		return "", errors.New("could not read the router's country block rules")
	}
	baselinePresent, baselineCodes, err := parseGeoBlockChain(baselineRes.Output)
	if err != nil {
		session.Close()
		return "", err
	}
	writeRes := session.runWriteRaw(geoBlockApplyOperation, []byte(ruleset))
	session.Close()
	if writeRes.Status != "ok" {
		restored := a.restoreGeoBlockBaseline(ctx, deviceID, baselinePresent, baselineCodes)
		if restored {
			return "", errors.New("the router did not accept the country block rules; the previous rules were restored")
		}
		return "", errors.New("the router did not accept the country block rules; the previous rules could not be restored")
	}
	present, codes, err := a.readGeoBlockChain(ctx, deviceID)
	if err != nil || !geoBlockTableMatches(present, codes, expected) {
		restored := a.restoreGeoBlockBaseline(ctx, deviceID, baselinePresent, baselineCodes)
		if restored {
			return "", errors.New("the router's country block rules did not match after apply; the previous rules were restored")
		}
		return "", errors.New("the router's country block rules did not match after apply; the previous rules could not be restored")
	}
	if len(expected) == 0 {
		return "country block rules removed from the router", nil
	}
	noun := "countries"
	if len(expected) == 1 {
		noun = "country"
	}
	return fmt.Sprintf("applied %d %s (%d IPv4 ranges) to the router", len(expected), noun, cidrCount), nil
}

func (a *app) saveGeoBlockChange(ctx context.Context, userID, deviceID, cc string, block bool, detail string, cidrCount int, active []string) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if block {
		_, err = tx.Exec(ctx, `INSERT INTO geo_blocks(device_id, country_code, created_by, applied_at, last_error)
			VALUES($1,$2,NULLIF($3,'')::uuid,NOW(),'')
			ON CONFLICT (device_id, country_code) DO UPDATE SET created_by=EXCLUDED.created_by, applied_at=NOW(), last_error=''`,
			deviceID, cc, userID)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM geo_blocks WHERE device_id=$1 AND country_code=$2`, deviceID, cc)
	}
	if err != nil {
		return err
	}
	action := "geo.block.apply"
	if !block {
		action = "geo.block.remove"
	}
	if err := insertAuditEvent(ctx, tx, userID, action, "device", deviceID, map[string]any{
		"country_code": cc,
		"country_name": geoCountryName(cc),
		"cidr_count":   cidrCount,
		"active":       active,
		"detail":       detail,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (a *app) saveGeoBlockReapply(ctx context.Context, userID, deviceID, detail string, active []string) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE geo_blocks SET applied_at=NOW(), last_error='' WHERE device_id=$1`, deviceID); err != nil {
		return err
	}
	if err := insertAuditEvent(ctx, tx, userID, "geo.block.reapply", "device", deviceID, map[string]any{
		"active": active,
		"detail": detail,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (a *app) recordGeoBlockError(ctx context.Context, deviceID, cc, msg string) {
	if len(msg) > 300 {
		msg = msg[:300]
	}
	_, _ = a.db.Exec(ctx, `UPDATE geo_blocks SET last_error=$3 WHERE device_id=$1 AND country_code=$2`, deviceID, cc, msg)
}

func (a *app) recordGeoBlockReapplyError(ctx context.Context, deviceID, msg string) {
	if len(msg) > 300 {
		msg = msg[:300]
	}
	_, _ = a.db.Exec(ctx, `UPDATE geo_blocks SET last_error=$2 WHERE device_id=$1`, deviceID, msg)
}

func (a *app) auditGeoBlockFailure(ctx context.Context, userID, deviceID, cc string, block bool, msg string) {
	action := "geo.block.apply_failed"
	if !block {
		action = "geo.block.remove_failed"
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if err := insertAuditEvent(ctx, tx, userID, action, "device", deviceID, map[string]any{
		"country_code": cc,
		"country_name": geoCountryName(cc),
		"error":        msg,
	}); err == nil {
		_ = tx.Commit(ctx)
	}
}

func (a *app) auditGeoBlockReapplyFailure(ctx context.Context, userID, deviceID, msg string) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if err := insertAuditEvent(ctx, tx, userID, "geo.block.reapply_failed", "device", deviceID, map[string]any{
		"error": msg,
	}); err == nil {
		_ = tx.Commit(ctx)
	}
}

// getGeoCountries serves GET /api/geo/countries. Admin only, store-free.
func (a *app) getGeoCountries(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_geo_countries") {
		return
	}
	writeJSON(w, http.StatusOK, geoCountriesView{
		Countries:      geoCountryList(),
		Attribution:    geoBlockAttribution,
		AttributionURL: geoBlockAttributionURL,
		Source:         geoDataSource,
	})
}

// getGeoBlocks serves GET /api/geo/blocks. It reads the store only.
func (a *app) getGeoBlocks(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_geo_blocks") {
		return
	}
	view := geoBlocksView{Blocks: []geoBlockEntry{}, Attribution: geoBlockAttribution, AttributionURL: geoBlockAttributionURL, Source: geoDataSource}
	deviceID, name, ok := a.mainRouterDevice(r.Context())
	if !ok {
		writeJSON(w, http.StatusOK, view)
		return
	}
	blocks, err := a.loadGeoBlocks(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the country block list")
		return
	}
	view.Available = true
	view.RouterID = deviceID
	view.RouterName = name
	view.Blocks = blocks
	writeJSON(w, http.StatusOK, view)
}

// previewGeoBlock serves POST /api/geo/blocks/preview. It reads the store and the
// embedded GeoIP database only; it does not touch the router.
func (a *app) previewGeoBlock(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_geo_block") {
		return
	}
	var req geoBlockRequest
	if err := decodeJSONBody(w, r, geoBlockBodyLimit, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid country block request")
		return
	}
	cc, err := normalizeGeoCode(req.CountryCode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	deviceID, _, ok := a.mainRouterDevice(r.Context())
	if !ok {
		writeError(w, http.StatusConflict, "no router with an Internet port has been read yet")
		return
	}
	blocks, err := a.loadGeoBlocks(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the country block list")
		return
	}
	active := make([]string, 0, len(blocks))
	for _, b := range blocks {
		active = append(active, b.CountryCode)
	}
	preview, status, msg := buildGeoBlockPreview(cc, req.Block, active)
	if msg != "" {
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

// applyGeoBlock serves POST /api/geo/blocks/apply. It previews the change, applies the
// runtime rules to the main router, reads them back, then saves the list and audits.
func (a *app) applyGeoBlock(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_geo_block") {
		return
	}
	var req geoBlockRequest
	if err := decodeJSONBody(w, r, geoBlockBodyLimit, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid country block request")
		return
	}
	cc, err := normalizeGeoCode(req.CountryCode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Block && !req.Acknowledge {
		writeError(w, http.StatusBadRequest, "acknowledge that blocking a country can break apps whose CDN IPs are in that country")
		return
	}
	deviceID, _, ok := a.mainRouterDevice(r.Context())
	if !ok {
		writeError(w, http.StatusConflict, "no router with an Internet port has been read yet")
		return
	}
	releaseOp, busyMsg, bErr := claimDirectOp(r.Context(), a.db, deviceID, "geo_block")
	if bErr != nil {
		writeError(w, http.StatusInternalServerError, "could not check device lock")
		return
	}
	if busyMsg != "" {
		writeError(w, http.StatusConflict, busyMsg)
		return
	}
	defer releaseOp()
	blocks, err := a.loadGeoBlocks(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the country block list")
		return
	}
	active := make([]string, 0, len(blocks))
	for _, b := range blocks {
		active = append(active, b.CountryCode)
	}
	preview, status, msg := buildGeoBlockPreview(cc, req.Block, active)
	if msg != "" {
		writeError(w, status, msg)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	detail, applyErr := a.applyGeoBlockRules(r.Context(), deviceID, preview.ActiveAfter)
	if applyErr != nil {
		a.recordGeoBlockError(r.Context(), deviceID, cc, applyErr.Error())
		a.auditGeoBlockFailure(r.Context(), user.ID, deviceID, cc, req.Block, applyErr.Error())
		writeError(w, http.StatusConflict, applyErr.Error())
		return
	}
	if err := a.saveGeoBlockChange(r.Context(), user.ID, deviceID, cc, req.Block, detail, preview.CIDRCount, preview.ActiveAfter); err != nil {
		restored := a.restoreGeoBlockBaseline(r.Context(), deviceID, len(active) > 0, active)
		a.auditGeoBlockFailure(r.Context(), user.ID, deviceID, cc, req.Block, "could not save the country block list")
		if restored {
			writeError(w, http.StatusInternalServerError, "could not save the country block list; the router was restored")
		} else {
			writeError(w, http.StatusInternalServerError, "could not save the country block list; the router may still have the new rules")
		}
		return
	}
	view, err := a.geoBlocksView(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the block was applied but the list could not be read")
		return
	}
	writeJSON(w, http.StatusOK, geoBlockResult{Detail: detail, Blocks: view})
}

// reapplyGeoBlocks serves POST /api/geo/blocks/reapply. It sends the stored list to the
// router again, for example after a reboot cleared the runtime rules.
func (a *app) reapplyGeoBlocks(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "reapply_geo_blocks") {
		return
	}
	deviceID, _, ok := a.mainRouterDevice(r.Context())
	if !ok {
		writeError(w, http.StatusConflict, "no router with an Internet port has been read yet")
		return
	}
	releaseOp, busyMsg, bErr := claimDirectOp(r.Context(), a.db, deviceID, "geo_block")
	if bErr != nil {
		writeError(w, http.StatusInternalServerError, "could not check device lock")
		return
	}
	if busyMsg != "" {
		writeError(w, http.StatusConflict, busyMsg)
		return
	}
	defer releaseOp()
	blocks, err := a.loadGeoBlocks(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the country block list")
		return
	}
	active := make([]string, 0, len(blocks))
	for _, b := range blocks {
		active = append(active, b.CountryCode)
	}
	user := r.Context().Value(userContextKey).(authUser)
	detail, applyErr := a.applyGeoBlockRules(r.Context(), deviceID, active)
	if applyErr != nil {
		a.recordGeoBlockReapplyError(r.Context(), deviceID, applyErr.Error())
		a.auditGeoBlockReapplyFailure(r.Context(), user.ID, deviceID, applyErr.Error())
		writeError(w, http.StatusConflict, applyErr.Error())
		return
	}
	if err := a.saveGeoBlockReapply(r.Context(), user.ID, deviceID, detail, active); err != nil {
		writeError(w, http.StatusInternalServerError, "the rules were applied but the result could not be saved")
		return
	}
	view, err := a.geoBlocksView(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the rules were applied but the list could not be read")
		return
	}
	writeJSON(w, http.StatusOK, geoBlockResult{Detail: detail, Blocks: view})
}
