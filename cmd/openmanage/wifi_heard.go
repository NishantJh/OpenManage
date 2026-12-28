package main

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Access points listen for each other (docs/dev/design/wifi.md "Neighbour check"). A radio that
// reports "up" can still have nothing on the air; a neighbour hearing its beacons is independent
// proof. Only radios with nobody on them scan. "Not heard" counts only against a neighbour that
// used to hear the access point. This warns and never repairs.

const (
	entityHeardBy  = "heard by"
	wifiListenKind = "wifi_listen_off"

	heardUsualTimes = 3              // reads before a neighbour counts
	heardUsualSpan  = 20 * time.Hour // and over at least this long
	heardMisses     = 2              // misses in a row before it is a warning
	heardDropDB     = 15             // weaker than usual by this much
	heardFresh      = 48 * time.Hour // older checks say nothing
	heardForget     = 7 * 24 * time.Hour
	heardScanAge    = 60 // seconds: older scan entries were not heard now
	heardListeners  = 3  // neighbours asked by one health check

	heardOK       = "ok"
	heardNone     = "none"     // no neighbour is known to hear it
	heardLearning = "learning" // heard, but not long enough to know the normal picture
	heardUnknown  = "unknown"  // nobody could listen lately
	heardMissing  = "not_heard"
	heardWeaker   = "weaker"
)

// heardPair is what one neighbour knows about one band of one access point.
type heardPair struct {
	Listener, Band            string
	Heard, Misses, Weak       int
	Typical, Last             float64
	Channel                   int
	First, LastHeard, Checked time.Time
}

// listenResult is one successful listen: heard or not.
type listenResult struct {
	Heard   bool
	DBM     float64
	Channel int
}

func updateHeard(p heardPair, r listenResult, now time.Time) heardPair {
	p.Checked = now
	if !p.LastHeard.IsZero() && now.Sub(p.LastHeard) > heardForget {
		p = heardPair{Listener: p.Listener, Band: p.Band, Checked: now} // moved or removed
	}
	if !r.Heard {
		if p.Heard > 0 {
			p.Misses++
		}
		return p
	}
	weak := p.Heard >= heardUsualTimes && p.Typical-r.DBM >= heardDropDB
	switch {
	case p.Heard == 0:
		p.First, p.Typical = now, r.DBM
	case !weak:
		p.Typical = 0.8*p.Typical + 0.2*r.DBM
	}
	if weak {
		p.Weak++
	} else {
		p.Weak = 0
	}
	p.Heard++
	p.Misses, p.Last, p.LastHeard, p.Channel = 0, r.DBM, now, r.Channel
	return p
}

type heardVerdict struct {
	State     string
	Listeners []string // the neighbours behind the state
	At        time.Time
}

// judgeHeard looks at all neighbours of one band. One that still hears it normally is enough.
func judgeHeard(pairs []heardPair, now time.Time) heardVerdict {
	var ok, missing, weak []heardPair
	usual, young := false, false
	for _, p := range pairs {
		if p.Heard == 0 {
			continue
		}
		if p.Heard < heardUsualTimes || p.LastHeard.Sub(p.First) < heardUsualSpan {
			young = true
			continue
		}
		usual = true
		if now.Sub(p.Checked) > heardFresh {
			continue
		}
		switch {
		case p.Misses >= heardMisses:
			missing = append(missing, p)
		case p.Misses == 0 && p.Weak >= heardMisses:
			weak = append(weak, p)
		default:
			ok = append(ok, p)
		}
	}
	verdict := func(state string, ps []heardPair) heardVerdict {
		v := heardVerdict{State: state}
		for _, p := range ps {
			v.Listeners = append(v.Listeners, p.Listener)
			if p.Checked.After(v.At) {
				v.At = p.Checked
			}
		}
		return v
	}
	switch {
	case len(ok) > 0:
		return verdict(heardOK, ok)
	case len(weak) > 0:
		return verdict(heardWeaker, weak)
	case len(missing) > 0:
		return verdict(heardMissing, missing)
	case usual:
		return heardVerdict{State: heardUnknown}
	case young:
		return heardVerdict{State: heardLearning}
	}
	return heardVerdict{State: heardNone}
}

