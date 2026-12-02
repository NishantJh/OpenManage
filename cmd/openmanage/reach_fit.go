package main

import (
	"math"
)

// WD3: fit the reach model to what the building shows. Each data point is one access point and
// one room with calibration readings: distance d, the table wall loss W on the straight line,
// and the median measured signal r. Model: r = P0 - 10 n log10(d) - K W.
// Fitted by bounded least squares; only as many parameters as the data supports.

const (
	fitTypical = "typical" // no readings: typical values
	fitP0      = "p0"      // 1-2 readings: only P0 moves (per access point)
	fitP0N     = "p0_n"    // 3-5 readings: P0 and n
	fitFull    = "full"    // 6+ readings with and without walls: P0, n and K

	fitNMin = 1.8
	fitNMax = 3.5
	fitKMin = 0.5
	fitKMax = 2.0
)

type reachFitInfo struct {
	Level  string  `json:"level"`
	Points int     `json:"points"`
	RMSE   float64 `json:"rmse_db"`
	P0     float64 `json:"p0"`
	N      float64 `json:"n"`
	K      float64 `json:"k"`
}

type fitPoint struct {
	x float64 // -10 log10(d)
	w float64 // table wall loss on the path
	r float64 // measured dBm
}

// countAPReadings is how many room readings exist for one access point.
func countAPReadings(ap reachAPInput, samples []roomSample) int {
	n := 0
	for _, s := range samples {
		if _, ok := s.Signals[ap.ID]; ok {
			n++
		}
	}
	return n
}

// fitPoints builds one point per (access point, room with readings).
func fitPoints(l floorLayout, walls []reachWall, aps []reachAPInput, lt lossTable, samples []roomSample) []fitPoint {
	var pts []fitPoint
	for _, ap := range aps {
		byRoom := map[string][]float64{}
		for _, s := range samples {
			if dbm, ok := s.Signals[ap.ID]; ok {
				byRoom[s.RoomID] = append(byRoom[s.RoomID], dbm)
			}
		}
		for _, room := range l.Rooms {
			readings := byRoom[room.ID]
			if len(readings) == 0 {
				continue
			}
			cx, cy := room.X+room.W/2, room.Y+room.H/2
			d := math.Max(math.Hypot(cx-ap.X, cy-ap.Y), reachMinMetres)
			pts = append(pts, fitPoint{x: -10 * math.Log10(d), w: pathLossT(ap.X, ap.Y, cx, cy, walls, lt), r: medianFloat(readings)})
		}
	}
	return pts
}

// solveLS solves the least squares problem y = sum(c_j * col_j) over the given columns
// (0 = constant 1, 1 = x, 2 = -w) with the other parameters held at fixed values.
func solveLS(pts []fitPoint, free []int, fixed [3]float64) ([3]float64, bool) {
	col := func(j int, p fitPoint) float64 {
		switch j {
		case 0:
			return 1
		case 1:
			return p.x
		}
		return -p.w
	}
	m := len(free)
	var a [3][3]float64
	var b [3]float64
	for _, p := range pts {
		y := p.r
		for j := 0; j < 3; j++ {
			isFree := false
			for _, f := range free {
				if f == j {
					isFree = true
				}
			}
			if !isFree {
				y -= fixed[j] * col(j, p)
			}
		}
		for i := 0; i < m; i++ {
			ci := col(free[i], p)
			b[i] += ci * y
			for j := 0; j < m; j++ {
				a[i][j] += ci * col(free[j], p)
			}
		}
	}
	// Gaussian elimination with partial pivoting.
	for i := 0; i < m; i++ {
		piv := i
		for r := i + 1; r < m; r++ {
			if math.Abs(a[r][i]) > math.Abs(a[piv][i]) {
				piv = r
			}
		}
		if math.Abs(a[piv][i]) < 1e-9 {
			return fixed, false
		}
		a[i], a[piv] = a[piv], a[i]
		b[i], b[piv] = b[piv], b[i]
		for r := i + 1; r < m; r++ {
			f := a[r][i] / a[i][i]
			for c := i; c < m; c++ {
				a[r][c] -= f * a[i][c]
			}
			b[r] -= f * b[i]
		}
	}
	var sol [3]float64
	for i := m - 1; i >= 0; i-- {
		v := b[i]
		for c := i + 1; c < m; c++ {
			v -= a[i][c] * sol[c]
		}
		sol[i] = v / a[i][i]
	}
	out := fixed
	for i, f := range free {
		out[f] = sol[i]
	}
	return out, true
}

