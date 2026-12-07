package main

import (
	"math"
	"net/http"
	"sort"
	"strings"
)

// UX10c: where each access point's signal reaches, estimated from the wall types on the floor
// plan. Pure geometry over stored data: no device is contacted and nothing is stored.
// Signal model: RSSI(d) = P0 - 10 n log10(d) - sum(wall loss on the straight line). The result is
// 72 rays per access point and band, each ending where the signal falls to one of the three band
// floors the room verdicts already use.

const (
	reachRayCount   = 72
	reachMaxMetres  = 40.0
	reachMinMetres  = 0.5
	reachPathLossN  = 2.2
	reachP0Five     = -40.0 // dBm at 1 m, 5 GHz
	reachP0TwoFour  = -35.0 // dBm at 1 m, 2.4 GHz
	reachNudgeClamp = 8.0
)

type reachAPInput struct {
	ID string
	X  float64
	Y  float64
	// OtherFloor marks an access point on the floor above or below. Its signal starts lower by
	// SlabLoss dB (the floor between) and room readings never tune it. WD6.
	OtherFloor bool
	SlabLoss   float64
	Floor      string
}

type reachAPResult struct {
	DeviceID   string               `json:"device_id"`
	P0Used     float64              `json:"p0_used"`
	AdjustedBy int                  `json:"adjusted_by"`
	Rays       map[string][]float64 `json:"rays"`
	OtherFloor bool                 `json:"other_floor,omitempty"`
	Floor      string               `json:"floor,omitempty"`
	X          float64              `json:"x"`
	Y          float64              `json:"y"`
}

type reachResult struct {
	Band   string             `json:"band"`   // "5" or "2.4"
	Floors map[string]float64 `json:"floors"` // strong, usable, weak
	APs    []reachAPResult    `json:"aps"`
	Note   string             `json:"note"`
	Fit    reachFitInfo       `json:"fit"`
}

// reachModel is the signal model for one band: RSSI(d) = P0 - 10 n log10(d) - K * (wall loss).
type reachModel struct {
	P0, N, K float64
}

// lossTable gives the loss of one wall or door material for a band, with the plan's expert
// overrides (clamped 0-40 dB) applied.
type lossTable struct {
	band int
	over map[string]lossOverride
}

func (lt lossTable) loss(material string) float64 {
	if strings.HasPrefix(material, "door:") {
		parts := strings.SplitN(strings.TrimPrefix(material, "door:"), ":", 2)
		if len(parts) == 2 {
			if parts[1] == "open" {
				return 0
			}
			if o, ok := lt.over["door:"+parts[0]]; ok {
				return o.forBand(lt.band)
			}
		}
		return wallLoss(material, lt.band)
	}
	if o, ok := lt.over[material]; ok {
		return o.forBand(lt.band)
	}
	return wallLoss(material, lt.band)
}

// wallLoss is the typical loss in dB of one wall or door of that material for the band (24 = 2.4 GHz).
func wallLoss(material string, band int) float64 {
	if strings.HasPrefix(material, "door:") {
		parts := strings.SplitN(strings.TrimPrefix(material, "door:"), ":", 2)
		if len(parts) == 2 {
			if loss, ok := doorLoss(parts[0], parts[1], band); ok {
				return loss
			}
		}
		return 0
	}
	for _, m := range wallMaterials {
		if m.Name == material {
			if band == 24 {
				return m.Loss24
			}
			return m.Loss5
		}
	}
	return 0
}

type reachWall struct {
	X1, Y1, X2, Y2 float64
	Material       string
}

const reachWallEPS = 0.01

type wallSpan struct {
	lo, hi float64
}

func wallRank(name string) int {
	for i, m := range wallMaterials {
		if m.Name == name {
			return i
		}
	}
	return 2 // drywall
}

func strongerWallMaterial(a, b string) string {
	if wallRank(a) >= wallRank(b) {
		return a
	}
	return b
}

