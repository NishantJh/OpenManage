package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// WD4: AP-to-AP signal readings for the map's reach fit (docs/dev/design/map-walls-doors.md
// section 9). Each placed access point reports the networks it hears (its radio's neighbour
// list). A heard network whose BSSID belongs to another placed access point is one clean data
// point: both positions are known. Two typed store buckets hold the data (device-data doc
// section 8): `wifi / own BSSID` (what each radio's addresses are) and `wifi / neighbour
// reading` (what each radio heard). The reach fit reads only the store.
//
// Clients are never touched. The default read is passive: `iw scan dump` lists what the kernel
// already cached and moves no radio. An active scan is opt-in per request and runs only on a radio
// whose station list is readable and empty.

const (
	entityOwnBSSID   = "own BSSID"
	entityAPReading  = "neighbour reading"
	apReadingMaxAge  = 7 * 24 * time.Hour // older readings are not used by the fit
	apReadingsPerDev = 200
	apReadingMaxAgeS = 300 // a heard entry older than this was cached, not freshly read
	apReadMaxAPs     = 8
	apReadPerAP      = 50 * time.Second
)

// radioBusyShell sets busy=1 unless every interface on radio $w has a readable, empty
// station list. A scan leaves the channel, so a busy radio is never scanned.
const radioBusyShell = `busy=0; for j in $(iw dev 2>/dev/null | awk '$1=="Interface"{print $2}' | head -n 16); do ` +
	`[ "$(iw dev "$j" info 2>/dev/null | awk '$1=="wiphy"{print $2}')" = "$w" ] || continue; ` +
	`if s=$(iw dev "$j" station dump 2>/dev/null); then [ "$(echo "$s" | grep -c '^Station ')" = 0 ] || busy=1; else busy=1; fi; done; `

// apReadingOperation builds the one fixed read-only command. active only adds a scan on radios
// that have no associated stations; there is no way to pass anything else into the shell text.
func apReadingOperation(active bool) operation {
	// Active only: a radio is scanned when every interface on its phy has a readable, empty station
	// list, and the marker is printed only when the scan itself succeeded.
	scan := ""
	if active {
		scan = radioBusyShell +
			`if [ "$busy" = 1 ]; then echo "@@busy $i"; elif iw dev "$i" scan ap-force >/dev/null 2>&1; then echo "@@scanned $i"; else echo "@@failed $i"; continue; fi; `
	}
	name, label := "wifi_ap_readings", "Wi-Fi neighbour read"
	if active {
		name, label = "wifi_ap_readings_scan", "Wi-Fi neighbour scan"
	}
	return operation{
		Name: name, Label: label, Class: operationRead, Roles: rolesAdmin,
		Timeout: 45 * time.Second, OutputLimit: 256 * 1024, Audit: auditBestEffort,
		command: `seen=" "; for i in $(iw dev 2>/dev/null | awk '$1=="Interface"{print $2}' | head -n 16); do ` +
			`echo "@@if $i"; iw dev "$i" info 2>/dev/null | grep -E '^[[:space:]]*(addr|type|wiphy|channel) ' | head -n 8; ` +
			`w=$(iw dev "$i" info 2>/dev/null | awk '$1=="wiphy"{print $2}'); case "$seen" in *" $w "*) continue;; esac; seen="$seen$w "; ` +
			scan +
			`echo "@@dump $i"; iw dev "$i" scan dump 2>/dev/null | grep -E '^BSS |^	freq: |^	signal: |^	last seen: ' | head -n 1600; done`,
	}
}

