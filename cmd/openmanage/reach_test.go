package main

import (
	"encoding/json"
	"math"
	"strconv"
	"testing"
)

const reachEpsilon = 0.02 // 2 %

// pathLoss sums the wall losses on the straight line between two points.
func pathLoss(ax, ay, bx, by float64, walls []reachWall, band int) float64 {
	return pathLossT(ax, ay, bx, by, walls, lossTable{band: band})
}

func reachRayNear(t *testing.T, got, want, tolerance float64, label string) {
	t.Helper()
	if math.Abs(got-want) > want*tolerance {
		t.Fatalf("%s = %.2f m, want %.2f m (±%.0f%%)", label, got, want, tolerance*100)
	}
}

func TestEstimateReachNoWallsIsAnalyticCircle(t *testing.T) {
	t.Parallel()
	layout := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 40, H: 40}}}
	ap := reachAPInput{ID: "ap", X: 20, Y: 20}
	res := estimateReachLinks(padReach(layout), []reachAPInput{ap}, 5, nil, nil)
	want := math.Pow(10, (reachP0Five-coverageGoodDBM)/(10*reachPathLossN))
	rays := res.APs[0].Rays["strong"]
	if len(rays) != reachRayCount {
		t.Fatalf("got %d rays, want %d", len(rays), reachRayCount)
	}
	for i, d := range rays {
		reachRayNear(t, d, want, reachEpsilon, "ray "+strconv.Itoa(i))
	}
	if res.Note != "Estimate, not a measurement" || res.Band != "5" {
		t.Fatalf("result header = %+v", res)
	}
}

func TestEstimateReachBrickWallHalvesTheFarSide(t *testing.T) {
	t.Parallel()
	// A narrow, deep room with a brick east wall and open other sides: east reach is about half of
	// west. The depth keeps the plan extent clear of the analytic 13.7 m so nothing is clipped.
	layout := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 2, H: 20,
		Walls: &floorWalls{N: "open", E: "brick", S: "open", W: "open"}}}}
	res := estimateReachLinks(padReach(layout), []reachAPInput{{ID: "ap", X: 1, Y: 10}}, 24, nil, nil)
	rays := res.APs[0].Rays["strong"]
	east, west := rays[0], rays[reachRayCount/2]
	if east >= west*0.65 {
		t.Fatalf("east %.2f should be well short of west %.2f", east, west)
	}
	if east < west*0.4 {
		t.Fatalf("east %.2f is less than 40%% of west %.2f, model is too harsh", east, west)
	}
}

func TestEstimateReachSharedEdgeUsesStrongerMaterial(t *testing.T) {
	t.Parallel()
	base := floorLayout{Rooms: []floorRoom{
		{ID: "a", Name: "A", X: 0, Y: 0, W: 4, H: 4, Walls: &floorWalls{E: "drywall"}},
		{ID: "b", Name: "B", X: 4, Y: 0, W: 4, H: 4, Walls: &floorWalls{W: "brick"}},
	}}
	res := estimateReachLinks(padReach(base), []reachAPInput{{ID: "ap", X: 3.5, Y: 2}}, 24, nil, nil)
	// Crossings: shared edge at 0.5 m (brick, 6 dB), room B east wall at 4.5 m (drywall, 3 dB).
	want := math.Pow(10, (reachP0TwoFour-9-coverageGoodDBM)/(10*reachPathLossN))
	reachRayNear(t, res.APs[0].Rays["strong"][0], want, 0.03, "shared-edge ray")
	// Using the weaker (drywall) material on the shared edge would reach further.
	if res.APs[0].Rays["strong"][0] >= math.Pow(10, (reachP0TwoFour-6-coverageGoodDBM)/(10*reachPathLossN)) {
		t.Fatal("shared edge did not use the stronger material")
	}
}

func TestReachRoomWallsAgreement(t *testing.T) {
	t.Parallel()
	// Equal walls on shared edge: emitted once, not duplicated.
	equal := floorLayout{Rooms: []floorRoom{
		{ID: "a", Name: "A", X: 0, Y: 0, W: 4, H: 4, Walls: &floorWalls{E: "brick"}},
		{ID: "b", Name: "B", X: 4, Y: 0, W: 4, H: 4, Walls: &floorWalls{W: "brick"}},
	}}
	if walls := reachRoomWalls(equal); len(walls) != 7 {
		t.Fatalf("equal shared edge emitted %d segments, want 7: %+v", len(walls), walls)
	}

	// Unequal materials with a 5 mm gap (inside 1 cm tolerance): still one wall with the stronger material.
	unequal := floorLayout{Rooms: []floorRoom{
		{ID: "a", Name: "A", X: 0, Y: 0, W: 4, H: 4, Walls: &floorWalls{N: "open", E: "open", S: "open", W: "open"}},
		{ID: "b", Name: "B", X: 4.005, Y: 0, W: 4, H: 4, Walls: &floorWalls{N: "open", E: "open", S: "open", W: "brick"}},
	}}
	res := estimateReachLinks(padReach(unequal), []reachAPInput{{ID: "ap", X: 2, Y: 2}}, 24, nil, nil)
	wantBrick := math.Pow(10, (reachP0TwoFour-6-coverageGoodDBM)/(10*reachPathLossN))
	reachRayNear(t, res.APs[0].Rays["strong"][0], wantBrick, 0.03, "unequal shared wall within 1 cm")

	// Partial contact: A(0..8) touches B(2..4) on x=4. Only [2..4] uses brick; [0..2] and [4..8] keep A's drywall.
	partial := floorLayout{Rooms: []floorRoom{
		{ID: "a", Name: "A", X: 0, Y: 0, W: 4, H: 8, Walls: &floorWalls{N: "open", E: "drywall", S: "open", W: "open"}},
		{ID: "b", Name: "B", X: 4, Y: 2, W: 4, H: 2, Walls: &floorWalls{N: "open", E: "open", S: "open", W: "brick"}},
	}}
	walls := reachRoomWalls(partial)
	var atX4 []reachWall
	for _, w := range walls {
		if math.Abs(w.X1-4) < 1e-6 && math.Abs(w.X2-4) < 1e-6 {
			atX4 = append(atX4, w)
		}
	}
	if len(atX4) != 3 {
		t.Fatalf("partial contact x=4 segments = %+v, want 3", atX4)
	}
	// Ray through y=1 crosses only drywall (3 dB at 2.4 GHz); ray through y=3 crosses brick (6 dB).
	lossTop := pathLoss(2, 1, 6, 1, walls, 24)
	lossMid := pathLoss(2, 3, 6, 3, walls, 24)
	lossBot := pathLoss(2, 6, 6, 6, walls, 24)
	if lossTop != 3 || lossMid != 6 || lossBot != 3 {
		t.Fatalf("partial contact losses = (top=%.0f mid=%.0f bot=%.0f), want (3, 6, 3)", lossTop, lossMid, lossBot)
	}
}