func overlapWallSpan(a1, a2, b1, b2 float64) (float64, float64, bool) {
	lo := math.Max(a1, b1)
	hi := math.Min(a2, b2)
	if hi-lo <= reachWallEPS {
		return 0, 0, false
	}
	return lo, hi, true
}

func subtractWallSpan(spans []wallSpan, lo, hi float64) []wallSpan {
	out := make([]wallSpan, 0, len(spans))
	for _, s := range spans {
		if hi <= s.lo+reachWallEPS || lo >= s.hi-reachWallEPS {
			out = append(out, s)
			continue
		}
		if lo-s.lo > reachWallEPS {
			out = append(out, wallSpan{s.lo, lo})
		}
		if s.hi-hi > reachWallEPS {
			out = append(out, wallSpan{hi, s.hi})
		}
	}
	return out
}

type sharedEdgeMatch struct {
	sideA, sideB   string
	x1, y1, x2, y2 float64
	lo, hi         float64
}

// sharedRoomEdge finds the touching segment between two rooms on the same floor using the same
// 1 cm edge tolerance as the UI's sharedWall helper.
func sharedRoomEdge(a, b floorRoom) (sharedEdgeMatch, bool) {
	near := func(u, v float64) bool { return math.Abs(u-v) <= reachWallEPS }
	if near(a.X+a.W, b.X) {
		if lo, hi, ok := overlapWallSpan(a.Y, a.Y+a.H, b.Y, b.Y+b.H); ok {
			x := a.X + a.W
			return sharedEdgeMatch{"e", "w", x, lo, x, hi, lo, hi}, true
		}
	}
	if near(b.X+b.W, a.X) {
		if lo, hi, ok := overlapWallSpan(a.Y, a.Y+a.H, b.Y, b.Y+b.H); ok {
			return sharedEdgeMatch{"w", "e", a.X, lo, a.X, hi, lo, hi}, true
		}
	}
	if near(a.Y+a.H, b.Y) {
		if lo, hi, ok := overlapWallSpan(a.X, a.X+a.W, b.X, b.X+b.W); ok {
			y := a.Y + a.H
			return sharedEdgeMatch{"s", "n", lo, y, hi, y, lo, hi}, true
		}
	}
	if near(b.Y+b.H, a.Y) {
		if lo, hi, ok := overlapWallSpan(a.X, a.X+a.W, b.X, b.X+b.W); ok {
			return sharedEdgeMatch{"n", "s", lo, a.Y, hi, a.Y, lo, hi}, true
		}
	}
	return sharedEdgeMatch{}, false
}

type worldDoor struct {
	horiz  bool
	coord  float64
	lo, hi float64
	mat    string
}

func worldDoors(l floorLayout) []worldDoor {
	if len(l.Doors) == 0 {
		return nil
	}
	byID := make(map[string]floorRoom, len(l.Rooms))
	for _, r := range l.Rooms {
		byID[r.ID] = r
	}
	var out []worldDoor
	for _, d := range l.Doors {
		r, ok := byID[d.Room]
		if !ok {
			continue
		}
		dm, ds := d.resolved()
		mat := "door:" + dm + ":" + ds
		switch d.Side {
		case "n":
			out = append(out, worldDoor{true, r.Y, r.X + d.At, r.X + d.At + d.Width, mat})
		case "s":
			out = append(out, worldDoor{true, r.Y + r.H, r.X + d.At, r.X + d.At + d.Width, mat})
		case "w":
			out = append(out, worldDoor{false, r.X, r.Y + d.At, r.Y + d.At + d.Width, mat})
		case "e":
			out = append(out, worldDoor{false, r.X + r.W, r.Y + d.At, r.Y + d.At + d.Width, mat})
		}
	}
	return out
}