// boundedFit runs least squares on the chosen parameters and pins any that leave their range at
// the nearest bound, then solves the rest again.
func boundedFit(pts []fitPoint, free []int, start, lo, hi [3]float64) ([3]float64, bool) {
	cur := start
	free = append([]int(nil), free...)
	for iter := 0; iter < 4; iter++ {
		sol, ok := solveLS(pts, free, cur)
		if !ok {
			return start, false
		}
		cur = sol
		var still []int
		clamped := false
		for _, f := range free {
			switch {
			case cur[f] < lo[f]:
				cur[f], clamped = lo[f], true
			case cur[f] > hi[f]:
				cur[f], clamped = hi[f], true
			default:
				still = append(still, f)
			}
		}
		if !clamped {
			return cur, true
		}
		free = still
		if len(free) == 0 {
			return cur, true
		}
	}
	return cur, true
}

// fitReach picks the model for a band from the readings. Fewer than 3 points leave the typical
// values (the caller tunes P0 per access point from 1-2 readings).
func fitReach(l floorLayout, walls []reachWall, aps []reachAPInput, lt lossTable, base reachModel, samples []roomSample) (reachModel, reachFitInfo) {
	return fitReachLinks(l, walls, aps, lt, base, samples, nil)
}

// fitReachLinks is fitReach plus AP-to-AP readings (WD4): each pair of placed access points that
// hear each other is one more point, with known positions and wall loss.
func fitReachLinks(l floorLayout, walls []reachWall, aps []reachAPInput, lt lossTable, base reachModel, samples []roomSample, links []apLink) (reachModel, reachFitInfo) {
	info := reachFitInfo{Level: fitTypical, P0: base.P0, N: base.N, K: base.K}
	pts := fitPoints(l, walls, aps, lt, samples)
	pts = append(pts, linkPoints(walls, aps, lt, links)...)
	info.Points = len(pts)
	if len(pts) == 0 {
		return base, info
	}
	if len(pts) < 3 {
		info.Level = fitP0
		return base, info
	}
	withWalls, without := 0, 0
	for _, p := range pts {
		if p.w > 0 {
			withWalls++
		} else {
			without++
		}
	}
	start := [3]float64{base.P0, base.N, base.K}
	lo := [3]float64{base.P0 - reachNudgeClamp, fitNMin, fitKMin}
	hi := [3]float64{base.P0 + reachNudgeClamp, fitNMax, fitKMax}
	free, level := []int{0, 1}, fitP0N
	if len(pts) >= 6 && withWalls >= 2 && without >= 2 {
		free, level = []int{0, 1, 2}, fitFull
	}
	sol, ok := boundedFit(pts, free, start, lo, hi)
	if !ok && level == fitFull {
		sol, ok = boundedFit(pts, []int{0, 1}, start, lo, hi)
		level = fitP0N
	}
	if !ok {
		sol, ok = boundedFit(pts, []int{0}, start, lo, hi)
		level = fitP0
	}
	if !ok {
		return base, info
	}
	m := reachModel{P0: sol[0], N: sol[1], K: sol[2]}
	var sq float64
	for _, p := range pts {
		e := p.r - (m.P0 + m.N*p.x - m.K*p.w)
		sq += e * e
	}
	info.Level = level
	info.P0, info.N, info.K = math.Round(m.P0*10)/10, math.Round(m.N*100)/100, math.Round(m.K*100)/100
	info.RMSE = math.Round(math.Sqrt(sq/float64(len(pts)))*10) / 10
	if level == fitP0 {
		// Only the constant moved: the caller keeps per-access-point tuning.
		return base, info
	}
	return m, info
}