func TestEstimateReachDoorsInBothBands(t *testing.T) {
	t.Parallel()
	// AP sits at (2, 5) in room A (west of brick wall x=4), facing a doorway/door/glass at y in [4.55, 5.45]
	// and solid brick beside it (e.g. y=2 -> angle -pi/4).
	baseRooms := []floorRoom{
		{ID: "a", Name: "A", X: 0, Y: 0, W: 4, H: 10, Walls: &floorWalls{N: "open", E: "brick", S: "open", W: "open"}},
		{ID: "b", Name: "B", X: 4, Y: 0, W: 16, H: 10, Walls: &floorWalls{N: "open", E: "open", S: "open", W: "brick"}},
	}
	ap := reachAPInput{ID: "ap", X: 2, Y: 5}
	for _, band := range []int{24, 5} {
		p0 := reachP0Five
		brickLoss := 10.0
		woodLoss := 4.0
		glassLoss := 3.0
		if band == 24 {
			p0 = reachP0TwoFour
			brickLoss = 6.0
			woodLoss = 3.0
			glassLoss = 2.0
		}
		wantOpen := math.Pow(10, (p0-coverageGoodDBM)/(10*reachPathLossN))
		wantWood := math.Pow(10, (p0-woodLoss-coverageGoodDBM)/(10*reachPathLossN))
		wantGlass := math.Pow(10, (p0-glassLoss-coverageGoodDBM)/(10*reachPathLossN))
		// Ray k=9 crosses the brick at 45°: slant penalty brick / cos 45°.
		wantBrick := math.Pow(10, (p0-brickLoss*math.Sqrt2-coverageGoodDBM)/(10*reachPathLossN))

		// Doorway (0 dB): east ray (k=0) through doorway reaches as far as open air, while ray
		// k=9 (45° SE, crossing x=4 at y=7 beside the doorway) takes the slanted brick loss.
		withDoorway := floorLayout{
			Rooms: baseRooms,
			Doors: []floorDoor{{ID: "d1", Room: "a", Side: "e", At: 4.55, Width: 0.9, Kind: "doorway"}},
		}
		res := estimateReachLinks(padReach(withDoorway), []reachAPInput{ap}, band, nil, nil)
		reachRayNear(t, res.APs[0].Rays["strong"][0], wantOpen, 0.03, "doorway east band "+strconv.Itoa(band))
		reachRayNear(t, res.APs[0].Rays["strong"][9], wantBrick, 0.03, "beside doorway band "+strconv.Itoa(band))

		// Wood door placed on room B's west wall (shared edge applies to both rooms):
		withDoor := floorLayout{
			Rooms: baseRooms,
			Doors: []floorDoor{{ID: "d1", Room: "b", Side: "w", At: 4.55, Width: 0.9, Kind: "door"}},
		}
		resDoor := estimateReachLinks(padReach(withDoor), []reachAPInput{ap}, band, nil, nil)
		reachRayNear(t, resDoor.APs[0].Rays["strong"][0], wantWood, 0.03, "wood door east band "+strconv.Itoa(band))
		reachRayNear(t, resDoor.APs[0].Rays["strong"][9], wantBrick, 0.03, "beside wood door band "+strconv.Itoa(band))

		// Glass door:
		withGlass := floorLayout{
			Rooms: baseRooms,
			Doors: []floorDoor{{ID: "d1", Room: "a", Side: "e", At: 4.55, Width: 0.9, Kind: "glass"}},
		}
		resGlass := estimateReachLinks(padReach(withGlass), []reachAPInput{ap}, band, nil, nil)
		reachRayNear(t, resGlass.APs[0].Rays["strong"][0], wantGlass, 0.03, "glass door east band "+strconv.Itoa(band))
	}
}