// appendWallWithDoors splits one straight wall segment against any doors lying on that same line
// (including doors on either side of a shared edge) so a ray through a door sees the door's loss.
func appendWallWithDoors(out []reachWall, horiz bool, coord, segLo, segHi float64, wallMat string, doors []worldDoor) []reachWall {
	if segHi-segLo <= reachWallEPS {
		return out
	}
	rem := []wallSpan{{segLo, segHi}}
	for _, d := range doors {
		if d.horiz != horiz || math.Abs(d.coord-coord) > reachWallEPS {
			continue
		}
		lo := math.Max(segLo, d.lo)
		hi := math.Min(segHi, d.hi)
		if hi-lo <= reachWallEPS {
			continue
		}
		rem = subtractWallSpan(rem, lo, hi)
		if horiz {
			out = append(out, reachWall{lo, coord, hi, coord, d.mat})
		} else {
			out = append(out, reachWall{coord, lo, coord, hi, d.mat})
		}
	}
	for _, sp := range rem {
		if horiz {
			out = append(out, reachWall{sp.lo, coord, sp.hi, coord, wallMat})
		} else {
			out = append(out, reachWall{coord, sp.lo, coord, sp.hi, wallMat})
		}
	}
	return out
}

// reachRoomWalls lists every wall segment once: a shared edge between two touching rooms on the
// same floor is emitted once with the stronger material, partial contacts split cleanly, and any
// door span overrides the wall material along that opening.
func reachRoomWalls(l floorLayout) []reachWall {
	sideIdx := func(side string) int {
		switch side {
		case "n":
			return 0
		case "e":
			return 1
		case "s":
			return 2
		default:
			return 3
		}
	}
	sideNames := [4]string{"n", "e", "s", "w"}
	rem := make([][4][]wallSpan, len(l.Rooms))
	for i, r := range l.Rooms {
		rem[i][0] = []wallSpan{{r.X, r.X + r.W}}
		rem[i][1] = []wallSpan{{r.Y, r.Y + r.H}}
		rem[i][2] = []wallSpan{{r.X, r.X + r.W}}
		rem[i][3] = []wallSpan{{r.Y, r.Y + r.H}}
	}
	doors := worldDoors(l)
	var out []reachWall
	for i := range l.Rooms {
		for j := i + 1; j < len(l.Rooms); j++ {
			if l.floorOf(l.Rooms[i].Floor) != l.floorOf(l.Rooms[j].Floor) {
				continue
			}
			m, ok := sharedRoomEdge(l.Rooms[i], l.Rooms[j])
			if !ok {
				continue
			}
			ia, ib := sideIdx(m.sideA), sideIdx(m.sideB)
			rem[i][ia] = subtractWallSpan(rem[i][ia], m.lo, m.hi)
			rem[j][ib] = subtractWallSpan(rem[j][ib], m.lo, m.hi)
			// Parts of one grouped (e.g. L-shaped) room join openly: no wall line, no attenuation.
			if l.Rooms[i].Group != "" && l.Rooms[i].Group == l.Rooms[j].Group {
				continue
			}
			mat := strongerWallMaterial(l.Rooms[i].Walls.material(m.sideA), l.Rooms[j].Walls.material(m.sideB))
			horiz := m.sideA == "n" || m.sideA == "s"
			coord := m.y1
			if !horiz {
				coord = m.x1
			}
			out = appendWallWithDoors(out, horiz, coord, m.lo, m.hi, mat, doors)
		}
	}
	for i, r := range l.Rooms {
		for sIdx, side := range sideNames {
			mat := r.Walls.material(side)
			horiz := side == "n" || side == "s"
			coord := r.Y
			switch side {
			case "e":
				coord = r.X + r.W
			case "s":
				coord = r.Y + r.H
			case "w":
				coord = r.X
			}
			for _, sp := range rem[i][sIdx] {
				out = appendWallWithDoors(out, horiz, coord, sp.lo, sp.hi, mat, doors)
			}
		}
	}
	for _, w := range l.Walls {
		if math.Abs(w.Y1-w.Y2) <= reachWallEPS {
			lo, hi := math.Min(w.X1, w.X2), math.Max(w.X1, w.X2)
			out = appendWallWithDoors(out, true, (w.Y1+w.Y2)/2, lo, hi, w.Material, doors)
		} else if math.Abs(w.X1-w.X2) <= reachWallEPS {
			lo, hi := math.Min(w.Y1, w.Y2), math.Max(w.Y1, w.Y2)
			out = appendWallWithDoors(out, false, (w.X1+w.X2)/2, lo, hi, w.Material, doors)
		} else {
			out = append(out, reachWall{w.X1, w.Y1, w.X2, w.Y2, w.Material})
		}
	}
	return out
}

