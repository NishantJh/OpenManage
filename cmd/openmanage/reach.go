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
	ID     string
	X      float64
	Y      float64
	RoomID string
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

// reachGrid is a regular 2D signal strength field (dBm) over the floor plan bounds,
// combining direct line-of-sight wall attenuation with single-hop diffraction through
// open doors and open wall openings.
type reachGrid struct {
	X0   float64   `json:"x0"`
	Y0   float64   `json:"y0"`
	Step float64   `json:"step"`
	Cols int       `json:"cols"`
	Rows int       `json:"rows"`
	DBM  []float64 `json:"dbm"`
}

type reachResult struct {
	Band   string             `json:"band"`   // "5" or "2.4"
	Floors map[string]float64 `json:"floors"` // strong, usable, weak
	APs    []reachAPResult    `json:"aps"`
	Grid   *reachGrid         `json:"grid,omitempty"`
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
	open bool    // true for an open door or open wall; beats a grazing jamb hit at the same distance
	dx   float64 // wall direction, to tell a shared edge from a corner
	dy   float64
}

// reachMinObliqueCos caps the slant penalty: a ray at more than about 70 degrees from the wall
// normal pays at most 1/0.35 (about 2.9 times) the table loss.
const reachMinObliqueCos = 0.35

// obliqueFactor scales a wall's table loss for a ray that crosses it at a slant: the ray goes
// through more material, so loss / max(cos a, 0.35), where a is the angle between the ray (unit
// dx, dy) and the wall normal. A perpendicular crossing keeps the table loss exactly.
func obliqueFactor(dx, dy, wx, wy float64) float64 {
	length := math.Hypot(wx, wy)
	if length < 1e-12 {
		return 1
	}
	cosA := math.Abs(dx*wy-dy*wx) / length
	if cosA >= 1-1e-9 {
		return 1
	}
	return 1 / math.Max(cosA, reachMinObliqueCos)
}

