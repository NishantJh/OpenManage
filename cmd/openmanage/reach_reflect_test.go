package main

import (
	"math"
	"testing"
)

func TestReachReflectionLoss(t *testing.T) {
	t.Parallel()
	// Head on, a dielectric reflects ((sqrt(e)-1)/(sqrt(e)+1))^2 of the power.
	for material, want := range map[string]float64{"drywall": 12.2, "brick": 9.7, "concrete": 8.1, "glass": 7.3, "metal": 0} {
		if got := reflectionLoss(wallPermittivity(material, 5), 1); math.Abs(got-want) > 0.3 {
			t.Errorf("%s head-on loss = %.1f dB, want about %.1f", material, got, want)
		}
	}
	concrete := wallPermittivity("concrete", 5)
	if reflectionLoss(concrete, 0.05) >= reflectionLoss(concrete, 1) {
		t.Error("a grazing bounce should lose less than a head-on one")
	}
	for _, none := range []string{"open", "door:wood:open", "door:none:closed", "unknown"} {
		if wallPermittivity(none, 5) != 0 {
			t.Errorf("%s should not reflect", none)
		}
	}
}

func reachCell(g *reachGrid, x, y float64) float64 {
	return g.DBM[int(math.Round((y-g.Y0)/g.Step))*g.Cols+int(math.Round((x-g.X0)/g.Step))]
}

func reachOpenHall(walls ...freeWall) floorLayout {
	return floorLayout{
		Rooms: []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 12, H: 8,
			Walls: &floorWalls{N: "open", E: "open", S: "open", W: "open"}}},
		Walls: walls,
	}
}

// A metal wall blocks the straight line; a second one to the side mirrors the signal round it.
func TestReachReflectionLightsAShadow(t *testing.T) {
	t.Parallel()
	l := reachOpenHall(
		freeWall{ID: "block", X1: 6, Y1: 2, X2: 6, Y2: 6, Material: "metal"},
		freeWall{ID: "mirror", X1: 2, Y1: 7.8, X2: 10, Y2: 7.8, Material: "metal"},
	)
	aps := []reachAPInput{{ID: "ap", X: 3, Y: 4}}
	flat := estimateReachBounces(l, aps, 5, nil, nil, 0).Grid
	bounced := estimateReachLinks(l, aps, 5, nil, nil).Grid
	if got, was := reachCell(bounced, 9, 4), reachCell(flat, 9, 4); got < was+5 {
		t.Fatalf("shadow cell = %.1f dBm with bounces, %.1f without; want at least 5 dB more", got, was)
	}
}

func TestReachReflectionsStayPhysical(t *testing.T) {
	t.Parallel()
	l := reachOpenHall(
		freeWall{ID: "1", X1: 4, Y1: 0, X2: 4, Y2: 6, Material: "brick"},
		freeWall{ID: "2", X1: 8, Y1: 2, X2: 8, Y2: 8, Material: "concrete"},
		freeWall{ID: "3", X1: 0, Y1: 8, X2: 12, Y2: 8, Material: "metal"},
		freeWall{ID: "4", X1: 0, Y1: 0, X2: 12, Y2: 0, Material: "glass"},
	)
	aps := []reachAPInput{{ID: "ap", X: 2, Y: 4}}
	for _, band := range []int{5, 24} {
		p0 := reachP0Five
		if band == 24 {
			p0 = reachP0TwoFour
		}
		flat := estimateReachBounces(l, aps, band, nil, nil, 0).Grid
		used := estimateReachLinks(l, aps, band, nil, nil).Grid
		more := estimateReachBounces(l, aps, band, nil, nil, reachMaxBounces+3).Grid
		for i, v := range used.DBM {
			x := used.X0 + float64(i%used.Cols)*used.Step
			y := used.Y0 + float64(i/used.Cols)*used.Step
			open := p0 - 10*reachPathLossN*math.Log10(math.Max(math.Hypot(x-2, y-4), reachMinMetres))
			if v < flat.DBM[i] {
				t.Fatalf("band %d cell %d: bounces lowered %.1f to %.1f", band, i, flat.DBM[i], v)
			}
			if v > math.Max(open, flat.DBM[i])+0.2 {
				t.Fatalf("band %d (%.1f,%.1f) = %.1f dBm, above open air %.1f", band, x, y, v, open)
			}
			// Converged: more bounces add nothing a person would see.
			if v > -82 && more.DBM[i]-v > 1 {
				t.Fatalf("band %d cell %d: %.1f dBm, %.1f with more bounces", band, i, v, more.DBM[i])
			}
		}
	}
}

// A closed metal box leaks nothing by bouncing.
func TestReachReflectionsDoNotPassThroughWalls(t *testing.T) {
	t.Parallel()
	l := floorLayout{Rooms: []floorRoom{
		{ID: "box", Name: "Box", X: 0, Y: 0, W: 4, H: 4, Walls: &floorWalls{N: "metal", E: "metal", S: "metal", W: "metal"}},
		{ID: "out", Name: "Out", X: 6, Y: 0, W: 4, H: 4, Walls: &floorWalls{N: "open", E: "metal", S: "open", W: "open"}},
	}}
	aps := []reachAPInput{{ID: "ap", X: 2, Y: 2}}
	flat := estimateReachBounces(l, aps, 5, nil, nil, 0).Grid
	bounced := estimateReachLinks(l, aps, 5, nil, nil).Grid
	for i, v := range bounced.DBM {
		x := bounced.X0 + float64(i%bounced.Cols)*bounced.Step
		if x > 4.2 && v-flat.DBM[i] > 0.1 {
			t.Fatalf("cell %d at x=%.1f gained %.1f dB through a metal box", i, x, v-flat.DBM[i])
		}
	}
}