// rayHit returns the distance at which a ray from (ax, ay) with unit direction (dx, dy) meets
// the wall. Parallel collinear overlap ahead of the origin counts once, at the near end
// (ignoring a wall the origin itself sits on).
func rayHit(ax, ay, dx, dy float64, w reachWall) (float64, bool) {
	sx, sy := w.X2-w.X1, w.Y2-w.Y1
	qx, qy := w.X1-ax, w.Y1-ay
	den := dx*sy - dy*sx
	if math.Abs(den) < 1e-12 {
		if math.Abs(qx*dy-qy*dx) > 1e-6 {
			return 0, false
		}
		t1 := qx*dx + qy*dy
		t2 := (w.X2-ax)*dx + (w.Y2-ay)*dy
		if t1 > t2 {
			t1, t2 = t2, t1
		}
		if t2 <= 0 || t1 <= reachWallEPS {
			return 0, false
		}
		return t1, true
	}
	t := (qx*sy - qy*sx) / den
	u := (qx*dy - qy*dx) / den
	if t <= 1e-6 || u < -1e-9 || u > 1+1e-9 {
		return 0, false
	}
	return t, true
}

type reachCrossing struct {
	d    float64
	loss float64
	dx   float64 // wall direction, to tell a shared edge from a corner
	dy   float64
}

// wallCrossings lists where the line crosses a wall up to cap, merging collinear walls at the
// same distance: a shared edge is one wall, and the stronger material wins.
func wallCrossings(ax, ay, dx, dy float64, walls []reachWall, lt lossTable, cap float64) []reachCrossing {
	var hits []reachCrossing
	for _, w := range walls {
		d, ok := rayHit(ax, ay, dx, dy, w)
		if !ok || d >= cap {
			continue
		}
		hits = append(hits, reachCrossing{d: d, loss: lt.loss(w.Material), dx: w.X2 - w.X1, dy: w.Y2 - w.Y1})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].d < hits[j].d })
	merged := make([]reachCrossing, 0, len(hits))
	for _, h := range hits {
		found := false
		for i := range merged {
			if math.Abs(merged[i].d-h.d) < 1e-6 && math.Abs(merged[i].dx*h.dy-merged[i].dy*h.dx) < 1e-9 {
				if h.loss > merged[i].loss {
					merged[i].loss = h.loss
				}
				found = true
				break
			}
		}
		if !found {
			merged = append(merged, h)
		}
	}
	return merged
}

// reachRoot finds where the signal falls to the floor inside one wall-free stretch, or reports
// that it does not fall that far here.
func reachRoot(m reachModel, loss, floor, d0, d1 float64) (float64, bool) {
	if d0 < reachMinMetres {
		d0 = reachMinMetres
	}
	if d1 <= d0 {
		return 0, false
	}
	d := math.Pow(10, (m.P0-m.K*loss-floor)/(10*m.N))
	if d >= d1 {
		return 0, false
	}
	if d <= d0 {
		return d0, true
	}
	return d, true
}

func reachDistance(ax, ay, angle float64, walls []reachWall, lt lossTable, m reachModel, floor, cap float64) float64 {
	dx, dy := math.Cos(angle), math.Sin(angle)
	hits := wallCrossings(ax, ay, dx, dy, walls, lt, cap)
	loss, prev, i := 0.0, 0.0, 0
	for i < len(hits) {
		d := hits[i].d
		if dist, ok := reachRoot(m, loss, floor, prev, d); ok {
			return dist
		}
		for i < len(hits) && math.Abs(hits[i].d-d) < 1e-6 {
			loss += hits[i].loss
			i++
		}
		prev = d
	}
	if dist, ok := reachRoot(m, loss, floor, prev, cap); ok {
		return dist
	}
	return cap
}

