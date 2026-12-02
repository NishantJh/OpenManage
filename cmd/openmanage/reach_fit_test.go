package main

import (
	"math"
	"testing"
)

// fitLayout: a row of rooms along x with brick walls between some of them, so readings have a
// spread of distances and wall counts.
func fitLayout() floorLayout {
	var rooms []floorRoom
	mats := []string{"open", "open", "brick", "open", "concrete", "open", "brick", "open"}
	for i := 0; i < 8; i++ {
		rooms = append(rooms, floorRoom{ID: "r" + string(rune('a'+i)), Name: "R", X: float64(i) * 3, Y: 0, W: 3, H: 3,
			Walls: &floorWalls{N: "open", S: "open", W: mats[i], E: mats[(i+1)%8]}})
	}
	rooms[0].Walls.W, rooms[7].Walls.E = "open", "open"
	return floorLayout{Rooms: rooms}
}

func synth(l floorLayout, ap reachAPInput, band int, m reachModel) []roomSample {
	walls := reachRoomWalls(l)
	lt := lossTable{band: band}
	var out []roomSample
	for _, room := range l.Rooms {
		cx, cy := room.X+room.W/2, room.Y+room.H/2
		d := math.Max(math.Hypot(cx-ap.X, cy-ap.Y), reachMinMetres)
		rssi := m.P0 - 10*m.N*math.Log10(d) - m.K*pathLossT(ap.X, ap.Y, cx, cy, walls, lt)
		out = append(out, roomSample{RoomID: room.ID, Signals: map[string]float64{ap.ID: rssi}})
	}
	return out
}

func TestFitRecoversNAndK(t *testing.T) {
	t.Parallel()
	l := fitLayout()
	ap := reachAPInput{ID: "ap", X: 1.5, Y: 1.5}
	truth := reachModel{P0: reachP0Five + 3, N: 2.8, K: 1.3}
	samples := synth(l, ap, 5, truth)
	walls := reachRoomWalls(l)
	m, info := fitReachLinks(l, walls, []reachAPInput{ap}, lossTable{band: 5}, reachModel{P0: reachP0Five, N: reachPathLossN, K: 1}, samples, nil)
	if info.Level != fitFull {
		t.Fatalf("level %s points %d", info.Level, info.Points)
	}
	if math.Abs(m.N-truth.N)/truth.N > 0.1 || math.Abs(m.K-truth.K)/truth.K > 0.1 {
		t.Fatalf("fit n=%.2f k=%.2f want %.2f %.2f", m.N, m.K, truth.N, truth.K)
	}
	if info.RMSE > 0.5 {
		t.Fatalf("rmse %.2f", info.RMSE)
	}
}

func TestFitLevelsByPointCount(t *testing.T) {
	t.Parallel()
	l := fitLayout()
	ap := reachAPInput{ID: "ap", X: 1.5, Y: 1.5}
	base := reachModel{P0: reachP0Five, N: reachPathLossN, K: 1}
	all := synth(l, ap, 5, reachModel{P0: reachP0Five, N: 2.6, K: 1})
	walls := reachRoomWalls(l)
	for n, want := range map[int]string{0: fitTypical, 1: fitP0, 2: fitP0, 3: fitP0N, 5: fitP0N, 8: fitFull} {
		_, info := fitReachLinks(l, walls, []reachAPInput{ap}, lossTable{band: 5}, base, all[:n], nil)
		if info.Level != want {
			t.Errorf("%d points: level %s want %s", n, info.Level, want)
		}
	}
}

func TestFitBoundsHold(t *testing.T) {
	t.Parallel()
	l := fitLayout()
	ap := reachAPInput{ID: "ap", X: 1.5, Y: 1.5}
	// Absurdly steep decay: n must stop at the bound, P0 within 8 dB.
	samples := synth(l, ap, 5, reachModel{P0: reachP0Five, N: 6, K: 4})
	m, _ := fitReachLinks(l, reachRoomWalls(l), []reachAPInput{ap}, lossTable{band: 5}, reachModel{P0: reachP0Five, N: reachPathLossN, K: 1}, samples, nil)
	if m.N > fitNMax+1e-9 || m.K > fitKMax+1e-9 || math.Abs(m.P0-reachP0Five) > reachNudgeClamp+1e-9 {
		t.Fatalf("out of bounds %+v", m)
	}
}

