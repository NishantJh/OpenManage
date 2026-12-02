package main

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestFloorLayoutValidate(t *testing.T) {
	t.Parallel()
	good := floorLayout{
		Rooms:      []floorRoom{{ID: "bed", Name: " Bedroom ", X: 0, Y: 0, W: 4, H: 3}},
		Placements: []floorPlacement{{DeviceID: "11111111-1111-4111-8111-111111111111", X: 2, Y: 1}},
	}
	if err := good.validate(); err != nil || good.Rooms[0].Name != "Bedroom" {
		t.Fatalf("good layout rejected or name not trimmed: %v", err)
	}
	touching := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", W: 4, H: 3}, {ID: "b", Name: "B", X: 4, W: 4, H: 3}, {ID: "c", Name: "C", Y: 3, W: 8, H: 2}}}
	if err := touching.validate(); err != nil {
		t.Fatalf("rooms that only touch were rejected: %v", err)
	}
	empty := floorLayout{}
	if err := empty.validate(); err != nil || empty.Rooms == nil || empty.Placements == nil {
		t.Fatalf("empty layout should normalise to empty lists: %v", err)
	}
	bad := map[string]floorLayout{
		"duplicate room":    {Rooms: []floorRoom{{ID: "a", Name: "A", W: 1, H: 1}, {ID: "a", Name: "B", W: 1, H: 1}}},
		"bad room id":       {Rooms: []floorRoom{{ID: "a b", Name: "A", W: 1, H: 1}}},
		"blank name":        {Rooms: []floorRoom{{ID: "a", Name: "  ", W: 1, H: 1}}},
		"tiny room":         {Rooms: []floorRoom{{ID: "a", Name: "A", W: 0.1, H: 1}}},
		"overlapping rooms": {Rooms: []floorRoom{{ID: "a", Name: "A", W: 4, H: 3}, {ID: "b", Name: "B", X: 3, Y: 1, W: 4, H: 3}}},
		"far room":          {Rooms: []floorRoom{{ID: "a", Name: "A", X: 9999, W: 1, H: 1}}},
		"bad device":        {Placements: []floorPlacement{{DeviceID: "nope"}}},
		"dup placement": {Placements: []floorPlacement{
			{DeviceID: "11111111-1111-4111-8111-111111111111"}, {DeviceID: "11111111-1111-4111-8111-111111111111"}}},
		"negative placement": {Placements: []floorPlacement{{DeviceID: "11111111-1111-4111-8111-111111111111", X: -1}}},
	}
	for name, l := range bad {
		if err := l.validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestFloorWallsValidate(t *testing.T) {
	t.Parallel()
	good := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", W: 4, H: 3,
		Walls: &floorWalls{N: "brick", E: "glass", S: "open", W: "concrete"}}}}
	if err := good.validate(); err != nil {
		t.Fatalf("known wall materials rejected: %v", err)
	}
	if got := wallLoss(good.Rooms[0].Walls.material("n"), 5); got != 10 {
		t.Fatalf("brick loss at 5 GHz = %v, want 10", got)
	}
	if got := wallLoss(good.Rooms[0].Walls.material("n"), 24); got != 6 {
		t.Fatalf("brick loss at 2.4 GHz = %v, want 6", got)
	}
	// A side with no material is drywall.
	if got := good.Rooms[0].Walls.material("s"); got != "open" {
		t.Fatalf("open side = %q", got)
	}
	plain := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", W: 4, H: 3}}}
	if err := plain.validate(); err != nil {
		t.Fatalf("room without walls rejected: %v", err)
	}
	if got := plain.Rooms[0].Walls.material("n"); got != "drywall" {
		t.Fatalf("missing walls should read as drywall, got %q", got)
	}
	// All-drywall sides are dropped so an untouched plan keeps its saved JSON.
	blank := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", W: 4, H: 3,
		Walls: &floorWalls{N: "", E: "", S: "", W: ""}}}}
	if err := blank.validate(); err != nil {
		t.Fatalf("empty walls rejected: %v", err)
	}
	if blank.Rooms[0].Walls != nil {
		t.Fatal("all-empty walls should be dropped")
	}
	bad := map[string]floorWalls{
		"unknown north": {N: "titanium"},
		"unknown west":  {W: "Drywall"},
	}
	for name, walls := range bad {
		l := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", W: 4, H: 3, Walls: &walls}}}
		if err := l.validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestFloorLayoutOldJSONKeepsWallsAbsent(t *testing.T) {
	t.Parallel()
	const old = `{"rooms":[{"id":"a","name":"A","x":0,"y":0,"w":4,"h":3}],"placements":[]}`
	var l floorLayout
	if err := json.Unmarshal([]byte(old), &l); err != nil {
		t.Fatal(err)
	}
	if err := l.validate(); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "walls") || strings.Contains(string(out), "default_wall") {
		t.Fatalf("old plan gained a walls or default_wall field: %s", out)
	}
}