func heardToFields(p heardPair) map[string]string {
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	num := func(f float64) string { return strconv.FormatFloat(f, 'f', 0, 64) }
	return map[string]string{
		"listener": p.Listener, "band": p.Band, "heard": strconv.Itoa(p.Heard),
		"misses": strconv.Itoa(p.Misses), "weak": strconv.Itoa(p.Weak),
		"typical_dbm": num(p.Typical), "last_dbm": num(p.Last), "channel": strconv.Itoa(p.Channel),
		"first": stamp(p.First), "last_heard": stamp(p.LastHeard), "checked": stamp(p.Checked),
	}
}

func heardFromFields(f map[string]string) heardPair {
	n := func(k string) int { v, _ := strconv.Atoi(f[k]); return v }
	num := func(k string) float64 { v, _ := strconv.ParseFloat(f[k], 64); return v }
	at := func(k string) time.Time { t, _ := time.Parse(time.RFC3339, f[k]); return t }
	return heardPair{Listener: f["listener"], Band: f["band"], Heard: n("heard"), Misses: n("misses"), Weak: n("weak"),
		Typical: num("typical_dbm"), Last: num("last_dbm"), Channel: n("channel"),
		First: at("first"), LastHeard: at("last_heard"), Checked: at("checked")}
}

// upBands are the bands on which a device says it is broadcasting, with the set channel
// (0 for automatic).
func upBands(cfg uciConfig, onAir string) map[string]int {
	on := strings.Split(onAir, "\n")
	out := map[string]int{}
	for _, r := range guestRadios(cfg) {
		up := slices.ContainsFunc(uciSections(cfg, "wireless", "wifi-iface"), func(s string) bool {
			return cfg["wireless."+s+".device"] == r.Radio && slices.Contains(on, s)
		})
		if up {
			out[r.Band], _ = strconv.Atoi(cfg["wireless."+r.Radio+".channel"])
		}
	}
	return out
}

// listenedBands are the bands one read really listened on: the scan ran and heard something.
func listenedBands(p apReadParse) map[string]bool {
	scanned := map[string]bool{}
	for _, o := range p.Own {
		if slices.Contains(p.Scanned, o.Iface) {
			scanned[o.Band] = true
		}
	}
	out := map[string]bool{}
	for _, n := range p.Neighbours {
		if scanned[n.Band] && n.AgeSeconds <= heardScanAge {
			out[n.Band] = true
		}
	}
	return out
}

// heardIn finds an access point's addresses among one read's fresh entries.
func heardIn(p apReadParse, band string, families map[string]bool) listenResult {
	var r listenResult
	for _, n := range p.Neighbours {
		if n.Band == band && n.AgeSeconds <= heardScanAge && families[bssidFamily(n.BSSID)] && (!r.Heard || n.Signal > r.DBM) {
			r = listenResult{Heard: true, DBM: n.Signal, Channel: n.Channel}
		}
	}
	return r
}

type listenAP struct{ ID, Name string }