var (
	apIfaceOK   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,16}$`)
	apMACLine   = regexp.MustCompile(`^addr ([0-9a-fA-F]{2}(?::[0-9a-fA-F]{2}){5})`)
	apChanLine  = regexp.MustCompile(`^channel [0-9]+ \(([0-9]+) MHz\)`)
	apBSSLine   = regexp.MustCompile(`^BSS ([0-9a-fA-F]{2}(?::[0-9a-fA-F]{2}){5})`)
	apFreqLine  = regexp.MustCompile(`^freq: ([0-9]+)`)
	apSigLine   = regexp.MustCompile(`^signal: (-?[0-9]+(?:\.[0-9]+)?) dBm`)
	apSeenLine  = regexp.MustCompile(`^last seen: ([0-9]+) ms ago`)
	apBandWords = map[string]string{"2g": "2g", "5g": "5g", "6g": "6g"}
)

type apOwnAddr struct {
	Iface, Addr, Band string
}

type apNeighbour struct {
	Iface, BSSID, Band string
	Signal             float64
	AgeSeconds         int
	Channel            int
}

type apReadParse struct {
	Own        []apOwnAddr
	Neighbours []apNeighbour
	Scanned    []string
	Busy       []string
	Failed     []string
}

func apBandOf(freq int) string {
	_, b := freqToChannel(freq)
	return b
}

// parseAPReadings turns the operation output into structure. Unknown lines are ignored and every
// value is range-checked, since the text comes from the device.
func parseAPReadings(output string) apReadParse {
	var p apReadParse
	section, name := "", ""
	var own *apOwnAddr
	var ownFreq int
	flushOwn := func() {
		if own != nil && own.Addr != "" {
			own.Band = apBandOf(ownFreq)
			if own.Band != "" {
				p.Own = append(p.Own, *own)
			}
		}
		own, ownFreq = nil, 0
	}
	var bss string
	var freq int
	var sig *float64
	age := 0
	flushBSS := func() {
		if bss != "" && freq > 0 && sig != nil && *sig >= -120 && *sig <= 0 {
			if ch, b := freqToChannel(freq); b != "" {
				p.Neighbours = append(p.Neighbours, apNeighbour{Iface: name, BSSID: strings.ToLower(bss), Band: b, Signal: *sig, AgeSeconds: age / 1000, Channel: ch})
			}
		}
		bss, freq, sig, age = "", 0, nil, 0
	}
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if strings.HasPrefix(line, "@@") {
			flushBSS()
			if section == "if" {
				flushOwn()
			}
			f := strings.Fields(line[2:])
			section, name = "", ""
			if len(f) < 2 || !apIfaceOK.MatchString(f[1]) {
				continue
			}
			section, name = f[0], f[1]
			switch section {
			case "if":
				own = &apOwnAddr{Iface: name}
			case "scanned":
				p.Scanned = append(p.Scanned, name)
			case "busy":
				p.Busy = append(p.Busy, name)
			case "failed":
				p.Failed = append(p.Failed, name)
			}
			continue
		}
		switch section {
		case "if":
			if m := apMACLine.FindStringSubmatch(line); m != nil && own != nil {
				own.Addr = strings.ToLower(m[1])
			} else if m := apChanLine.FindStringSubmatch(line); m != nil {
				ownFreq, _ = strconv.Atoi(m[1])
			}
		case "dump":
			if m := apBSSLine.FindStringSubmatch(line); m != nil {
				flushBSS()
				bss = m[1]
			} else if m := apFreqLine.FindStringSubmatch(line); m != nil {
				freq, _ = strconv.Atoi(m[1])
			} else if m := apSigLine.FindStringSubmatch(line); m != nil {
				if v, err := strconv.ParseFloat(m[1], 64); err == nil {
					sig = &v
				}
			} else if m := apSeenLine.FindStringSubmatch(line); m != nil {
				age, _ = strconv.Atoi(m[1])
			}
		}
	}
	flushBSS()
	if section == "if" {
		flushOwn()
	}
	return p
}

// apReadingRecords is what one read stores: the radios' own addresses and the strongest
// neighbours (capped), with no SSID text.
func apReadingRecords(p apReadParse) []deviceRecord {
	var out []deviceRecord
	for _, o := range p.Own {
		out = append(out, deviceRecord{Category: "wifi", Entity: entityOwnBSSID, Key: o.Iface,
			Fields: map[string]string{"iface": o.Iface, "bssid": o.Addr, "band": o.Band}})
	}
	ns := append([]apNeighbour(nil), p.Neighbours...)
	sort.SliceStable(ns, func(i, j int) bool { return ns[i].Signal > ns[j].Signal })
	if len(ns) > apReadingsPerDev {
		ns = ns[:apReadingsPerDev]
	}
	for _, n := range ns {
		out = append(out, deviceRecord{Category: "wifi", Entity: entityAPReading, Key: n.Iface + "/" + n.BSSID,
			Fields: map[string]string{"iface": n.Iface, "bssid": n.BSSID, "band": n.Band,
				"signal_dbm": fmt.Sprintf("%.0f", n.Signal), "age_s": strconv.Itoa(n.AgeSeconds)}})
	}
	return out
}

func (a *app) ingestAPReadings(ctx context.Context, source, deviceID string, p apReadParse) error {
	// The background neighbour check often finds a radio busy and only old entries in its cache:
	// it adds what is fresh and leaves what the map last read in place.
	background := source == ingestSourcePoll
	if background {
		p.Neighbours = slices.DeleteFunc(slices.Clone(p.Neighbours), func(n apNeighbour) bool { return n.AgeSeconds > apReadingMaxAgeS })
	}
	recs := apReadingRecords(p)
	if len(recs) == 0 {
		return nil
	}
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	return a.ingestRecords(ictx, source, deviceID, recordWrite{Records: recs, Replace: func(c, e string) bool {
		return c == "wifi" && (e == entityOwnBSSID || (e == entityAPReading && !background))
	}})
}

// apLink is one AP-to-AP data point: From heard To at DBM (both are device IDs).
type apLink struct {
	From, To string
	Band     string // "2g" or "5g"
	DBM      float64
}

// apStoredRecord is one stored row with the time it was read.
type apStoredRecord struct {
	DeviceID string
	Entity   string
	Fields   map[string]string
	ReadAt   time.Time
}

// matchAPLinks maps heard BSSIDs to placed access points through their stored own addresses.
// Pure. Readings older than maxAge, from or about a device outside `placed`, or heard from the
// device itself are dropped. A BSSID matches the access point whose address shares its BSSID
// family (hostapd derives each network's address from the radio's, see bssidFamily).
func matchAPLinks(recs []apStoredRecord, placed map[string]bool, now time.Time, maxAge time.Duration) []apLink {
	owner := map[string]string{} // band|family -> device; "" marks a family two devices share
	for _, r := range recs {
		if r.Entity != entityOwnBSSID || !placed[r.DeviceID] {
			continue
		}
		if f := bssidFamily(r.Fields["bssid"]); f != "" {
			k := apBandWords[r.Fields["band"]] + "|" + f
			if prev, seen := owner[k]; seen && prev != r.DeviceID {
				owner[k] = "" // ambiguous: never attribute a heard BSSID to a guess
			} else {
				owner[k] = r.DeviceID
			}
		}
	}
	var out []apLink
	for _, r := range recs {
		if r.Entity != entityAPReading || !placed[r.DeviceID] || now.Sub(r.ReadAt) > maxAge {
			continue
		}
		band := apBandWords[r.Fields["band"]]
		to, ok := owner[band+"|"+bssidFamily(r.Fields["bssid"])]
		dbm, err := strconv.ParseFloat(r.Fields["signal_dbm"], 64)
		age, aerr := strconv.Atoi(r.Fields["age_s"])
		if band == "" || !ok || to == "" || to == r.DeviceID || aerr != nil || age > apReadingMaxAgeS || err != nil || dbm > 0 || dbm < -120 {
			continue
		}
		out = append(out, apLink{From: r.DeviceID, To: to, Band: band, DBM: dbm})
	}
	return out
}

// loadAPLinks reads the stored readings for one band and maps them to placed access points.
func (a *app) loadAPLinks(ctx context.Context, placed map[string]bool, band string) ([]apLink, error) {
	rows, err := a.db.Query(ctx, `SELECT device_id::text, entity, fields, read_at FROM device_records
		WHERE category='wifi' AND entity IN ($1,$2) AND fields->>'band'=$3`, entityOwnBSSID, entityAPReading, band)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var recs []apStoredRecord
	for rows.Next() {
		var r apStoredRecord
		if err := rows.Scan(&r.DeviceID, &r.Entity, &r.Fields, &r.ReadAt); err != nil {
			return nil, err
		}
		recs = append(recs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return matchAPLinks(recs, placed, time.Now(), apReadingMaxAge), nil
}

type apReadResult struct {
	DeviceID string `json:"device_id"`
	Status   string `json:"status"` // ok, busy (not scanned: stations connected), failed
	Heard    int    `json:"heard"`
}

// readOneAP runs the read on one access point and stores it.
func (a *app) readOneAP(ctx context.Context, id string, active bool, source string) (apReadParse, bool) {
	cctx, cancel := context.WithTimeout(ctx, apReadPerAP)
	defer cancel()
	target, err := a.loadDeviceTarget(cctx, id)
	if err != nil {
		return apReadParse{}, false
	}
	session, err := openPooledDeviceSession(cctx, target, 20*time.Second)
	if err != nil {
		return apReadParse{}, false
	}
	defer session.Close()
	r := session.run(apReadingOperation(active))
	if r.Status != "ok" {
		return apReadParse{}, false
	}
	p := parseAPReadings(r.Output)
	if err := a.ingestAPReadings(cctx, source, id, p); err != nil {
		logStoreFail("neighbour read", id)
		return apReadParse{}, false
	}
	return p, true
}

// readAPSignals runs the read on each placed access point, one at a time so the radios never
// hear each other mid-scan.
func (a *app) readAPSignals(ctx context.Context, ids []string, active bool) []apReadResult {
	var out []apReadResult
	for _, id := range ids {
		res := apReadResult{DeviceID: id, Status: "failed"}
		if p, ok := a.readOneAP(ctx, id, active, ingestSourceManual); ok {
			res.Status, res.Heard = "ok", len(p.Neighbours)
			if len(p.Failed) > 0 && len(p.Scanned) == 0 {
				res.Status = "failed"
			} else if len(p.Busy) > 0 && len(p.Scanned) == 0 {
				res.Status = "busy"
			}
		}
		out = append(out, res)
	}
	return out
}

// floorPlanReadAPSignals answers POST /api/floor-plan/reach/readings {"scan":false}. Passive by
// default; "scan":true is the opt-in active scan, skipped on any radio with stations connected.
func (a *app) floorPlanReadAPSignals(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "add_calibration") {
		return
	}
	var in struct {
		Scan bool `json:"scan"`
	}
	if err := decodeJSONBody(w, r, clientBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "request body is not valid")
		return
	}
	layout, err := a.loadFloorLayout(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the floor plan")
		return
	}
	absent := map[string]bool{}
	rows, err := a.db.Query(r.Context(), `SELECT id::text FROM devices WHERE wifi_absent`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load devices")
			return
		}
		absent[id] = true
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	var ids []string
	for _, p := range layout.Placements {
		if absent[p.DeviceID] {
			continue
		}
		ids = append(ids, p.DeviceID)
	}
	sort.Strings(ids)
	if len(ids) > apReadMaxAPs {
		writeError(w, http.StatusConflict, "too many access points to read at once")
		return
	}
	if len(ids) < 2 {
		writeError(w, http.StatusConflict, "place at least two access points on the map first")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"scan": in.Scan, "results": a.readAPSignals(r.Context(), ids, in.Scan)})
}

// linkPoints adds one fit point per unordered pair of placed access points: both directions are
// averaged, since each heard the other's beacon.
func linkPoints(walls []reachWall, aps []reachAPInput, lt lossTable, links []apLink) []fitPoint {
	pos := map[string]reachAPInput{}
	for _, ap := range aps {
		pos[ap.ID] = ap
	}
	type key struct{ a, b string }
	sum := map[key]float64{}
	cnt := map[key]int{}
	for _, l := range links {
		if _, ok := pos[l.From]; !ok {
			continue
		}
		if _, ok := pos[l.To]; !ok {
			continue
		}
		k := key{l.From, l.To}
		if k.a > k.b {
			k = key{l.To, l.From}
		}
		sum[k] += l.DBM
		cnt[k]++
	}
	keys := make([]key, 0, len(sum))
	for k := range sum {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].a+keys[i].b < keys[j].a+keys[j].b })
	var pts []fitPoint
	for _, k := range keys {
		a, b := pos[k.a], pos[k.b]
		d := math.Max(math.Hypot(a.X-b.X, a.Y-b.Y), reachMinMetres)
		pts = append(pts, fitPoint{x: -10 * math.Log10(d), w: pathLossT(a.X, a.Y, b.X, b.Y, walls, lt), r: sum[k] / float64(cnt[k])})
	}
	return pts
}