func TestFloorLayoutDefaultWallValidate(t *testing.T) {
	t.Parallel()
	for _, m := range wallMaterials {
		l := floorLayout{DefaultWall: m.Name}
		if err := l.validate(); err != nil {
			t.Errorf("known default wall %q rejected: %v", m.Name, err)
		}
	}
	for _, bad := range []string{"titanium", "Drywall", "stone"} {
		l := floorLayout{DefaultWall: bad}
		if err := l.validate(); err == nil {
			t.Errorf("default_wall %q: expected error", bad)
		}
	}
}

func TestFloorLayoutFloors(t *testing.T) {
	t.Parallel()
	good := floorLayout{
		Floors: []floor{{ID: "ground", Name: " Ground "}, {ID: "first", Name: "First"}},
		Rooms: []floorRoom{
			{ID: "a", Name: "A", W: 4, H: 4, Floor: "ground"},
			{ID: "b", Name: "B", W: 4, H: 4, Floor: "first"},
			// The same rectangle on another floor is allowed.
			{ID: "c", Name: "C", W: 4, H: 4, Floor: "first"},
		},
	}
	good.Rooms[2].X = 4
	if err := good.validate(); err != nil {
		t.Fatalf("valid floors rejected: %v", err)
	}
	if good.Floors[0].Name != "Ground" {
		t.Fatalf("floor name not trimmed: %q", good.Floors[0].Name)
	}
	// Rooms without a floor belong to the first one, so this overlaps room a.
	missing := floorLayout{
		Floors: []floor{{ID: "ground", Name: "Ground"}},
		Rooms:  []floorRoom{{ID: "a", Name: "A", W: 4, H: 4}, {ID: "b", Name: "B", X: 2, W: 4, H: 4}},
	}
	if err := missing.validate(); err == nil {
		t.Fatal("overlap on the first floor with a missing floor field was accepted")
	}
	bad := map[string]floorLayout{
		"duplicate floor": {Floors: []floor{{ID: "a", Name: "A"}, {ID: "a", Name: "B"}}},
		"blank floor":     {Floors: []floor{{ID: "a", Name: " "}}},
		"bad floor id":    {Floors: []floor{{ID: "a b", Name: "A"}}},
		"seven floors": {Floors: []floor{
			{ID: "1", Name: "1"}, {ID: "2", Name: "2"}, {ID: "3", Name: "3"}, {ID: "4", Name: "4"},
			{ID: "5", Name: "5"}, {ID: "6", Name: "6"}, {ID: "7", Name: "7"},
		}},
		"unknown room floor": {Floors: []floor{{ID: "a", Name: "A"}},
			Rooms: []floorRoom{{ID: "r", Name: "R", W: 1, H: 1, Floor: "nope"}}},
		"unknown placement floor": {Floors: []floor{{ID: "a", Name: "A"}},
			Placements: []floorPlacement{{DeviceID: "11111111-1111-4111-8111-111111111111", Floor: "nope"}}},
		"floor without floors": {Rooms: []floorRoom{{ID: "r", Name: "R", W: 1, H: 1, Floor: "ground"}}},
	}
	for name, l := range bad {
		if err := l.validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestFloorLayoutOnFloor(t *testing.T) {
	t.Parallel()
	l := floorLayout{
		Floors: []floor{{ID: "ground", Name: "Ground"}, {ID: "first", Name: "First"}},
		Rooms: []floorRoom{
			{ID: "a", Name: "A", W: 4, H: 4},
			{ID: "b", Name: "B", W: 4, H: 4, Floor: "first"},
		},
		Placements: []floorPlacement{
			{DeviceID: "11111111-1111-4111-8111-111111111111", X: 1, Y: 1},
			{DeviceID: "22222222-2222-4222-8222-222222222222", X: 2, Y: 2, Floor: "first"},
		},
	}
	first, err := l.onFloor("first")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Rooms) != 1 || first.Rooms[0].ID != "b" || len(first.Placements) != 1 {
		t.Fatalf("first floor = %+v", first)
	}
	ground, err := l.onFloor("")
	if err != nil {
		t.Fatal(err)
	}
	if len(ground.Rooms) != 1 || ground.Rooms[0].ID != "a" || len(ground.Placements) != 1 {
		t.Fatalf("default floor = %+v", ground)
	}
	if _, err := l.onFloor("attic"); err == nil {
		t.Fatal("unknown floor accepted")
	}
	// A plan with no floors list has one unnamed Ground floor.
	plain := floorLayout{Rooms: []floorRoom{{ID: "a", Name: "A", W: 4, H: 4}}}
	if out, err := plain.onFloor(""); err != nil || len(out.Rooms) != 1 {
		t.Fatalf("plain plan default floor = %+v, %v", out, err)
	}
	if _, err := plain.onFloor("first"); err == nil {
		t.Fatal("floor on a plan without floors accepted")
	}
}

func TestFloorLayoutOldJSONKeepsFloorsAbsent(t *testing.T) {
	t.Parallel()
	const old = `{"rooms":[{"id":"a","name":"A","x":0,"y":0,"w":4,"h":3}],"placements":[]}`
	var l floorLayout
	if err := json.Unmarshal([]byte(old), &l); err != nil {
		t.Fatal(err)
	}
	if err := l.validate(); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "floors") || strings.Contains(string(out), `"floor"`) {
		t.Fatalf("old plan gained a floor field: %s", out)
	}
}