func TestEstimateReachGroupedRoomHasNoJoinLoss(t *testing.T) {
	t.Parallel()
	// L-shaped Living room: top (0,0,6,4) + lower wing (0,4,3.5,12). Even with brick walls stored
	// on the touching sides, the shared join [0..3.5] at y=4 is open (0 dB), while [3.5..6] stays brick.
	layout := floorLayout{Rooms: []floorRoom{
		{ID: "r1", Name: "Living room", X: 0, Y: 0, W: 6, H: 4, Group: "living",
			Walls: &floorWalls{N: "open", E: "open", S: "brick", W: "open"}},
		{ID: "r1b", Name: "Living room", X: 0, Y: 4, W: 3.5, H: 12, Group: "living",
			Walls: &floorWalls{N: "brick", E: "open", S: "open", W: "open"}},
	}}
	ap := reachAPInput{ID: "ap", X: 2, Y: 2}
	for _, band := range []int{24, 5} {
		p0 := reachP0Five
		brick := 10.0
		if band == 24 {
			p0 = reachP0TwoFour
			brick = 6.0
		}
		res := estimateReachLinks(padReach(layout), []reachAPInput{ap}, band, nil, nil)
		// Ray k=18 (90° south, x=2 crosses y=4 inside [0..3.5] join): zero wall loss.
		wantOpen := math.Pow(10, (p0-coverageGoodDBM)/(10*reachPathLossN))
		reachRayNear(t, res.APs[0].Rays["strong"][18], wantOpen, 0.03, "south through join band "+strconv.Itoa(band))
		// Ray k=9 (45° SE, crosses y=4 at x=4 inside [3.5..6] exposed outer brick): brick / cos 45°.
		wantBrick := math.Pow(10, (p0-brick*math.Sqrt2-coverageGoodDBM)/(10*reachPathLossN))
		reachRayNear(t, res.APs[0].Rays["strong"][9], wantBrick, 0.03, "SE through exposed outer brick band "+strconv.Itoa(band))
	}
}

func TestEstimateReachAPOutsideEveryRoom(t *testing.T) {
	t.Parallel()
	layout := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 30, H: 30}}}
	res := estimateReachLinks(layout, []reachAPInput{{ID: "ap", X: 100, Y: 100}}, 5, nil, nil)
	want := math.Pow(10, (reachP0Five-coverageGoodDBM)/(10*reachPathLossN))
	for _, d := range res.APs[0].Rays["strong"] {
		reachRayNear(t, d, want, reachEpsilon, "open-space ray")
	}
}

func TestEstimateReachNudgeClamps(t *testing.T) {
	t.Parallel()
	layout := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 8, H: 8}}}
	samples := []roomSample{{RoomID: "a", Signals: map[string]float64{"ap": -10}}}
	res := estimateReachLinks(layout, []reachAPInput{{ID: "ap", X: 4, Y: 4}}, 24, samples, nil)
	if got := res.APs[0].P0Used; got != reachP0TwoFour+reachNudgeClamp {
		t.Fatalf("p0 = %.1f, want %.1f", got, reachP0TwoFour+reachNudgeClamp)
	}
	if res.APs[0].AdjustedBy != 1 {
		t.Fatalf("adjusted_by = %d, want 1", res.APs[0].AdjustedBy)
	}
	weak := []roomSample{{RoomID: "a", Signals: map[string]float64{"ap": -95}}}
	res = estimateReachLinks(layout, []reachAPInput{{ID: "ap", X: 4, Y: 4}}, 24, weak, nil)
	if got := res.APs[0].P0Used; got != reachP0TwoFour-reachNudgeClamp {
		t.Fatalf("weak p0 = %.1f, want %.1f", got, reachP0TwoFour-reachNudgeClamp)
	}
}

func TestEstimateReachStaysOnItsFloor(t *testing.T) {
	t.Parallel()
	layout := floorLayout{
		Floors: []floor{{ID: "ground", Name: "Ground"}, {ID: "first", Name: "First"}},
		Rooms: []floorRoom{
			{ID: "a", Name: "A", W: 10, H: 10},
			{ID: "b", Name: "B", W: 10, H: 10, Floor: "first"},
		},
		Placements: []floorPlacement{
			{DeviceID: "ap1", X: 5, Y: 5},
			{DeviceID: "ap2", X: 5, Y: 5, Floor: "first"},
		},
	}
	ground, err := layout.onFloor("ground")
	if err != nil {
		t.Fatal(err)
	}
	res := estimateReachLinks(ground, []reachAPInput{{ID: "ap1", X: 5, Y: 5}}, 5, nil, nil)
	if len(res.APs) != 1 || res.APs[0].DeviceID != "ap1" {
		t.Fatalf("ground reach = %+v", res)
	}
	// Nothing from the first floor appears on the ground floor, even when the share same rectangle.
	if _, err := layout.onFloor("first"); err != nil {
		t.Fatal(err)
	}
	for _, r := range ground.Rooms {
		if r.ID == "b" {
			t.Fatal("a first-floor room leaked into the ground floor")
		}
	}
}

func TestEstimateReachCapsAtFortyMetres(t *testing.T) {
	t.Parallel()
	layout := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 200, H: 200}}}
	res := estimateReachLinks(layout, []reachAPInput{{ID: "ap", X: 100, Y: 100}}, 24, nil, nil)
	for _, d := range res.APs[0].Rays["weak"] {
		if d > reachMaxMetres+1e-9 {
			t.Fatalf("weak ray %.2f exceeds the cap", d)
		}
		if d < reachMaxMetres-0.1 {
			t.Fatalf("weak ray %.2f should reach the cap", d)
		}
	}
}

func TestEstimateReachSmallPlanKeepsDistinctBands(t *testing.T) {
	t.Parallel()
	layout := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 5, H: 5}}}
	res := estimateReachLinks(layout, []reachAPInput{{ID: "ap", X: 2.5, Y: 2.5}}, 24, nil, nil)
	mean := func(xs []float64) float64 {
		if len(xs) == 0 {
			return 0
		}
		s := 0.0
		for _, x := range xs {
			s += x
		}
		return s / float64(len(xs))
	}
	rays := res.APs[0].Rays
	strong, usable, weak := mean(rays["strong"]), mean(rays["usable"]), mean(rays["weak"])
	if !(strong < usable && usable < weak) {
		t.Fatalf("bands must differ on a small plan: strong %.2f usable %.2f weak %.2f", strong, usable, weak)
	}
}

