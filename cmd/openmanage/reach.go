package main

import (
	"math"
	"net/http"
	"sort"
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
}

type reachAPResult struct {
	DeviceID   string               `json:"device_id"`
	P0Used     float64              `json:"p0_used"`
	AdjustedBy int                  `json:"adjusted_by"`
	Rays       map[string][]float64 `json:"rays"`
}

type reachResult struct {
	Band   string             `json:"band"`   // "5" or "2.4"
	Floors map[string]float64 `json:"floors"` // strong, usable, weak
	APs    []reachAPResult    `json:"aps"`
	Note   string             `json:"note"`
}

// wallLoss is the typical loss in dB of one wall of that material for the band (24 = 2.4 GHz).
func wallLoss(material string, band int) float64 {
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

// reachRoomWalls lists the four sides of every room with the material of that side. A shared
// edge is listed by both rooms; wallCrossings counts it once with the stronger material.
func reachRoomWalls(l floorLayout) []reachWall {
	var out []reachWall
	for _, r := range l.Rooms {
		out = append(out,
			reachWall{r.X, r.Y, r.X + r.W, r.Y, r.Walls.material("n")},
			reachWall{r.X + r.W, r.Y, r.X + r.W, r.Y + r.H, r.Walls.material("e")},
			reachWall{r.X, r.Y + r.H, r.X + r.W, r.Y + r.H, r.Walls.material("s")},
			reachWall{r.X, r.Y, r.X, r.Y + r.H, r.Walls.material("w")},
		)
	}
	return out
}

// rayHit returns the distance at which a ray from (ax, ay) with unit direction (dx, dy) meets
// the wall. Parallel collinear overlap counts once, at the near end of the overlap.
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
		if t2 <= 0 {
			return 0, false
		}
		return math.Max(t1, 1e-6), true
	}
	t := (qx*sy - qy*sx) / den
	u := (qx*dy - qy*dx) / den
	if t <= 0 || u < -1e-9 || u > 1+1e-9 {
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
func wallCrossings(ax, ay, dx, dy float64, walls []reachWall, band int, cap float64) []reachCrossing {
	var hits []reachCrossing
	for _, w := range walls {
		d, ok := rayHit(ax, ay, dx, dy, w)
		if !ok || d >= cap {
			continue
		}
		hits = append(hits, reachCrossing{d: d, loss: wallLoss(w.Material, band), dx: w.X2 - w.X1, dy: w.Y2 - w.Y1})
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
func reachRoot(p0, loss, floor, d0, d1 float64) (float64, bool) {
	if d0 < reachMinMetres {
		d0 = reachMinMetres
	}
	if d1 <= d0 {
		return 0, false
	}
	d := math.Pow(10, (p0-loss-floor)/(10*reachPathLossN))
	if d >= d1 {
		return 0, false
	}
	if d <= d0 {
		return d0, true
	}
	return d, true
}

func reachDistance(ax, ay, angle float64, walls []reachWall, band int, p0, floor, cap float64) float64 {
	dx, dy := math.Cos(angle), math.Sin(angle)
	hits := wallCrossings(ax, ay, dx, dy, walls, band, cap)
	loss, prev, i := 0.0, 0.0, 0
	for i < len(hits) {
		d := hits[i].d
		if dist, ok := reachRoot(p0, loss, floor, prev, d); ok {
			return dist
		}
		for i < len(hits) && math.Abs(hits[i].d-d) < 1e-6 {
			loss += hits[i].loss
			i++
		}
		prev = d
	}
	if dist, ok := reachRoot(p0, loss, floor, prev, cap); ok {
		return dist
	}
	return cap
}

// pathLoss sums the wall losses on the straight line between two points.
func pathLoss(ax, ay, bx, by float64, walls []reachWall, band int) float64 {
	length := math.Hypot(bx-ax, by-ay)
	if length < 1e-9 {
		return 0
	}
	dx, dy := (bx-ax)/length, (by-ay)/length
	loss := 0.0
	for _, h := range wallCrossings(ax, ay, dx, dy, walls, band, length) {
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
func reachNudge(l floorLayout, walls []reachWall, ap reachAPInput, band int, p0 float64, samples []roomSample) (float64, int) {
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
		estimate := p0 - 10*reachPathLossN*math.Log10(math.Max(d, reachMinMetres)) - pathLoss(ap.X, ap.Y, cx, cy, walls, band)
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

// estimateReach is the pure core: floor layout plus placed access points in, rays out.
func estimateReach(layout floorLayout, aps []reachAPInput, band int, samples []roomSample) reachResult {
	bandName, p0Base := "5", reachP0Five
	if band == 24 {
		bandName, p0Base = "2.4", reachP0TwoFour
	}
	walls := reachRoomWalls(layout)
	cap := math.Min(reachMaxMetres, math.Max(planExtent(layout), 1))
	out := reachResult{
		Band:   bandName,
		Floors: map[string]float64{"strong": coverageGoodDBM, "usable": coverageFairDBM, "weak": coverageWeakDBM},
		APs:    []reachAPResult{},
		Note:   "Estimate, not a measurement",
	}
	for _, ap := range aps {
		p0, used := reachNudge(layout, walls, ap, band, p0Base, samples)
		res := reachAPResult{DeviceID: ap.ID, P0Used: math.Round(p0*10) / 10, AdjustedBy: used, Rays: map[string][]float64{}}
		for name, floor := range out.Floors {
			rays := make([]float64, reachRayCount)
			for k := 0; k < reachRayCount; k++ {
				angle := 2 * math.Pi * float64(k) / reachRayCount
				rays[k] = round2(reachDistance(ap.X, ap.Y, angle, walls, band, p0, floor, cap))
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
	// An access point only reaches its own floor in this round; there is no cross-floor loss.
	if layout, err = layout.onFloor(r.URL.Query().Get("floor")); err != nil {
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
	rows, err := a.db.Query(r.Context(), `SELECT DISTINCT device_id::text FROM device_records
		WHERE category='wifi' AND entity='radio' AND fields->>'band'=$1`, bandRecord)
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
	writeJSON(w, http.StatusOK, estimateReach(layout, aps, band, samples))
}
