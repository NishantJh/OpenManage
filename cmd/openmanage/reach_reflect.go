package main

import (
	"math"
	"math/cmplx"
	"strings"
)

// Wall reflections for the reach grid. Rays leave each access point, and at every wall they split
// into a part that goes through (the wall's table loss) and a part that bounces off (a specular
// reflection), up to reachMaxBounces bounces. A grid cell takes a bounced path only when it beats
// the direct and diffracted ones, so bounces never lift a cell above open-air signal at the
// same distance.

const (
	reachMaxBounces = 2
	// reachRayBudget is shared by the access points, so a large plan stays fast.
	reachRayBudget = 14400
	reachRaysMin   = 720
	reachRaysMax   = 1440
	// reachTraceFloor ends a ray once it is below the weakest band the map draws.
	reachTraceFloor = coverageWeakDBM - 3
)

// wallElectrical holds the ITU-R P.2040-3 Table 3 values (1-40 GHz): real permittivity a, and
// conductivity c*f^d S/m with f in GHz. Coated glass has a metal film, so it reflects as metal.
var wallElectrical = map[string]struct{ a, c, d float64 }{
	"glass":        {6.31, 0.0036, 1.3394},
	"drywall":      {2.73, 0.0085, 0.9395},
	"wood":         {1.99, 0.0047, 1.0718},
	"solid_wood":   {1.99, 0.0047, 1.0718},
	"brick":        {3.91, 0.0238, 0.16},
	"concrete":     {5.24, 0.0462, 0.7822},
	"coated_glass": {1, 1e7, 0},
	"metal":        {1, 1e7, 0},
}

// wallPermittivity is the complex relative permittivity of a wall or closed door for the band,
// or 0 when it does not reflect (open wall, open door, unknown material).
func wallPermittivity(material string, band int) complex128 {
	if strings.HasPrefix(material, "door:") {
		name, state, ok := strings.Cut(strings.TrimPrefix(material, "door:"), ":")
		if !ok || state == "open" {
			return 0
		}
		material = name
	}
	m, ok := wallElectrical[material]
	if !ok {
		return 0
	}
	ghz := 5.5
	if band == 24 {
		ghz = 2.44
	}
	return complex(m.a, -17.98*m.c*math.Pow(ghz, m.d)/ghz)
}

// reflectionLoss is the dB lost by one bounce: the Fresnel reflection of a flat surface, mean of
// both polarisations, at incidence cosine cosI (1 is head on, 0 is grazing).
func reflectionLoss(eta complex128, cosI float64) float64 {
	c := complex(cosI, 0)
	root := cmplx.Sqrt(eta - complex(1-cosI*cosI, 0))
	te := cmplx.Abs((c - root) / (c + root))
	tm := cmplx.Abs((eta*c - root) / (eta*c + root))
	return -10 * math.Log10(math.Max((te*te+tm*tm)/2, 1e-6))
}

type reachTracer struct {
	g       *reachGrid
	pw      []preparedWall
	model   reachModel
	bounces int
}

// trace follows one ray from (x, y) that has already travelled d metres and lost loss dB.
func (t *reachTracer) trace(x, y, dx, dy, d, loss float64, bounced int) {
	limit := math.Min(reachMaxMetres, math.Pow(10, (t.model.P0-loss-reachTraceFloor)/(10*t.model.N))) - d
	if limit <= 0 {
		return
	}
	at, hit := limit, -1
	for i := range t.pw {
		w := &t.pw[i]
		s, ok := rayHitPrepared(x, y, dx, dy, *w)
		if !ok || s > at+1e-6 {
			continue
		}
		// Walls met at one point (a jamb or a corner): an opening wins, else the heavier wall.
		if hit >= 0 && s > at-1e-6 {
			if old := &t.pw[hit]; old.open || (!w.open && w.loss <= old.loss) {
				continue
			}
		}
		at, hit = s, i
	}
	if bounced > 0 {
		t.deposit(x, y, dx, dy, d, loss, at)
	}
	if hit < 0 {
		return
	}
	w := &t.pw[hit]
	hx, hy := x+dx*at, y+dy*at
	cosI := math.Abs(dx*w.sy-dy*w.sx) * w.invLen
	through := w.loss
	if through > 0 {
		through /= math.Max(cosI, reachMinObliqueCos)
	}
	t.trace(hx, hy, dx, dy, d+at, loss+t.model.K*through, bounced)
	if bounced < t.bounces && w.eta != 0 {
		nx, ny := -w.sy*w.invLen, w.sx*w.invLen
		dot := dx*nx + dy*ny
		t.trace(hx, hy, dx-2*dot*nx, dy-2*dot*ny, d+at, loss+reflectionLoss(w.eta, cosI), bounced+1)
	}
}

// deposit writes a bounced ray's signal into the grid cells along one stretch of it. A cell
// counts only when no wall lies between it and the ray.
func (t *reachTracer) deposit(x, y, dx, dy, d, loss, length float64) {
	g := t.g
	for s := g.Step / 4; s < length; s += g.Step / 2 {
		px, py := x+dx*s, y+dy*s
		ix := int(math.Round((px - g.X0) / g.Step))
		iy := int(math.Round((py - g.Y0) / g.Step))
		if ix < 0 || iy < 0 || ix >= g.Cols || iy >= g.Rows {
			continue
		}
		cx, cy := g.X0+float64(ix)*g.Step, g.Y0+float64(iy)*g.Step
		// The unfolded distance from the source's mirror image to the cell.
		dist := math.Hypot(d+s+(cx-px)*dx+(cy-py)*dy, (cx-px)*dy-(cy-py)*dx)
		v := t.model.P0 - 10*t.model.N*math.Log10(math.Max(dist, reachMinMetres)) - loss
		cell := iy*g.Cols + ix
		if v <= g.DBM[cell] || pathLossSegment(px, py, cx, cy, t.pw, false, false) > 0 {
			continue
		}
		g.DBM[cell] = v
	}
}

// addReflections raises the grid cells that a bounced path reaches better than any other.
func addReflections(g *reachGrid, pw []preparedWall, states []reachAPState, bounces int) {
	if bounces <= 0 || len(pw) == 0 || len(states) == 0 {
		return
	}
	rays := max(reachRaysMin, min(reachRaysMax, reachRayBudget/len(states)))
	for _, st := range states {
		t := reachTracer{g: g, pw: pw, model: st.model, bounces: bounces}
		for k := 0; k < rays; k++ {
			// Half a step off the axes, so no ray runs exactly along a wall.
			a := 2 * math.Pi * (float64(k) + 0.5) / float64(rays)
			t.trace(st.ox, st.oy, math.Cos(a), math.Sin(a), 0, 0, 0)
		}
	}
}