// wifiAPs are the access points that can listen or be listened for now.
func (a *app) wifiAPs(ctx context.Context) ([]listenAP, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices
		WHERE status IN ('online','degraded') AND NOT wifi_absent ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []listenAP
	for rows.Next() {
		var d listenAP
		if err := rows.Scan(&d.ID, &d.Name); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type heardRecords struct {
	families map[string]map[string]bool // band -> own address families
	pairs    map[string]heardPair       // listener|band
	onAir    string
	onAirAt  time.Time
}

func (a *app) loadHeard(ctx context.Context, deviceID string) (heardRecords, error) {
	out := heardRecords{families: map[string]map[string]bool{}, pairs: map[string]heardPair{}}
	rows, err := a.db.Query(ctx, `SELECT entity, key, fields, read_at FROM device_records
		WHERE device_id=$1 AND category='wifi' AND entity IN ($2,$3,$4)`, deviceID, entityHeardBy, entityOwnBSSID, entityOnAir)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var entity, key string
		var f map[string]string
		var at time.Time
		if err := rows.Scan(&entity, &key, &f, &at); err != nil {
			return out, err
		}
		switch entity {
		case entityHeardBy:
			out.pairs[key] = heardFromFields(f)
		case entityOwnBSSID:
			if fam := bssidFamily(f["bssid"]); fam != "" {
				if out.families[f["band"]] == nil {
					out.families[f["band"]] = map[string]bool{}
				}
				out.families[f["band"]][fam] = true
			}
		case entityOnAir:
			out.onAir, out.onAirAt = f["sections"], at
		}
	}
	return out, rows.Err()
}

// listenForNeighbours has the listeners scan their idle radios and records which of the
// targets each one heard.
func (a *app) listenForNeighbours(ctx context.Context, listeners, targets []string) {
	reads := map[string]apReadParse{}
	for _, id := range listeners {
		if ctx.Err() != nil {
			return
		}
		release, busy, err := claimDirectOp(ctx, a.db, id, wifiListenLock)
		if err != nil || busy != "" {
			continue // flashing or applying: leave it alone
		}
		lctx, cancel := context.WithTimeout(ctx, listenPerAP) // one stuck radio must not use up the rest
		if p, ok := a.readOneAP(lctx, id, true, ingestSourcePoll); ok {
			reads[id] = p
		}
		cancel()
		release()
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	a.recordHeard(sctx, reads, targets, time.Now())
}

// recordHeard updates what each listener knows about each target from one round of reads.
func (a *app) recordHeard(ctx context.Context, reads map[string]apReadParse, targets []string, now time.Time) {
	for _, target := range targets {
		cfg, _, found, err := a.latestSnapshotConfig(ctx, target)
		if err != nil || !found {
			continue
		}
		have, err := a.loadHeard(ctx, target)
		if err != nil || now.Sub(have.onAirAt) > onAirMaxAge {
			continue // what it claims is unknown
		}
		changed := false
		for band := range upBands(cfg, have.onAir) {
			if len(have.families[band]) == 0 {
				continue // its addresses are not known yet
			}
			for listener, p := range reads {
				if listener == target || !listenedBands(p)[band] {
					continue
				}
				key := listener + "|" + band
				pair, known := have.pairs[key]
				if !known {
					pair = heardPair{Listener: listener, Band: band}
				}
				pair = updateHeard(pair, heardIn(p, band, have.families[band]), now)
				if pair.Heard == 0 {
					delete(have.pairs, key) // out of range: nothing to remember
				} else {
					have.pairs[key] = pair
				}
				changed = true
			}
		}
		if !changed {
			continue
		}
		var recs []deviceRecord
		for key, p := range have.pairs {
			recs = append(recs, deviceRecord{Category: "wifi", Entity: entityHeardBy, Key: key, Fields: heardToFields(p)})
		}
		if err := a.ingestRecords(ctx, ingestSourcePoll, target, recordWrite{Records: recs, Replace: func(c, e string) bool {
			return c == "wifi" && e == entityHeardBy
		}}); err != nil {
			logStoreFail("neighbour check", target)
		}
	}
	a.invalidateNetworkState()
}

func bandPairs(pairs map[string]heardPair, band string) []heardPair {
	var out []heardPair
	for _, p := range pairs {
		if p.Band == band {
			out = append(out, p)
		}
	}
	return out
}

func (a *app) wifiListenOn(ctx context.Context) bool {
	var off bool
	err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_facts WHERE kind=$1)`, wifiListenKind).Scan(&off)
	return err == nil && !off
}

// wifiHeardRow is the health check's "do the neighbours hear it". It asks up to heardListeners
// neighbours to listen now. ok is false when there is nothing to judge.
func (a *app) wifiHeardRow(ctx context.Context, deviceID string) (operationResult, bool) {
	row := operationResult{Name: "wifi_heard", Label: "Heard by other access points", Status: "ok"}
	aps, err := a.wifiAPs(ctx)
	if err != nil || len(aps) < 2 || !a.wifiListenOn(ctx) {
		return row, false
	}
	cfg, _, found, err := a.latestSnapshotConfig(ctx, deviceID)
	have, herr := a.loadHeard(ctx, deviceID)
	if err != nil || herr != nil || !found {
		return row, false
	}
	bands := upBands(cfg, have.onAir)
	if len(bands) == 0 {
		return row, false
	}
	names := map[string]string{}
	var others []string
	for _, d := range aps {
		names[d.ID] = d.Name
		if d.ID != deviceID {
			others = append(others, d.ID)
		}
	}
	// Those that heard it before go first.
	heard := map[string]int{}
	for _, p := range have.pairs {
		heard[p.Listener] += p.Heard
	}
	slices.SortStableFunc(others, func(x, y string) int { return heard[y] - heard[x] })
	lctx, cancel := context.WithTimeout(ctx, apReadPerAP)
	defer cancel()
	if len(have.families) == 0 {
		a.readOneAP(lctx, deviceID, false, ingestSourcePoll) // its own addresses
	}
	started := time.Now().Add(-time.Second) // stored times have whole seconds
	a.listenForNeighbours(lctx, others[:min(len(others), heardListeners)], []string{deviceID})
	sctx, scancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer scancel()
	if have, err = a.loadHeard(sctx, deviceID); err != nil {
		return row, false
	}
	var lines []string
	sorted := make([]string, 0, len(bands))
	for band := range bands {
		sorted = append(sorted, band)
	}
	slices.Sort(sorted)
	for _, band := range sorted {
		v := judgeHeard(bandPairs(have.pairs, band), time.Now())
		var who []string
		for _, id := range v.Listeners {
			if n := names[id]; n != "" {
				who = append(who, n)
			}
		}
		slices.Sort(who)
		text := bandLabel(band) + ": "
		switch v.State {
		case heardOK:
			text += "heard by " + strings.Join(who, ", ") + heardAge(v.At, started) + "."
		case heardMissing:
			row.Status = "error"
			text += "no longer heard by " + strings.Join(who, ", ") + "."
		case heardWeaker:
			row.Status = "error"
			text += "much weaker than usual at " + strings.Join(who, ", ") + "."
		case heardLearning:
			text += "still learning what is normal."
		case heardUnknown:
			text += "unknown, no neighbour had an idle radio to listen."
		default:
			text += "unknown, no neighbour is known to hear it."
		}
		if set := bands[band]; set > 0 {
			for _, p := range bandPairs(have.pairs, band) {
				if p.Misses == 0 && p.Channel > 0 && p.Channel != set && time.Since(p.LastHeard) < time.Hour {
					text += " On channel " + strconv.Itoa(p.Channel) + ", set to " + strconv.Itoa(set) + "."
					break
				}
			}
		}
		lines = append(lines, text)
	}
	row.Duration = time.Since(started.Add(time.Second)).Milliseconds()
	if row.Status == "error" {
		row.Error = strings.Join(lines, " ")
	} else {
		row.Output = strings.Join(lines, " ")
	}
	return row, true
}

// heardAge says an answer is old when no neighbour could listen during this check.
func heardAge(at, started time.Time) string {
	if !at.Before(started) {
		return ""
	}
	age := time.Since(at)
	switch {
	case age < time.Minute:
		return " just before (could not listen now)"
	case age < time.Hour:
		return " " + strconv.Itoa(int(age.Minutes())) + " min ago (could not listen now)"
	}
	return " " + strconv.Itoa(int(age.Hours())) + " h ago (could not listen now)"
}

// attentionNotHeardItems warns when neighbours that used to hear an access point no longer do.
func (a *app) attentionNotHeardItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	aps, err := a.wifiAPs(ctx)
	if err != nil || len(aps) < 2 || !a.wifiListenOn(ctx) {
		return nil, err
	}
	names := map[string]string{}
	for _, d := range aps {
		names[d.ID] = d.Name
	}
	var out []attentionItem
	for _, d := range aps {
		have, err := a.loadHeard(ctx, d.ID)
		if err != nil {
			return nil, err
		}
		if len(have.pairs) == 0 || now.Sub(have.onAirAt) > onAirMaxAge {
			continue
		}
		cfg, _, found, err := a.latestSnapshotConfig(ctx, d.ID)
		if err != nil || !found {
			continue
		}
		for band := range upBands(cfg, have.onAir) {
			v := judgeHeard(bandPairs(have.pairs, band), now)
			if v.State != heardMissing && v.State != heardWeaker {
				continue
			}
			var who []string
			for _, id := range v.Listeners {
				if n := names[id]; n != "" {
					who = append(who, n)
				}
			}
			slices.Sort(who)
			item := attentionItem{
				Key: v.State + ":" + d.ID + "|" + band, Severity: "warning", Source: "devices",
				Title:    "Neighbours no longer hear " + bandLabel(band) + " Wi-Fi of " + d.Name,
				Detail:   strings.Join(who, ", ") + " used to hear it. It says it is on, so check its antennas, channel and place, or restart it.",
				Devices:  []attentionDevice{{ID: d.ID, Name: d.Name}},
				Evidence: attentionEvidence{To: attentionTime(v.At)},
				Action:   attentionAction{Kind: "navigate", Path: "/devices/" + d.ID, Label: "Open device"},
				Since:    v.At, Dismissible: true,
			}
			if v.State == heardWeaker {
				item.Severity = "note"
				item.Title = bandLabel(band) + " Wi-Fi of " + d.Name + " is much weaker than usual"
				item.Detail = "Seen from " + strings.Join(who, ", ") + ". Check whether it was moved or covered."
			}
			out = append(out, item)
		}
	}
	return out, nil
}

// wifiListenDue picks who listens now: every access point in the quiet hours, otherwise only
// the neighbours with a first miss to confirm.
func (a *app) wifiListenDue(ctx context.Context, aps []listenAP, now time.Time) []string {
	start := 3
	var router, tz string
	_ = a.db.QueryRow(ctx, `SELECT COALESCE((SELECT window_tz FROM wifi_auto_channel_settings WHERE id=TRUE),'')`).Scan(&tz)
	if ids, err := a.internetHealthRouters(ctx); err == nil && len(ids) > 0 {
		router = ids[0]
	}
	// Learned hours come from traffic, so they are right without a time zone.
	hour := now.In(zoneOrUTC(tz)).Hour()
	if l := a.learnQuiet(ctx, router, "UTC"); router != "" && l.OK {
		start, hour = l.Hour, now.UTC().Hour()
	}
	quiet := (hour-start+24)%24 < sqmNightWindowHours
	var out []string
	suspects := map[string]bool{}
	for _, d := range aps {
		if quiet {
			out = append(out, d.ID)
			continue
		}
		have, err := a.loadHeard(ctx, d.ID)
		if err != nil {
			continue
		}
		for _, p := range have.pairs {
			if p.Misses == 1 || p.Weak == 1 {
				suspects[p.Listener] = true
			}
		}
	}
	for _, d := range aps {
		if suspects[d.ID] {
			out = append(out, d.ID)
		}
	}
	return out
}

const (
	wifiListenEvery = time.Hour
	listenPerAP     = 15 * time.Second
	// healthListenLimit is the extra time a health check gives neighbours to listen.
	healthListenLimit = 45 * time.Second
	wifiListenLock    = "wifi_listen"
)

func (a *app) wifiListenLoop(ctx context.Context) {
	t := time.NewTicker(wifiListenEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			aps, err := a.wifiAPs(ctx)
			if err != nil || len(aps) < 2 || !a.wifiListenOn(ctx) {
				continue
			}
			due := a.wifiListenDue(ctx, aps, now)
			if len(due) == 0 {
				continue
			}
			var targets []string
			for _, d := range aps {
				targets = append(targets, d.ID)
			}
			lctx, cancel := context.WithTimeout(ctx, wifiListenEvery/2)
			a.listenForNeighbours(lctx, due, targets)
			cancel()
			log.Printf("Wi-Fi neighbour check: %d access points listened", len(due))
		}
	}
}

func (a *app) getWifiListenSettings(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_wifi_repair") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"automatic": a.wifiListenOn(r.Context())})
}

func (a *app) putWifiListenSettings(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_wifi_repair") {
		return
	}
	var in struct {
		Automatic *bool `json:"automatic"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || in.Automatic == nil {
		writeError(w, http.StatusBadRequest, "invalid neighbour check setting")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err == nil {
		defer tx.Rollback(r.Context())
		err = setUserFact(r.Context(), tx, wifiListenKind, "all", user.ID, *in.Automatic)
	}
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "wifi_listen.settings", "settings", "wifi_listen", map[string]any{"automatic": *in.Automatic})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the neighbour check setting")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"automatic": *in.Automatic})
}