func TestEstimateReachStaysSmallAndFast(t *testing.T) {
	t.Parallel()
	rooms := make([]floorRoom, 60)
	for i := range rooms {
		rooms[i] = floorRoom{ID: "r" + strconv.Itoa(i), Name: "Room", X: float64(i%10) * 5, Y: float64(i/10) * 5, W: 5, H: 5}
	}
	aps := make([]reachAPInput, 20)
	for i := range aps {
		aps[i] = reachAPInput{ID: "ap" + strconv.Itoa(i), X: float64(i%5)*10 + 2, Y: float64(i/5)*10 + 2}
	}
	layout := floorLayout{Rooms: rooms}
	// Bounded by work (grid cells) and payload size, not wall clock: timing is flaky on shared runners.
	res := estimateReachLinks(layout, aps, 5, nil, nil)
	if res.Grid != nil && res.Grid.Cols*res.Grid.Rows > reachGridMaxCells {
		t.Fatalf("grid has %d cells, want at most %d", res.Grid.Cols*res.Grid.Rows, reachGridMaxCells)
	}
	body, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > 100*1024 {
		t.Fatalf("response is %d bytes, want under 100 KB", len(body))
	}
}

func BenchmarkEstimateReach(b *testing.B) {
	rooms := make([]floorRoom, 60)
	for i := range rooms {
		rooms[i] = floorRoom{ID: "r" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Name: "Room", X: float64(i%10) * 5, Y: float64(i/10) * 5, W: 5, H: 5}
	}
	aps := make([]reachAPInput, 20)
	for i := range aps {
		aps[i] = reachAPInput{ID: "ap" + string(rune('a'+i)), X: float64(i%5)*10 + 2, Y: float64(i/5)*10 + 2}
	}
	layout := floorLayout{Rooms: rooms}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		estimateReachLinks(layout, aps, 5, nil, nil)
	}
}

func TestEstimateReachDoorMaterialAndState(t *testing.T) {
	t.Parallel()
	rooms := []floorRoom{
		{ID: "a", Name: "A", X: 0, Y: 0, W: 4, H: 10, Walls: &floorWalls{N: "open", E: "brick", S: "open", W: "open"}},
		{ID: "b", Name: "B", X: 4, Y: 0, W: 38, H: 10, Walls: &floorWalls{N: "open", E: "open", S: "open", W: "brick"}},
	}
	ap := reachAPInput{ID: "ap", X: 2, Y: 5}
	door := func(material, state string) floorLayout {
		return floorLayout{Rooms: rooms, Doors: []floorDoor{{ID: "d1", Room: "a", Side: "e", At: 4.55, Width: 0.9, Material: material, State: state}}}
	}
	for _, band := range []int{24, 5} {
		p0, metal, solid := reachP0Five, 18.0, 7.0
		if band == 24 {
			p0, metal, solid = reachP0TwoFour, 12.0, 5.0
		}
		dist := func(loss float64) float64 {
			return math.Min(reachMaxMetres, math.Pow(10, (p0-loss-coverageWeakDBM)/(10*reachPathLossN)))
		}
		ray := func(l floorLayout) float64 {
			return estimateReachLinks(l, []reachAPInput{ap}, band, nil, nil).APs[0].Rays["weak"][0]
		}
		reachRayNear(t, ray(door("metal", "closed")), dist(metal), 0.03, "metal closed")
		reachRayNear(t, ray(door("solid_wood", "closed")), dist(solid), 0.03, "solid wood closed")
		reachRayNear(t, ray(door("metal", "open")), dist(0), 0.03, "metal open is a doorway")
		reachRayNear(t, ray(door("none", "closed")), dist(0), 0.03, "no door")
		reachRayNear(t, ray(door("metal", "")), dist(metal), 0.03, "missing state is closed")
		// Old kind-only plan keeps its numbers.
		old := floorLayout{Rooms: rooms, Doors: []floorDoor{{ID: "d1", Room: "a", Side: "e", At: 4.55, Width: 0.9, Kind: "door"}}}
		wood := 4.0
		if band == 24 {
			wood = 3
		}
		reachRayNear(t, ray(old), dist(wood), 0.03, "old kind door")
	}
}

func TestWallMaterialsMetalAndCoatedGlass(t *testing.T) {
	t.Parallel()
	if wallLoss("metal", 5) != 30 || wallLoss("coated_glass", 24) != 10 {
		t.Fatal("new wall materials missing")
	}
	if strongerWallMaterial("concrete", "metal") != "metal" || strongerWallMaterial("coated_glass", "glass") != "coated_glass" {
		t.Fatal("rank order")
	}
	l := floorLayout{Rooms: []floorRoom{{ID: "r1", Name: "A", X: 0, Y: 0, W: 4, H: 4, Walls: &floorWalls{N: "metal"}}},
		Doors: []floorDoor{{ID: "d1", Room: "r1", Side: "e", At: 1, Width: 0.9, Material: "metal", State: "open"}}}
	if err := l.validate(); err != nil {
		t.Fatal(err)
	}
	l.Doors[0].Material = "steel"
	if err := l.validate(); err == nil {
		t.Fatal("unknown material accepted")
	}
	l.Doors[0].Material, l.Doors[0].State = "metal", "ajar"
	if err := l.validate(); err == nil {
		t.Fatal("unknown state accepted")
	}
}

// padReach is kept for the test layout shape. The ray cap is now the model maximum, so the
// extra placement is no longer needed to widen the plan.
func padReach(l floorLayout) floorLayout { return l }