func pathLossT(ax, ay, bx, by float64, walls []reachWall, lt lossTable) float64 {
	length := math.Hypot(bx-ax, by-ay)
	if length < 1e-9 {
		return 0
	}
	dx, dy := (bx-ax)/length, (by-ay)/length
	loss := 0.0
	for _, h := range wallCrossings(ax, ay, dx, dy, walls, lt, length) {
		loss += h.loss
	}
	return loss
}

func medianFloat(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	mid := len(s) / 2
	if len(s)%2 == 0 {
		return (s[mid-1] + s[mid]) / 2
	}
	return s[mid]
}

// reachNudge compares the model with the stored calibration readings and moves P0 by the median
// difference, clamped to ±8 dB. It returns the number of readings used.
func reachNudge(l floorLayout, walls []reachWall, ap reachAPInput, lt lossTable, p0 float64, samples []roomSample) (float64, int) {
	byRoom := map[string][]float64{}
	used := 0
	for _, s := range samples {
		if dbm, ok := s.Signals[ap.ID]; ok {
			byRoom[s.RoomID] = append(byRoom[s.RoomID], dbm)
			used++
		}
	}
	var deltas []float64
	for _, room := range l.Rooms {
		readings := byRoom[room.ID]
		if len(readings) == 0 {
			continue
		}
		cx, cy := room.X+room.W/2, room.Y+room.H/2
		d := math.Hypot(cx-ap.X, cy-ap.Y)
		estimate := p0 - 10*reachPathLossN*math.Log10(math.Max(d, reachMinMetres)) - pathLossT(ap.X, ap.Y, cx, cy, walls, lt)
		deltas = append(deltas, medianFloat(readings)-estimate)
	}
	if len(deltas) == 0 {
		return p0, 0
	}
	delta := math.Max(-reachNudgeClamp, math.Min(reachNudgeClamp, medianFloat(deltas)))
	return p0 + delta, used
}