func TestLossOverridesAndFreeWalls(t *testing.T) {
	t.Parallel()
	l := floorLayout{
		Rooms: []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 38, H: 10, Walls: &floorWalls{N: "open", E: "open", S: "open", W: "open"}}},
		Walls: []freeWall{{ID: "w1", X1: 6, Y1: 0, X2: 6, Y2: 10, Material: "metal"}},
	}
	l.LossOverrides = map[string]lossOverride{"metal": {L24: -3, L5: 100}}
	if err := l.validate(); err != nil {
		t.Fatal(err)
	}
	if l.LossOverrides["metal"].L5 != 40 || l.LossOverrides["metal"].L24 != 0 {
		t.Fatalf("not clamped: %+v", l.LossOverrides["metal"])
	}
	ap := reachAPInput{ID: "ap", X: 3, Y: 5}
	open := l
	open.Walls = nil
	ray := func(l floorLayout) float64 {
		return estimateReachLinks(l, []reachAPInput{ap}, 5, nil, nil).APs[0].Rays["weak"][0]
	}
	if ray(l) >= ray(open) {
		t.Fatalf("free wall did not cut the ray: %.2f vs %.2f", ray(l), ray(open))
	}
	// Override of 0 dB makes the metal wall invisible.
	l.LossOverrides = map[string]lossOverride{"metal": {}}
	if math.Abs(ray(l)-ray(open)) > 0.05 {
		t.Fatalf("zero override still blocks: %.2f vs %.2f", ray(l), ray(open))
	}
	bad := floorLayout{Walls: []freeWall{{ID: "w", X1: 1, Y1: 1, X2: 1.01, Y2: 1, Material: "brick"}}}
	if bad.validate() == nil {
		t.Fatal("short wall accepted")
	}
	bad = floorLayout{LossOverrides: map[string]lossOverride{"steel": {}}}
	if bad.validate() == nil {
		t.Fatal("unknown override accepted")
	}
}

func TestOtherFloorAPs(t *testing.T) {
	t.Parallel()
	full := floorLayout{
		Floors:     []floor{{ID: "g", Name: "Ground", Slab: "wood"}, {ID: "u", Name: "Up"}, {ID: "t", Name: "Top"}},
		Rooms:      []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 30, H: 30, Floor: "u"}},
		Placements: []floorPlacement{{DeviceID: "g1", X: 5, Y: 5, Floor: "g"}, {DeviceID: "u1", X: 5, Y: 5, Floor: "u"}, {DeviceID: "t1", X: 5, Y: 5, Floor: "t"}},
	}
	with := map[string]bool{"g1": true, "u1": true, "t1": true}
	got := otherFloorAPs(full, "u", 5, with)
	if len(got) != 2 {
		t.Fatalf("got %d", len(got))
	}
	for _, ap := range got {
		want := 20.0 // concrete slab of the middle floor
		if ap.ID == "g1" {
			want = 9 // wood slab of the ground floor
		}
		if ap.SlabLoss != want || !ap.OtherFloor {
			t.Errorf("%s slab %.0f want %.0f", ap.ID, ap.SlabLoss, want)
		}
	}
	// A floor above lights this floor less than an AP on it.
	layout, _ := full.onFloor("u")
	res := estimateReachLinks(layout, []reachAPInput{{ID: "u1", X: 5, Y: 5}, got[0]}, 5, nil, nil)
	if res.APs[1].Rays["weak"][0] >= res.APs[0].Rays["weak"][0] || !res.APs[1].OtherFloor {
		t.Fatalf("other-floor AP not weaker: %+v", res.APs)
	}
	if len(otherFloorAPs(full, "g", 5, with)) != 1 {
		t.Fatal("bottom floor has one neighbour")
	}
}