func TestFloorLayoutImageValidate(t *testing.T) {
	t.Parallel()
	ok := floorLayout{Image: &floorImage{X: 1, Y: 2, WidthM: 20}}
	if err := ok.validate(); err != nil {
		t.Fatalf("valid image placement rejected: %v", err)
	}
	for name, img := range map[string]floorImage{
		"tiny":     {WidthM: 0.1},
		"huge":     {WidthM: 9999},
		"negative": {X: -1, WidthM: 5},
		"far":      {Y: 9999, WidthM: 5},
	} {
		l := floorLayout{Image: &img}
		if err := l.validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestFloorLayoutDoorsValidate(t *testing.T) {
	t.Parallel()
	good := floorLayout{
		Floors: []floor{{ID: "g", Name: "Ground"}, {ID: "f", Name: "First"}},
		Rooms: []floorRoom{
			{ID: "r1", Name: "Living", X: 0, Y: 0, W: 6, H: 4, Floor: "g"},
			{ID: "r2", Name: "Bed", X: 0, Y: 0, W: 4, H: 4, Floor: "f"},
		},
		Doors: []floorDoor{
			{ID: "d1", Room: "r1", Side: "e", At: 1.5, Width: 0.9, Kind: "doorway", Floor: "g"},
			{ID: "d2", Room: "r1", Side: "n", At: 0, Width: 1.2, Kind: "glass"},
			{ID: "d3", Room: "r2", Side: "s", At: 1, Width: 0.9, Kind: "door", Floor: "f"},
		},
	}
	if err := good.validate(); err != nil {
		t.Fatalf("valid doors rejected: %v", err)
	}
	ground, err := good.onFloor("g")
	if err != nil || len(ground.Doors) != 2 {
		t.Fatalf("ground doors = %+v, err=%v", ground.Doors, err)
	}
	first, err := good.onFloor("f")
	if err != nil || len(first.Doors) != 1 || first.Doors[0].ID != "d3" {
		t.Fatalf("first doors = %+v, err=%v", first.Doors, err)
	}

	bad := map[string]floorLayout{
		"bad id": {
			Rooms: []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4}},
			Doors: []floorDoor{{ID: "bad id", Room: "r1", Side: "e", At: 1, Width: 0.9, Kind: "door"}},
		},
		"dup id": {
			Rooms: []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4}},
			Doors: []floorDoor{
				{ID: "d1", Room: "r1", Side: "e", At: 0, Width: 0.9, Kind: "door"},
				{ID: "d1", Room: "r1", Side: "w", At: 0, Width: 0.9, Kind: "door"},
			},
		},
		"unknown room": {
			Rooms: []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4}},
			Doors: []floorDoor{{ID: "d1", Room: "nope", Side: "e", At: 1, Width: 0.9, Kind: "door"}},
		},
		"bad side": {
			Rooms: []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4}},
			Doors: []floorDoor{{ID: "d1", Room: "r1", Side: "top", At: 1, Width: 0.9, Kind: "door"}},
		},
		"bad kind": {
			Rooms: []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4}},
			Doors: []floorDoor{{ID: "d1", Room: "r1", Side: "e", At: 1, Width: 0.9, Kind: "steel"}},
		},
		"floor mismatch": {
			Floors: []floor{{ID: "g", Name: "Ground"}, {ID: "f", Name: "First"}},
			Rooms:  []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4, Floor: "g"}},
			Doors:  []floorDoor{{ID: "d1", Room: "r1", Side: "e", At: 1, Width: 0.9, Kind: "door", Floor: "f"}},
		},
		"unknown floor": {
			Floors: []floor{{ID: "g", Name: "Ground"}},
			Rooms:  []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4, Floor: "g"}},
			Doors:  []floorDoor{{ID: "d1", Room: "r1", Side: "e", At: 1, Width: 0.9, Kind: "door", Floor: "nope"}},
		},
		"negative at": {
			Rooms: []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4}},
			Doors: []floorDoor{{ID: "d1", Room: "r1", Side: "e", At: -0.1, Width: 0.9, Kind: "door"}},
		},
		"too narrow": {
			Rooms: []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4}},
			Doors: []floorDoor{{ID: "d1", Room: "r1", Side: "e", At: 1, Width: 0.1, Kind: "door"}},
		},
		"past wall end": {
			Rooms: []floorRoom{{ID: "r1", Name: "A", W: 4, H: 4}},
			Doors: []floorDoor{{ID: "d1", Room: "r1", Side: "e", At: 3.5, Width: 0.9, Kind: "door"}},
		},
	}
	for name, l := range bad {
		if err := l.validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestFloorLayoutOldJSONKeepsDoorsAbsent(t *testing.T) {
	t.Parallel()
	const old = `{"rooms":[{"id":"a","name":"A","x":0,"y":0,"w":4,"h":3}],"placements":[]}`
	var l floorLayout
	if err := json.Unmarshal([]byte(old), &l); err != nil {
		t.Fatal(err)
	}
	if err := l.validate(); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "doors") {
		t.Fatalf("old plan gained a doors field: %s", out)
	}
}