func TestReachFreeWallSplitByCollinearDoors(t *testing.T) {
	t.Parallel()
	// Vertical free wall along x=4 collinear with an open doorway on room A's east wall.
	roomsV := []floorRoom{
		{ID: "a", Name: "A", X: 0, Y: 0, W: 4, H: 10, Walls: &floorWalls{N: "open", E: "open", S: "open", W: "open"}},
		{ID: "b", Name: "B", X: 4, Y: 0, W: 16, H: 10, Walls: &floorWalls{N: "open", E: "open", S: "open", W: "open"}},
	}
	for _, tc := range []struct {
		name string
		door floorDoor
	}{
		{"doorway material none", floorDoor{ID: "d1", Room: "a", Side: "e", At: 4.55, Width: 0.9, Material: "none"}},
		{"open wood door", floorDoor{ID: "d1", Room: "a", Side: "e", At: 4.55, Width: 0.9, Material: "wood", State: "open"}},
	} {
		layout := floorLayout{
			Rooms: roomsV,
			Doors: []floorDoor{tc.door},
			Walls: []freeWall{{ID: "w1", X1: 4, Y1: 0, X2: 4, Y2: 10, Material: "brick"}},
		}
		res := estimateReachLinks(padReach(layout), []reachAPInput{{ID: "ap", X: 2, Y: 5}}, 24, nil, nil)
		wantOpen := math.Pow(10, (reachP0TwoFour-coverageGoodDBM)/(10*reachPathLossN))
		// The SE ray meets the free wall at 45°: brick / cos 45°.
		wantBrick := math.Pow(10, (reachP0TwoFour-6*math.Sqrt2-coverageGoodDBM)/(10*reachPathLossN))
		reachRayNear(t, res.APs[0].Rays["strong"][0], wantOpen, 0.03, tc.name+" east ray through doorway")
		reachRayNear(t, res.APs[0].Rays["strong"][9], wantBrick, 0.03, tc.name+" SE ray through solid free wall")
	}

	// Horizontal free wall along y=5 collinear with an open doorway on room A's south wall.
	horizLayout := floorLayout{
		Rooms: []floorRoom{
			{ID: "a", Name: "A", X: 0, Y: 0, W: 10, H: 5, Walls: &floorWalls{N: "open", E: "open", S: "open", W: "open"}},
		},
		Doors: []floorDoor{{ID: "d2", Room: "a", Side: "s", At: 4.55, Width: 0.9, Material: "none"}},
		Walls: []freeWall{
			{ID: "wh", X1: 0, Y1: 5, X2: 10, Y2: 5, Material: "brick"},
			{ID: "wd", X1: 1, Y1: 1, X2: 3, Y2: 3, Material: "brick"},
		},
	}
	walls := reachRoomWalls(horizLayout)
	if loss := pathLoss(5, 3, 5, 7, walls, 24); loss != 0 {
		t.Fatalf("horizontal free wall through open doorway = %.1f dB, want 0", loss)
	}
	if loss := pathLoss(2, 3, 2, 7, walls, 24); loss != 6 {
		t.Fatalf("horizontal free wall solid part = %.1f dB, want 6", loss)
	}
	if loss := pathLoss(1, 3, 3, 1, walls, 24); loss != 6 {
		t.Fatalf("diagonal free wall = %.1f dB, want 6", loss)
	}
}