// planExtent is the largest x or y any room or placement reaches, in metres.
func planExtent(l floorLayout) float64 {
	ext := 0.0
	for _, r := range l.Rooms {
		ext = math.Max(ext, math.Max(r.X+r.W, r.Y+r.H))
	}
	for _, p := range l.Placements {
		ext = math.Max(ext, math.Max(p.X, p.Y))
	}
	return ext
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// estimateReachLinks is the pure core: floor layout, placed access points and readings in, rays out.
func estimateReachLinks(layout floorLayout, aps []reachAPInput, band int, samples []roomSample, links []apLink) reachResult {
	bandName, p0Base := "5", reachP0Five
	if band == 24 {
		bandName, p0Base = "2.4", reachP0TwoFour
	}
	walls := reachRoomWalls(layout)
	lt := lossTable{band: band, over: layout.LossOverrides}
	cap := math.Min(reachMaxMetres, math.Max(planExtent(layout), 1))
	out := reachResult{
		Band:   bandName,
		Floors: map[string]float64{"strong": coverageGoodDBM, "usable": coverageFairDBM, "weak": coverageWeakDBM},
		APs:    []reachAPResult{},
		Note:   "Estimate, not a measurement",
	}
	base := reachModel{P0: p0Base, N: reachPathLossN, K: 1}
	var sameFloor []reachAPInput
	for _, ap := range aps {
		if !ap.OtherFloor {
			sameFloor = append(sameFloor, ap)
		}
	}
	fitted, info := fitReachLinks(layout, walls, sameFloor, lt, base, samples, links)
	out.Fit = info
	for _, ap := range aps {
		m := fitted
		used := 0
		if ap.OtherFloor {
			m.P0 -= ap.SlabLoss
		} else if info.Level == fitTypical || info.Level == fitP0 {
			// Too few readings for a shared fit: tune this access point's own P0 as before.
			m.P0, used = reachNudge(layout, walls, ap, lt, p0Base, samples)
		} else {
			used = countAPReadings(ap, samples)
		}
		res := reachAPResult{DeviceID: ap.ID, P0Used: math.Round(m.P0*10) / 10, AdjustedBy: used, Rays: map[string][]float64{}, OtherFloor: ap.OtherFloor, Floor: ap.Floor, X: ap.X, Y: ap.Y}
		for name, floor := range out.Floors {
			rays := make([]float64, reachRayCount)
			for k := 0; k < reachRayCount; k++ {
				angle := 2 * math.Pi * float64(k) / reachRayCount
				rays[k] = round2(reachDistance(ap.X, ap.Y, angle, walls, lt, m, floor, cap))
			}
			res.Rays[name] = rays
		}
		out.APs = append(out.APs, res)
	}
	return out
}

// floorPlanReach answers GET /api/floor-plan/reach?band=5|2.4. Read-only, same permission as the
// coverage route; it reads the store and never contacts a device.
func (a *app) floorPlanReach(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "wifi_coverage") {
		return
	}
	band := 5
	switch r.URL.Query().Get("band") {
	case "", "5", "5ghz":
	case "2.4", "2.4ghz", "24":
		band = 24
	default:
		writeError(w, http.StatusBadRequest, "band must be 5 or 2.4")
		return
	}
	layout, err := a.loadFloorLayout(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the floor plan")
		return
	}
	// Access points on the floor above or below only show when cross_floor=1 (WD6).
	full := layout
	floorID := r.URL.Query().Get("floor")
	if layout, err = layout.onFloor(floorID); err != nil {
		writeError(w, http.StatusBadRequest, "unknown floor")
		return
	}
	samples, err := a.loadRoomSamples(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load calibration samples")
		return
	}
	bandRecord := "5g"
	if band == 24 {
		bandRecord = "2g"
	}
	withBand := map[string]bool{}
	rows, err := a.db.Query(r.Context(), `SELECT DISTINCT r.device_id::text
		FROM device_records r
		JOIN devices d ON d.id = r.device_id
		WHERE r.category='wifi'
		  AND r.entity='radio'
		  AND r.fields->>'band'=$1
		  AND NOT d.wifi_absent
		  AND COALESCE(r.fields->>'disabled', '0') NOT IN ('1', 'true')`, bandRecord)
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
		withBand[id] = true
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	aps := make([]reachAPInput, 0, len(layout.Placements))
	for _, p := range layout.Placements {
		if withBand[p.DeviceID] {
			aps = append(aps, reachAPInput{ID: p.DeviceID, X: p.X, Y: p.Y})
		}
	}
	if r.URL.Query().Get("cross_floor") == "1" {
		aps = append(aps, otherFloorAPs(full, floorID, band, withBand)...)
	}
	placed := map[string]bool{}
	for _, ap := range aps {
		if !ap.OtherFloor {
			placed[ap.ID] = true
		}
	}
	links, err := a.loadAPLinks(r.Context(), placed, bandRecord)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load access point readings")
		return
	}
	writeJSON(w, http.StatusOK, estimateReachLinks(layout, aps, band, samples, links))
}

// otherFloorAPs lists the access points on the storeys directly above and below the shown floor,
// each with the loss of the slab between (the lower floor's slab). Horizontal distance only.
func otherFloorAPs(full floorLayout, floorID string, band int, withBand map[string]bool) []reachAPInput {
	if floorID == "" {
		floorID = full.firstFloorID()
	}
	idx := -1
	for i, f := range full.Floors {
		if f.ID == floorID {
			idx = i
		}
	}
	if idx < 0 {
		return nil
	}
	var out []reachAPInput
	for _, j := range []int{idx - 1, idx + 1} {
		if j < 0 || j >= len(full.Floors) {
			continue
		}
		lower := full.Floors[idx]
		if j < idx {
			lower = full.Floors[j]
		}
		for _, p := range full.Placements {
			if full.floorOf(p.Floor) == full.Floors[j].ID && withBand[p.DeviceID] {
				out = append(out, reachAPInput{ID: p.DeviceID, X: p.X, Y: p.Y, OtherFloor: true, SlabLoss: slabLoss(lower.Slab, band), Floor: full.Floors[j].ID})
			}
		}
	}
	return out
}