// wallCrossings lists where the line crosses a wall up to cap, merging collinear walls at the
// same distance: a shared edge is one wall, and an open door/wall wins over a grazing jamb hit.
// Each crossing's loss includes the slant penalty (obliqueFactor), so the rays, the grid and the
// fit all see the same wall loss.
func wallCrossings(ax, ay, dx, dy float64, walls []reachWall, lt lossTable, cap float64) []reachCrossing {
	var hits []reachCrossing
	for _, w := range walls {
		d, ok := rayHit(ax, ay, dx, dy, w)
		if !ok || d >= cap {
			continue
		}
		loss := lt.loss(w.Material)
		if loss > 0 {
			loss *= obliqueFactor(dx, dy, w.X2-w.X1, w.Y2-w.Y1)
		}
		openDoor := strings.HasPrefix(w.Material, "door:") && loss <= 0
		hits = append(hits, reachCrossing{d: d, loss: loss, open: openDoor, dx: w.X2 - w.X1, dy: w.Y2 - w.Y1})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].d < hits[j].d })
	merged := make([]reachCrossing, 0, len(hits))
	for _, h := range hits {
		found := false
		for i := range merged {
			if math.Abs(merged[i].d-h.d) < 1e-6 && math.Abs(merged[i].dx*h.dy-merged[i].dy*h.dx) < 1e-9 {
				if merged[i].open || h.open {
					merged[i].open = true
					merged[i].loss = 0
				} else if h.loss > merged[i].loss {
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

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// effectiveAPOrigin returns the ray/field origin for an AP. When the AP is assigned to a room
// (RoomID set) or sits strictly inside a single room, its origin is clamped slightly inside that
// room's walls so an AP mounted on a concrete/brick wall never self-attenuates into its own room.
func effectiveAPOrigin(layout floorLayout, ap reachAPInput) (float64, float64) {
	if ap.OtherFloor {
		return ap.X, ap.Y
	}
	var host *floorRoom
	if ap.RoomID != "" {
		for i := range layout.Rooms {
			if layout.Rooms[i].ID == ap.RoomID {
				host = &layout.Rooms[i]
				break
			}
		}
	}
	if host == nil {
		// If strictly inside a room (not on a shared boundary between two rooms), use that room.
		for i := range layout.Rooms {
			r := &layout.Rooms[i]
			if ap.X > r.X+reachWallEPS && ap.X < r.X+r.W-reachWallEPS &&
				ap.Y > r.Y+reachWallEPS && ap.Y < r.Y+r.H-reachWallEPS {
				host = r
				break
			}
		}
	}
	if host == nil {
		return ap.X, ap.Y
	}
	margin := math.Min(0.15, math.Min(host.W, host.H)/4)
	ox := math.Min(math.Max(ap.X, host.X+margin), host.X+host.W-margin)
	oy := math.Min(math.Max(ap.Y, host.Y+margin), host.Y+host.H-margin)
	return ox, oy
}

type openPortal struct {
	x, y float64
}

type apPortalCache struct {
	x, y  float64
	d1    float64
	loss1 float64
	ux    float64
	uy    float64
}

const (
	reachMaxPortals   = 64
	reachGridMaxCells = 2500
)

// collectOpenPortals samples representative points along every zero-loss opening (open doors
// and open walls) so Wi-Fi signals can realistically diffract around doorframes into adjacent rooms.
// Each access point keeps only its reachMaxPortals nearest ones (see nearestPortals), so the cap
// bounds compute without dropping the openings next to a given AP.
func collectOpenPortals(walls []reachWall, lt lossTable) []openPortal {
	var out []openPortal
	for _, w := range walls {
		if lt.loss(w.Material) > 0 {
			continue
		}
		length := math.Hypot(w.X2-w.X1, w.Y2-w.Y1)
		if length < 0.25 {
			continue
		}
		n := int(math.Ceil(length / 1.2))
		if n < 1 {
			n = 1
		}
		if n > 8 {
			n = 8
		}
		for i := 0; i < n; i++ {
			t := (float64(i) + 0.5) / float64(n)
			out = append(out, openPortal{
				x: w.X1 + (w.X2-w.X1)*t,
				y: w.Y1 + (w.Y2-w.Y1)*t,
			})
		}
	}
	return out
}

// nearestPortals returns up to max portals within maxDist of (ox, oy), nearest first. A global
// uniform subsample used to drop the doorway beside an AP on plans with many openings.
func nearestPortals(portals []openPortal, ox, oy, maxDist float64, max int) []openPortal {
	near := make([]openPortal, 0, len(portals))
	for _, p := range portals {
		if math.Hypot(p.x-ox, p.y-oy) <= maxDist {
			near = append(near, p)
		}
	}
	sort.SliceStable(near, func(i, j int) bool {
		return math.Hypot(near[i].x-ox, near[i].y-oy) < math.Hypot(near[j].x-ox, near[j].y-oy)
	})
	if len(near) > max {
		near = near[:max]
	}
	return near
}

// pathLossSegment computes wall loss along (ax,ay)->(bx,by), trimming tiny endpoint epsilons
// so segments starting or ending at an open portal never self-hit the doorframe.
func pathLossSegment(ax, ay, bx, by float64, walls []reachWall, lt lossTable, trimStart, trimEnd bool) float64 {
	length := math.Hypot(bx-ax, by-ay)
	if length < 1e-4 {
		return 0
	}
	dx, dy := (bx-ax)/length, (by-ay)/length
	start := 0.0
	if trimStart {
		start = math.Min(0.02, length*0.1)
	}
	end := length
	if trimEnd {
		end = math.Max(start, length-math.Min(0.02, length*0.1))
	}
	if end-start < 1e-4 {
		return 0
	}
	loss := 0.0
	for _, h := range wallCrossings(ax+dx*start, ay+dy*start, dx, dy, walls, lt, end-start) {
		loss += h.loss
	}
	return loss
}

type reachAPState struct {
	ox, oy  float64
	model   reachModel
	portals []apPortalCache
}

// reachMinKnifeLoss is the knife-edge loss of a path that passes an edge without bending.
const reachMinKnifeLoss = 5.0

// knifeEdgeLoss is the extra loss in dB when the signal bends phi radians around a door jamb or
// wall corner: 5 + 10 log10(1 + 2 phi / pi). Straight through is 5 dB, a right angle about 8 dB.
func knifeEdgeLoss(phi float64) float64 {
	return reachMinKnifeLoss + 10*math.Log10(1+2*phi/math.Pi)
}

// bendAngle is the angle in radians between two unit directions.
func bendAngle(ux, uy, vx, vy float64) float64 {
	c := ux*vx + uy*vy
	if c > 1 {
		c = 1
	} else if c < -1 {
		c = -1
	}
	return math.Acos(c)
}

func pointRSSIWithPortals(ap reachAPState, tx, ty float64, walls []reachWall, lt lossTable) float64 {
	d := math.Hypot(tx-ap.ox, ty-ap.oy)
	directLoss := pathLossT(ap.ox, ap.oy, tx, ty, walls, lt)
	best := ap.model.P0 - 10*ap.model.N*math.Log10(math.Max(d, reachMinMetres)) - ap.model.K*directLoss
	if directLoss <= 0 || len(ap.portals) == 0 {
		return best
	}
	for _, p := range ap.portals {
		d2 := math.Hypot(tx-p.x, ty-p.y)
		dTot := p.d1 + d2
		// Fast upper bound: even with zero second-leg wall loss and minimum diffraction, can it beat direct?
		upper := ap.model.P0 - 10*ap.model.N*math.Log10(math.Max(dTot, reachMinMetres)) - ap.model.K*p.loss1 - reachMinKnifeLoss
		if upper <= best {
			continue
		}
		loss2 := pathLossSegment(p.x, p.y, tx, ty, walls, lt, true, false)
		diffLoss := reachMinKnifeLoss
		if d2 > 1e-4 && p.d1 > 1e-4 {
			diffLoss = knifeEdgeLoss(bendAngle(p.ux, p.uy, (tx-p.x)/d2, (ty-p.y)/d2))
		}
		cand := ap.model.P0 - 10*ap.model.N*math.Log10(math.Max(dTot, reachMinMetres)) - ap.model.K*(p.loss1+loss2) - diffLoss
		if cand > best {
			best = cand
		}
	}
	return best
}

func buildReachGrid(layout floorLayout, walls []reachWall, lt lossTable, states []reachAPState) *reachGrid {
	if len(layout.Rooms) == 0 || len(states) == 0 {
		return nil
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, r := range layout.Rooms {
		if r.X < minX {
			minX = r.X
		}
		if r.Y < minY {
			minY = r.Y
		}
		if r.X+r.W > maxX {
			maxX = r.X + r.W
		}
		if r.Y+r.H > maxY {
			maxY = r.Y + r.H
		}
	}
	for _, st := range states {
		if st.ox < minX {
			minX = st.ox
		}
		if st.oy < minY {
			minY = st.oy
		}
		if st.ox > maxX {
			maxX = st.ox
		}
		if st.oy > maxY {
			maxY = st.oy
		}
	}
	pad := 0.5
	x0, y0 := minX-pad, minY-pad
	w, h := (maxX-minX)+pad*2, (maxY-minY)+pad*2
	maxDim := math.Max(w, h)
	// Smallest step (multiple of 5 cm, at least 0.4 m) that keeps the grid inside the cell budget,
	// so a big plan gets a coarser field instead of none (the UI then lost every doorway).
	step := math.Max(0.4, math.Ceil((maxDim/48)*20)/20)
	var cols, rows int
	for {
		cols = int(math.Ceil(w/step)) + 1
		rows = int(math.Ceil(h/step)) + 1
		if cols*rows <= reachGridMaxCells || step > 5 {
			break
		}
		step += 0.05
	}
	if cols < 2 || rows < 2 || cols*rows > reachGridMaxCells {
		return nil
	}
	dbm := make([]float64, cols*rows)
	for iy := 0; iy < rows; iy++ {
		y := y0 + float64(iy)*step
		rowOff := iy * cols
		for ix := 0; ix < cols; ix++ {
			x := x0 + float64(ix)*step
			best := -120.0
			for _, st := range states {
				// Exact free-space upper bound: wall and diffraction losses are non-negative,
				// so a distant AP that cannot beat best in free space can be skipped without ray checks.
				d := math.Hypot(x-st.ox, y-st.oy)
				if st.model.P0-10*st.model.N*math.Log10(math.Max(d, reachMinMetres)) <= best {
					continue
				}
				v := pointRSSIWithPortals(st, x, y, walls, lt)
				if v > best {
					best = v
				}
			}
			dbm[rowOff+ix] = math.Round(best*10) / 10
		}
	}
	return &reachGrid{
		X0:   round2(x0),
		Y0:   round2(y0),
		Step: round2(step),
		Cols: cols,
		Rows: rows,
		DBM:  dbm,
	}
}

// estimateReachLinks is the pure core: floor layout, placed access points and readings in, rays + 2D grid out.
func estimateReachLinks(layout floorLayout, aps []reachAPInput, band int, samples []roomSample, links []apLink) reachResult {
	bandName, p0Base := "5", reachP0Five
	if band == 24 {
		bandName, p0Base = "2.4", reachP0TwoFour
	}
	walls := reachRoomWalls(layout)
	lt := lossTable{band: band, over: layout.LossOverrides}
	// The ray cap is the model's own maximum, not the plan extent. Capping at the plan made a
	// small plan report the same distance for Strong, Good and Weak (the summary looked stuck).
	cap := reachMaxMetres
	out := reachResult{
		Band:   bandName,
		Floors: map[string]float64{"strong": coverageGoodDBM, "usable": coverageFairDBM, "weak": coverageWeakDBM},
		APs:    []reachAPResult{},
		Note:   "Estimate, not a measurement",
	}
	base := reachModel{P0: p0Base, N: reachPathLossN, K: 1}
	// Fit, nudge and AP-to-AP links all measure from the same RF origin as the field itself: a
	// wall-mounted AP sits just inside its own room. Measuring from the raw on-wall point skipped
	// its mounting wall for the room behind it, so readings looked like "no wall, weak signal" and
	// pushed the fitted exponent up, which dimmed open areas too.
	var sameFloor []reachAPInput
	for _, ap := range aps {
		if !ap.OtherFloor {
			eff := ap
			eff.X, eff.Y = effectiveAPOrigin(layout, ap)
			sameFloor = append(sameFloor, eff)
		}
	}
	fitted, info := fitReachLinks(layout, walls, sameFloor, lt, base, samples, links)
	out.Fit = info
	portals := collectOpenPortals(walls, lt)
	states := make([]reachAPState, 0, len(aps))
	for _, ap := range aps {
		m := fitted
		used := 0
		if ap.OtherFloor {
			m.P0 -= ap.SlabLoss
		} else if info.Level == fitTypical || info.Level == fitP0 {
			// Too few readings for a shared fit: tune this access point's own P0 as before.
			eff := ap
			eff.X, eff.Y = effectiveAPOrigin(layout, ap)
			m.P0, used = reachNudge(layout, walls, eff, lt, p0Base, samples)
		} else {
			used = countAPReadings(ap, samples)
		}
		ox, oy := effectiveAPOrigin(layout, ap)
		res := reachAPResult{DeviceID: ap.ID, P0Used: math.Round(m.P0*10) / 10, AdjustedBy: used, Rays: map[string][]float64{}, OtherFloor: ap.OtherFloor, Floor: ap.Floor, X: ap.X, Y: ap.Y}
		for name, floor := range out.Floors {
			rays := make([]float64, reachRayCount)
			for k := 0; k < reachRayCount; k++ {
				angle := 2 * math.Pi * float64(k) / reachRayCount
				rays[k] = round2(reachDistance(ox, oy, angle, walls, lt, m, floor, cap))
			}
			res.Rays[name] = rays
		}
		out.APs = append(out.APs, res)

		cachedPortals := make([]apPortalCache, 0, reachMaxPortals)
		for _, p := range nearestPortals(portals, ox, oy, 20, reachMaxPortals) {
			d1 := math.Hypot(p.x-ox, p.y-oy)
			l1 := pathLossSegment(ox, oy, p.x, p.y, walls, lt, false, true)
			ux, uy := 0.0, 0.0
			if d1 > 1e-4 {
				ux, uy = (p.x-ox)/d1, (p.y-oy)/d1
			}
			cachedPortals = append(cachedPortals, apPortalCache{x: p.x, y: p.y, d1: d1, loss1: l1, ux: ux, uy: uy})
		}
		states = append(states, reachAPState{ox: ox, oy: oy, model: m, portals: cachedPortals})
	}
	out.Grid = buildReachGrid(layout, walls, lt, states)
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
			aps = append(aps, reachAPInput{ID: p.DeviceID, X: p.X, Y: p.Y, RoomID: p.RoomID})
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