func TestEstimateReachAPOnAndInsetConcreteWall(t *testing.T) {
	t.Parallel()
	// A 12m x 4m room with concrete walls all around and an adjacent room across the north wall.
	layout := floorLayout{Rooms: []floorRoom{
		{ID: "a", Name: "Living", X: 0, Y: 0, W: 12, H: 4,
			Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
		{ID: "b", Name: "Hall", X: 0, Y: -6, W: 12, H: 6,
			Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
	}}
	wantConcreteNorth := math.Pow(10, (reachP0Five-wallLoss("concrete", 5)-coverageGoodDBM)/(10*reachPathLossN))

	// AP placed directly on the north concrete wall (y = r.Y = 0): rays skimming along the wall
	// (east/west) and entering the room (south) must not take wall loss at the AP origin.
	onWall := estimateReachLinks(padReach(layout), []reachAPInput{{ID: "ap", X: 6, Y: 0}}, 5, nil, nil)
	raysOn := onWall.APs[0].Rays["strong"]
	reachRayNear(t, raysOn[0], 6.0, 0.02, "on-wall east along north concrete wall")
	reachRayNear(t, raysOn[reachRayCount/2], 6.0, 0.02, "on-wall west along north concrete wall")
	reachRayNear(t, raysOn[reachRayCount/4], 4.0, 0.02, "on-wall south across room")

	// AP inset 0.15 m inside the north concrete wall (y = 0.15): interior rays reach all room
	// walls unobstructed (Strong across the room), while north across the wall is attenuated.
	inset := estimateReachLinks(padReach(layout), []reachAPInput{{ID: "ap", X: 6, Y: 0.15}}, 5, nil, nil)
	raysIn := inset.APs[0].Rays["strong"]
	reachRayNear(t, raysIn[0], 6.0, 0.02, "inset east to east wall")
	reachRayNear(t, raysIn[reachRayCount/2], 6.0, 0.02, "inset west to west wall")
	reachRayNear(t, raysIn[reachRayCount/4], 3.85, 0.02, "inset south to south wall")
	reachRayNear(t, raysIn[3*reachRayCount/4], wantConcreteNorth, 0.03, "inset north attenuated across concrete wall")
}

func TestReachGridDiffractsThroughOpenDoorAndRespectsAPRoomID(t *testing.T) {
	t.Parallel()
	// Two rooms separated by a concrete wall at x=4 with a 1m door at y=[1.5, 2.5].
	makeLayout := func(doorState string) floorLayout {
		return floorLayout{
			Rooms: []floorRoom{
				{ID: "a", Name: "Bedroom", X: 0, Y: 0, W: 4, H: 4,
					Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
				{ID: "b", Name: "Hall", X: 4, Y: 0, W: 4, H: 4,
					Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
			},
			Doors: []floorDoor{
				{ID: "d1", Room: "a", Side: "e", At: 1.5, Width: 1.0, Material: "solid_wood", State: doorState},
			},
		}
	}
	sampleGridAt := func(g *reachGrid, x, y float64) float64 {
		t.Helper()
		if g == nil {
			t.Fatal("expected non-nil 2D reach grid")
		}
		ix := int(math.Round((x - g.X0) / g.Step))
		iy := int(math.Round((y - g.Y0) / g.Step))
		if ix < 0 || ix >= g.Cols || iy < 0 || iy >= g.Rows {
			t.Fatalf("point (%.2f, %.2f) out of grid bounds", x, y)
		}
		return g.DBM[iy*g.Cols+ix]
	}

	// AP assigned to room "a" placed right on its west concrete wall (x=0, y=2):
	// effectiveAPOrigin keeps it inside room "a" so room "a" centre is Strong.
	ap := []reachAPInput{{ID: "ap1", X: 0, Y: 2, RoomID: "a"}}
	openRes := estimateReachLinks(makeLayout("open"), ap, 5, nil, nil)
	closedRes := estimateReachLinks(makeLayout("closed"), ap, 5, nil, nil)

	// Room with AP inside must be Strong (>= -65 dBm).
	ownRoomDBM := sampleGridAt(openRes.Grid, 2.0, 2.0)
	if ownRoomDBM < coverageGoodDBM {
		t.Fatalf("AP's own room centre = %.1f dBm, want >= %.1f dBm (Strong)", ownRoomDBM, coverageGoodDBM)
	}

	// Off-axis point in adjacent room "b" at (5.0, 0.7): straight line crosses concrete wall,
	// but open door at (4.0, 2.0) diffracts signal into room "b", making it much stronger than closed.
	adjOpen := sampleGridAt(openRes.Grid, 5.0, 0.7)
	adjClosed := sampleGridAt(closedRes.Grid, 5.0, 0.7)
	if adjOpen <= adjClosed+3.0 {
		t.Fatalf("expected open door diffraction to improve adjacent off-axis signal: open=%.1f dBm, closed=%.1f dBm", adjOpen, adjClosed)
	}
}

func TestBuildReachGridBoundedOnLargePlan(t *testing.T) {
	t.Parallel()
	rooms := make([]floorRoom, 0, 60)
	doors := make([]floorDoor, 0, 60)
	for i := 0; i < 60; i++ {
		id := "r" + strconv.Itoa(i)
		rooms = append(rooms, floorRoom{
			ID:    id,
			Name:  "Room " + strconv.Itoa(i),
			X:     float64(i%10) * 20,
			Y:     float64(i/10) * 30,
			W:     20,
			H:     30,
			Walls: &floorWalls{N: "open", E: "concrete", S: "open", W: "concrete"},
		})
		doors = append(doors, floorDoor{
			ID: "d" + strconv.Itoa(i), Room: id, Side: "e", At: 5, Width: 2, Material: "wood", State: "open",
		})
	}
	layout := floorLayout{Rooms: rooms, Doors: doors}
	walls := reachRoomWalls(layout)
	lt := lossTable{band: 5}
	portals := collectOpenPortals(walls, lt)
	if got := nearestPortals(portals, 10, 15, 20, reachMaxPortals); len(got) > reachMaxPortals {
		t.Fatalf("portals per AP = %d, want <= %d", len(got), reachMaxPortals)
	}
	aps := []reachAPInput{
		{ID: "ap1", X: 10, Y: 15, RoomID: "r0"},
		{ID: "ap2", X: 150, Y: 120, RoomID: "r47"},
	}
	res := estimateReachLinks(layout, aps, 5, nil, nil)
	if res.Grid == nil {
		t.Fatal("expected bounded 2D grid on large plan, got nil")
	}
	cells := res.Grid.Cols * res.Grid.Rows
	if cells > reachGridMaxCells || len(res.Grid.DBM) != cells {
		t.Fatalf("grid cells = %d (dbm len %d), want <= %d", cells, len(res.Grid.DBM), reachGridMaxCells)
	}
	// Old clients still receive per-AP radial rays alongside the 2D grid.
	for _, ap := range res.APs {
		if len(ap.Rays["strong"]) == 0 || len(ap.Rays["usable"]) == 0 || len(ap.Rays["weak"]) == 0 {
			t.Fatalf("AP %s missing backward-compatible rays: %+v", ap.DeviceID, ap.Rays)
		}
	}
	body, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > 100*1024 {
		t.Fatalf("large-plan reach response = %d bytes, want <= 100 KB", len(body))
	}
}

func TestReachGridNeverDropsForBigSquarePlan(t *testing.T) {
	t.Parallel()
	l := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "Hall", X: 0, Y: 0, W: 19.5, H: 19.5}}}
	res := estimateReachLinks(l, []reachAPInput{{ID: "ap", X: 5, Y: 5, RoomID: "a"}}, 5, nil, nil)
	if res.Grid == nil {
		t.Fatal("expected a coarser grid, got none (the UI would lose door diffraction)")
	}
	if len(res.Grid.DBM) > reachGridMaxCells {
		t.Fatalf("grid has %d cells, budget %d", len(res.Grid.DBM), reachGridMaxCells)
	}
}

func TestReachKeepsNearestPortalWhenPlanHasManyOpenings(t *testing.T) {
	t.Parallel()
	// A row of 20 open-plan cells (each shares an "open" wall with the next) far outnumbers
	// the portal budget; the passage next to the AP behind a concrete wall must still be lit
	// through its doorway.
	var rooms []floorRoom
	for i := 0; i < 20; i++ {
		rooms = append(rooms, floorRoom{ID: "c" + strconv.Itoa(i), X: float64(i) * 3, Y: 10, W: 3, H: 6,
			Walls: &floorWalls{N: "open", E: "open", S: "open", W: "open"}})
	}
	rooms = append(rooms,
		floorRoom{ID: "top", X: 0, Y: 0, W: 8, H: 4, Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
		floorRoom{ID: "pas", X: 0, Y: 4, W: 3, H: 4, Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
		floorRoom{ID: "kit", X: 3, Y: 4, W: 4, H: 4, Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
	)
	l := floorLayout{Rooms: rooms,
		Doors: []floorDoor{{ID: "d", Room: "pas", Side: "n", At: 0.5, Width: 1.8, Material: "solid_wood", State: "open"}}}
	res := estimateReachLinks(l, []reachAPInput{{ID: "ap", X: 3.6, Y: 3.9, RoomID: "top"}}, 5, nil, nil)
	g := res.Grid
	if g == nil {
		t.Fatal("no grid")
	}
	at := func(x, y float64) float64 {
		return g.DBM[int(math.Round((y-g.Y0)/g.Step))*g.Cols+int(math.Round((x-g.X0)/g.Step))]
	}
	pas, kit := at(1.4, 5.2), at(5.0, 6.0)
	if pas < coverageFairDBM || pas <= kit {
		t.Fatalf("passage behind an open doorway = %.1f dBm, kitchen behind concrete = %.1f dBm; passage must be better", pas, kit)
	}
}

func TestReachObliqueWallPenalty(t *testing.T) {
	t.Parallel()
	// One 16 dB concrete wall (5 GHz) along x=4.
	walls := []reachWall{{4, -50, 4, 50, "concrete"}}
	lt := lossTable{band: 5}
	if got := pathLossT(0, 0, 8, 0, walls, lt); got != 16 {
		t.Fatalf("perpendicular = %.3f dB, want 16", got)
	}
	sixty := math.Pi / 3
	if got := pathLossT(0, 0, 12*math.Cos(sixty), 12*math.Sin(sixty), walls, lt); math.Abs(got-32) > 1e-6 {
		t.Fatalf("60 deg = %.3f dB, want 32", got)
	}
	// Near grazing the penalty is capped at 1/0.35.
	eighty := 80 * math.Pi / 180
	if got := pathLossT(0, 0, 30*math.Cos(eighty), 30*math.Sin(eighty), walls, lt); math.Abs(got-16/reachMinObliqueCos) > 1e-6 {
		t.Fatalf("80 deg = %.3f dB, want %.3f", got, 16/reachMinObliqueCos)
	}
	// An open wall stays 0 dB at any angle.
	open := []reachWall{{4, -50, 4, 50, "open"}}
	if got := pathLossT(0, 0, 4, 7, open, lt); got != 0 {
		t.Fatalf("open wall at a slant = %.3f dB, want 0", got)
	}
	// The ray reach and the fit see the same slanted loss as the grid.
	m := reachModel{P0: reachP0Five, N: reachPathLossN, K: 1}
	ray := reachDistance(0, 0, sixty, walls, lt, m, -100, reachMaxMetres)
	if want := math.Pow(10, (reachP0Five-32+100)/(10*reachPathLossN)); math.Abs(ray-want) > 1e-6 {
		t.Fatalf("60 deg ray = %.2f m, want %.2f m", ray, want)
	}
	l := floorLayout{Rooms: []floorRoom{{ID: "b", X: 5, Y: 6, W: 2, H: 2}}}
	samples := []roomSample{{RoomID: "b", Signals: map[string]float64{"ap": -70}}}
	pts := fitPoints(l, walls, []reachAPInput{{ID: "ap", X: 0, Y: 0}}, lt, samples)
	if len(pts) != 1 || math.Abs(pts[0].w-pathLossT(0, 0, 6, 7, walls, lt)) > 1e-9 || pts[0].w <= 16 {
		t.Fatalf("fit point wall loss = %+v, want the slanted loss", pts)
	}
}

func TestReachKnifeEdgeLoss(t *testing.T) {
	t.Parallel()
	if got := knifeEdgeLoss(0); got != 5 {
		t.Fatalf("straight through = %.2f dB, want 5", got)
	}
	if got := knifeEdgeLoss(math.Pi / 2); math.Abs(got-8.01) > 0.01 {
		t.Fatalf("90 deg = %.2f dB, want about 8", got)
	}
	if knifeEdgeLoss(math.Pi/4) <= knifeEdgeLoss(0) || knifeEdgeLoss(math.Pi) <= knifeEdgeLoss(math.Pi/2) {
		t.Fatal("knife-edge loss must grow with the bend")
	}
}

func TestReachMultiHopLShapedHall(t *testing.T) {
	t.Parallel()
	// L-shaped concrete hall: horizontal wing h1 (0..6, 0..2), vertical wing h2 (4..6, 2..8),
	// and a room r (6..10, 4..8) off h2. AP sits at (1, 1) in h1; room r is two open doors away.
	makeLayout := func(d1State, d2State string) floorLayout {
		return floorLayout{
			Rooms: []floorRoom{
				{ID: "h1", Name: "Hall 1", X: 0, Y: 0, W: 6, H: 2,
					Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
				{ID: "h2", Name: "Hall 2", X: 4, Y: 2, W: 2, H: 6,
					Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
				{ID: "r", Name: "Room", X: 6, Y: 4, W: 4, H: 4,
					Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
			},
			Doors: []floorDoor{
				{ID: "d1", Room: "h2", Side: "n", At: 0.4, Width: 1.2, Material: "solid_wood", State: d1State},
				{ID: "d2", Room: "r", Side: "w", At: 1.5, Width: 1.0, Material: "solid_wood", State: d2State},
			},
		}
	}
	sample := func(g *reachGrid, x, y float64) float64 {
		t.Helper()
		if g == nil {
			t.Fatal("expected non-nil grid")
		}
		ix := int(math.Round((x - g.X0) / g.Step))
		iy := int(math.Round((y - g.Y0) / g.Step))
		return g.DBM[iy*g.Cols+ix]
	}
	ap := []reachAPInput{{ID: "ap1", X: 1.0, Y: 1.0, RoomID: "h1"}}
	bothOpen := estimateReachLinks(makeLayout("open", "open"), ap, 5, nil, nil)
	bothClosed := estimateReachLinks(makeLayout("closed", "closed"), ap, 5, nil, nil)
	onlySecondOpen := estimateReachLinks(makeLayout("closed", "open"), ap, 5, nil, nil)

	gotOpen := sample(bothOpen.Grid, 8.0, 6.0)
	gotClosed := sample(bothClosed.Grid, 8.0, 6.0)
	gotOneDoor := sample(onlySecondOpen.Grid, 8.0, 6.0)
	if gotOpen < coverageWeakDBM {
		t.Fatalf("room two doors away = %.1f dBm, want >= %.1f dBm", gotOpen, coverageWeakDBM)
	}
	if gotOpen <= gotClosed+20 {
		t.Fatalf("multi-hop (%.1f dBm) did not beat direct-only (%.1f dBm) by >20 dB", gotOpen, gotClosed)
	}
	if gotOpen <= gotOneDoor+10 {
		t.Fatalf("two-hop path (%.1f dBm) did not beat single-door path (%.1f dBm) by >10 dB", gotOpen, gotOneDoor)
	}
}

func TestReachGridNoOpeningsMatchesDirect(t *testing.T) {
	t.Parallel()
	l := floorLayout{
		Rooms: []floorRoom{
			{ID: "a", Name: "A", X: 0, Y: 0, W: 4, H: 4,
				Walls: &floorWalls{N: "brick", E: "concrete", S: "brick", W: "brick"}},
			{ID: "b", Name: "B", X: 4, Y: 0, W: 4, H: 4,
				Walls: &floorWalls{N: "brick", E: "brick", S: "brick", W: "concrete"}},
		},
		Doors: []floorDoor{
			{ID: "d1", Room: "a", Side: "e", At: 1.5, Width: 1.0, Material: "solid_wood", State: "closed"},
		},
	}
	ap := reachAPInput{ID: "ap", X: 2, Y: 2, RoomID: "a"}
	// No bounces: reflections are covered in reach_reflect_test.go.
	res := estimateReachBounces(l, []reachAPInput{ap}, 5, nil, nil, 0)
	walls := reachRoomWalls(l)
	lt := lossTable{band: 5}
	if verts := reachVertices(l, walls, lt); len(verts) != 0 {
		t.Fatalf("expected 0 vertices with no openings, got %d", len(verts))
	}
	g := res.Grid
	if g == nil {
		t.Fatal("expected grid")
	}
	for iy := 0; iy < g.Rows; iy++ {
		y := g.Y0 + float64(iy)*g.Step
		for ix := 0; ix < g.Cols; ix++ {
			x := g.X0 + float64(ix)*g.Step
			d := math.Hypot(x-ap.X, y-ap.Y)
			direct := reachP0Five - 10*reachPathLossN*math.Log10(math.Max(d, reachMinMetres)) - pathLossT(ap.X, ap.Y, x, y, walls, lt)
			if direct < -120 {
				direct = -120
			}
			want := math.Round(direct*10) / 10
			got := g.DBM[iy*g.Cols+ix]
			if math.Abs(got-want) > 1e-9 {
				t.Fatalf("cell (%d,%d) at (%.2f,%.2f) = %.1f dBm, want direct %.1f dBm", ix, iy, x, y, got, want)
			}
		}
	}
}

func TestReachFitMeasuresFromTheSameOriginAsTheField(t *testing.T) {
	t.Parallel()
	// AP mounted on the concrete wall between A (its room) and B. A reading in B is behind that wall.
	l := floorLayout{Rooms: []floorRoom{
		{ID: "a", X: 0, Y: 0, W: 4, H: 4, Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
		{ID: "b", X: 4, Y: 0, W: 4, H: 4, Walls: &floorWalls{N: "concrete", E: "concrete", S: "concrete", W: "concrete"}},
	}}
	ap := reachAPInput{ID: "ap", X: 4, Y: 2, RoomID: "a"}
	// Room B centre is 2 m away through one concrete wall: typical model says about -40-6.6-16 = -62.6.
	one := []roomSample{{RoomID: "b", Signals: map[string]float64{"ap": -62.6}}}
	res := estimateReachLinks(l, []reachAPInput{ap}, 5, one, nil)
	if res.APs[0].P0Used < reachP0Five-1 || res.APs[0].P0Used > reachP0Five+1 {
		t.Fatalf("a reading that matches the model must not move P0 (wall behind the AP was skipped): P0=%.1f", res.APs[0].P0Used)
	}
}