func TestFloorLayoutGroupsValidate(t *testing.T) {
	t.Parallel()
	// Valid L-shaped room (two edge-touching parts on the same floor) and 3-part U-shape:
	goodL := floorLayout{Rooms: []floorRoom{
		{ID: "r1", Name: "Living room", X: 0, Y: 0, W: 6, H: 4, Group: "living"},
		{ID: "r2", Name: "Living room", X: 0, Y: 4, W: 3.5, H: 3, Group: "living"},
	}}
	if err := goodL.validate(); err != nil {
		t.Fatalf("valid L-shaped room rejected: %v", err)
	}
	goodU := floorLayout{Rooms: []floorRoom{
		{ID: "r1", Name: "Hall", X: 0, Y: 0, W: 2, H: 6, Group: "u"},
		{ID: "r2", Name: "Hall", X: 2, Y: 4, W: 4, H: 2, Group: "u"},
		{ID: "r3", Name: "Hall", X: 6, Y: 0, W: 2, H: 6, Group: "u"},
	}}
	if err := goodU.validate(); err != nil {
		t.Fatalf("valid 3-part U-room rejected: %v", err)
	}

	// Singleton group clears cleanly without error.
	single := floorLayout{Rooms: []floorRoom{{ID: "r1", Name: "Solo", X: 0, Y: 0, W: 4, H: 4, Group: "g1"}}}
	if err := single.validate(); err != nil || single.Rooms[0].Group != "" {
		t.Fatalf("singleton group = %+v, err=%v", single.Rooms[0], err)
	}

	// Doors on exposed outer part of an L-shaped room stay valid.
	outerDoor := floorLayout{
		Rooms: goodL.Rooms,
		Doors: []floorDoor{{ID: "d1", Room: "r1", Side: "s", At: 4, Width: 0.9, Kind: "door"}},
	}
	if err := outerDoor.validate(); err != nil {
		t.Fatalf("outer door on L-shaped room rejected: %v", err)
	}

	bad := map[string]floorLayout{
		"non-touching gap": {Rooms: []floorRoom{
			{ID: "r1", Name: "A", X: 0, Y: 0, W: 4, H: 4, Group: "g"},
			{ID: "r2", Name: "A", X: 5, Y: 0, W: 4, H: 4, Group: "g"},
		}},
		"corner only": {Rooms: []floorRoom{
			{ID: "r1", Name: "A", X: 0, Y: 0, W: 4, H: 4, Group: "g"},
			{ID: "r2", Name: "A", X: 4, Y: 4, W: 4, H: 4, Group: "g"},
		}},
		"different floors": {
			Floors: []floor{{ID: "g", Name: "Ground"}, {ID: "f", Name: "First"}},
			Rooms: []floorRoom{
				{ID: "r1", Name: "A", X: 0, Y: 0, W: 4, H: 4, Floor: "g", Group: "grp"},
				{ID: "r2", Name: "A", X: 4, Y: 0, W: 4, H: 4, Floor: "f", Group: "grp"},
			},
		},
		"bad group id": {Rooms: []floorRoom{
			{ID: "r1", Name: "A", X: 0, Y: 0, W: 4, H: 4, Group: "bad id"},
		}},
		"door on open join": {
			Rooms: goodL.Rooms,
			Doors: []floorDoor{{ID: "d1", Room: "r2", Side: "n", At: 1, Width: 0.9, Kind: "door"}},
		},
	}
	for name, l := range bad {
		if err := l.validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestFloorLayoutOldJSONKeepsGroupAbsent(t *testing.T) {
	t.Parallel()
	const old = `{"rooms":[{"id":"a","name":"A","x":0,"y":0,"w":4,"h":3}],"placements":[]}`
	var l floorLayout
	if err := json.Unmarshal([]byte(old), &l); err != nil {
		t.Fatal(err)
	}
	if err := l.validate(); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "group") {
		t.Fatalf("old plan gained a group field: %s", out)
	}
}

func TestFloorLayoutDoorBoundsAndGroupLookup(t *testing.T) {
	t.Parallel()
	// Door NaN / Inf and > floorPlanMaxDoors rejections.
	nanDoor := floorLayout{
		Rooms: []floorRoom{{ID: "r1", Name: "Hall", X: 0, Y: 0, W: 4, H: 4}},
		Doors: []floorDoor{{ID: "d1", Room: "r1", Side: "n", At: math.NaN(), Width: 0.9, Kind: "door"}},
	}
	if err := nanDoor.validate(); err == nil {
		t.Fatal("expected NaN door offset to fail validation")
	}
	infDoor := floorLayout{
		Rooms: []floorRoom{{ID: "r1", Name: "Hall", X: 0, Y: 0, W: 4, H: 4}},
		Doors: []floorDoor{{ID: "d1", Room: "r1", Side: "n", At: 0, Width: math.Inf(1), Kind: "door"}},
	}
	if err := infDoor.validate(); err == nil {
		t.Fatal("expected Inf door width to fail validation")
	}
	tooMany := floorLayout{Rooms: []floorRoom{{ID: "r1", Name: "Hall", X: 0, Y: 0, W: 10, H: 10}}}
	for i := 0; i <= floorPlanMaxDoors; i++ {
		tooMany.Doors = append(tooMany.Doors, floorDoor{
			ID: "d" + string(rune('a'+i%26)) + string(rune('0'+i/26)), Room: "r1", Side: "n", At: 0, Width: 0.5, Kind: "door",
		})
	}
	if err := tooMany.validate(); err == nil {
		t.Fatal("expected > floorPlanMaxDoors to fail validation")
	}

	// Canonical lookup resolves both wing and primary IDs of a joined group.
	joined := floorLayout{
		Rooms: []floorRoom{
			{ID: "wing", Name: "Living room", X: 0, Y: 4, W: 3, H: 3, Group: "liv"},
			{ID: "main", Name: "Living room", X: 0, Y: 0, W: 6, H: 4, Group: "liv"},
		},
	}
	if c, ok := joined.canonicalRoom("wing"); !ok || c.ID != "main" {
		t.Fatalf("canonicalRoom(wing) = %+v, ok=%v; want main", c, ok)
	}
}
