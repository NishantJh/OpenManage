package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// The floor plan is a single drawn layout (metres): rooms and where each access point
// sits. It is data for the UI only and never changes device configuration.
const (
	floorPlanBodyLimit = 64 * 1024
	floorPlanMaxRooms  = 60
	floorPlanMaxDoors  = 200
	floorPlanMaxFree   = 300
	floorPlanMaxFloors = 6
	floorPlanMaxExtent = 500.0
	floorDoorMinWidth  = 0.3
)

var roomIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// floor names one storey. Plans without a floors list read as one floor called Ground, so old
// documents need no migration and their saved JSON does not change until a floor is added.
type floor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Slab is the floor between this storey and the one above: concrete (default) or wood.
	Slab string `json:"slab,omitempty"`
}

// slabLoss is the loss in dB of a floor slab at 2.4 GHz and 5 GHz (WD6).
func slabLoss(slab string, band int) float64 {
	if slab == "wood" {
		if band == 24 {
			return 6
		}
		return 9
	}
	if band == 24 {
		return 15
	}
	return 20
}

// lossOverride replaces a material's table loss for both bands (expert setting, WD5).
type lossOverride struct {
	L24 float64 `json:"l24"`
	L5  float64 `json:"l5"`
}

func (o lossOverride) forBand(band int) float64 {
	if band == 24 {
		return o.L24
	}
	return o.L5
}

// freeWall is a wall line that is not a room edge (WD5).
type freeWall struct {
	ID       string  `json:"id"`
	Floor    string  `json:"floor,omitempty"`
	X1       float64 `json:"x1"`
	Y1       float64 `json:"y1"`
	X2       float64 `json:"x2"`
	Y2       float64 `json:"y2"`
	Material string  `json:"material"`
}

type floorRoom struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	X     float64     `json:"x"`
	Y     float64     `json:"y"`
	W     float64     `json:"w"`
	H     float64     `json:"h"`
	Floor string      `json:"floor,omitempty"`
	Group string      `json:"group,omitempty"`
	Walls *floorWalls `json:"walls,omitempty"`
}

// floorWalls is the material of each room side (north, east, south, west). An empty side is
// drywall, and a room with no walls field reads the same way, so old plans need no migration.
type floorWalls struct {
	N string `json:"n,omitempty"`
	E string `json:"e,omitempty"`
	S string `json:"s,omitempty"`
	W string `json:"w,omitempty"`
}

// wallMaterials lists the wall types with their typical loss in dB when a signal crosses one,
// at 2.4 GHz and 5 GHz. The web UI mirrors the names and labels; these numbers never reach it.
var wallMaterials = []struct {
	Name   string
	Loss24 float64
	Loss5  float64
}{
	{"open", 0, 0},
	{"glass", 2, 3},
	{"drywall", 3, 5},
	{"wood", 4, 6},
	{"brick", 6, 10},
	{"concrete", 10, 16},
	{"coated_glass", 10, 18},
	{"metal", 20, 30},
}

func wallMaterialKnown(name string) bool {
	for _, m := range wallMaterials {
		if m.Name == name {
			return true
		}
	}
	return false
}

// material names the material of one side; an empty or nil entry is drywall.
func (w *floorWalls) material(side string) string {
	var name string
	if w != nil {
		switch side {
		case "n":
			name = w.N
		case "e":
			name = w.E
		case "s":
			name = w.S
		case "w":
			name = w.W
		}
	}
	if name == "" {
		return "drywall"
	}
	return name
}

func (w *floorWalls) empty() bool {
	return w == nil || w.N == "" && w.E == "" && w.S == "" && w.W == ""
}

// validate rejects an unknown material on write. Empty sides are drywall and are dropped, so a
// room that never had its walls edited keeps the same saved JSON.
func (w *floorWalls) validate() error {
	for _, name := range []string{w.N, w.E, w.S, w.W} {
		if name == "" {
			continue
		}
		if !wallMaterialKnown(name) {
			return errors.New("unknown wall material")
		}
	}
	return nil
}

type floorPlacement struct {
	DeviceID string  `json:"device_id"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Floor    string  `json:"floor,omitempty"`
	RoomID   string  `json:"room_id,omitempty"`
}

// floorDoor is an opening in one room wall. Material and State say what it is made of and
// whether it is open now (an open door is a doorway, 0 dB). Kind is the older single field
// (doorway, door, glass) and is still read when Material is empty, so old plans need no migration.
// At is the start offset in metres along that side (left->right on n/s, top->bottom on e/w).
type floorDoor struct {
	ID       string  `json:"id"`
	Room     string  `json:"room"`
	Side     string  `json:"side"`
	At       float64 `json:"at"`
	Width    float64 `json:"width"`
	Kind     string  `json:"kind,omitempty"`
	Material string  `json:"material,omitempty"`
	State    string  `json:"state,omitempty"`
	Floor    string  `json:"floor,omitempty"`
}

// doorMaterials: loss in dB when the door is shut, at 2.4 GHz and 5 GHz. An open door is 0 dB.
var doorMaterials = []struct {
	Name   string
	Loss24 float64
	Loss5  float64
}{
	{"none", 0, 0},
	{"wood", 3, 4},
	{"solid_wood", 5, 7},
	{"glass", 2, 3},
	{"metal", 12, 18},
}

func doorMaterialKnown(name string) bool {
	for _, m := range doorMaterials {
		if m.Name == name {
			return true
		}
	}
	return false
}

// resolved returns the door's material and state, mapping the older kind field:
// doorway -> none+open, door -> wood+closed, glass -> glass+closed. A material with no state is closed.
func (d floorDoor) resolved() (material, state string) {
	if d.Material != "" {
		state = d.State
		if state == "" {
			state = "closed"
		}
		return d.Material, state
	}
	switch d.Kind {
	case "doorway":
		return "none", "open"
	case "door":
		return "wood", "closed"
	case "glass":
		return "glass", "closed"
	}
	return "", ""
}

func (d floorDoor) valid() bool {
	if d.Material == "" {
		return d.Kind == "doorway" || d.Kind == "door" || d.Kind == "glass"
	}
	return doorMaterialKnown(d.Material) && (d.State == "" || d.State == "open" || d.State == "closed")
}

// doorLoss is the loss of a door in the given state (0 when open or none).
func doorLoss(material, state string, band int) (float64, bool) {
	if state == "open" {
		return 0, doorMaterialKnown(material)
	}
	for _, m := range doorMaterials {
		if m.Name == material {
			if band == 24 {
				return m.Loss24, true
			}
			return m.Loss5, true
		}
	}
	return 0, false
}

type floorLayout struct {
	Floors     []floor          `json:"floors,omitempty"`
	Rooms      []floorRoom      `json:"rooms"`
	Placements []floorPlacement `json:"placements"`
	Doors      []floorDoor      `json:"doors,omitempty"`
	Walls      []freeWall       `json:"walls,omitempty"`
	// LossOverrides replaces table losses by material (wall names, or "door:<material>").
	LossOverrides map[string]lossOverride `json:"loss_overrides,omitempty"`
	Image         *floorImage             `json:"image,omitempty"`
	DefaultWall   string                  `json:"default_wall,omitempty"`
}

// firstFloorID is the floor a room or placement with no floor belongs to. An old plan with no
// floors list reads as one unnamed Ground floor.
func (l floorLayout) firstFloorID() string {
	if len(l.Floors) == 0 {
		return ""
	}
	return l.Floors[0].ID
}

func (l floorLayout) floorOf(id string) string {
	if id != "" {
		return id
	}
	return l.firstFloorID()
}

// onFloor returns a copy of the layout with only the rooms and placements of one floor. An empty
// id means the first floor. Reach estimates use this so an access point only draws on its floor.
func (l floorLayout) onFloor(id string) (floorLayout, error) {
	if id == "" {
		id = l.firstFloorID()
	} else if len(l.Floors) == 0 {
		return floorLayout{}, errors.New("unknown floor")
	}
	if id != "" {
		known := false
		for _, f := range l.Floors {
			if f.ID == id {
				known = true
				break
			}
		}
		if !known {
			return floorLayout{}, errors.New("unknown floor")
		}
	}
	out := l
	out.Rooms = []floorRoom{}
	out.Placements = []floorPlacement{}
	out.Doors = nil
	out.Walls = nil
	for _, w := range l.Walls {
		if l.floorOf(w.Floor) == id {
			out.Walls = append(out.Walls, w)
		}
	}
	roomFloor := make(map[string]string, len(l.Rooms))
	for _, r := range l.Rooms {
		roomFloor[r.ID] = r.Floor
		if l.floorOf(r.Floor) == id {
			out.Rooms = append(out.Rooms, r)
		}
	}
	for _, p := range l.Placements {
		if l.floorOf(p.Floor) == id {
			out.Placements = append(out.Placements, p)
		}
	}
	for _, d := range l.Doors {
		df := d.Floor
		if df == "" {
			df = roomFloor[d.Room]
		}
		if l.floorOf(df) == id {
			out.Doors = append(out.Doors, d)
		}
	}
	return out, nil
}

// logicalRoom collapses rooms sharing a non-empty Group into one logical room, using the
// largest part (by area, tie-breaking by slice order) as the canonical ID and name.
type logicalRoom struct {
	Canonical floorRoom
	Members   []floorRoom
}

func (l floorLayout) logicalRooms() []logicalRoom {
	var out []logicalRoom
	byGroup := map[string]int{}
	for _, r := range l.Rooms {
		if r.Group == "" {
			out = append(out, logicalRoom{Canonical: r, Members: []floorRoom{r}})
			continue
		}
		key := l.floorOf(r.Floor) + "\x00" + r.Group
		idx, ok := byGroup[key]
		if !ok {
			byGroup[key] = len(out)
			out = append(out, logicalRoom{Canonical: r, Members: []floorRoom{r}})
			continue
		}
		g := &out[idx]
		g.Members = append(g.Members, r)
		if r.W*r.H > g.Canonical.W*g.Canonical.H {
			g.Canonical = r
		}
	}
	return out
}

func (l floorLayout) canonicalRoom(id string) (floorRoom, bool) {
	for _, lr := range l.logicalRooms() {
		for _, m := range lr.Members {
			if m.ID == id {
				return lr.Canonical, true
			}
		}
	}
	return floorRoom{}, false
}

// overlaps reports whether two rooms share floor area; rooms that only touch are fine.
func (r floorRoom) overlaps(o floorRoom) bool {
	const eps = 0.01
	return r.X < o.X+o.W-eps && r.X+r.W > o.X+eps && r.Y < o.Y+o.H-eps && r.Y+r.H > o.Y+eps
}

func inExtent(v float64) bool { return v >= 0 && v <= floorPlanMaxExtent }

func (l *floorLayout) validate() error {
	if l.Rooms == nil {
		l.Rooms = []floorRoom{}
	}
	if l.Placements == nil {
		l.Placements = []floorPlacement{}
	}
	if l.Image != nil {
		if err := l.Image.validate(); err != nil {
			return err
		}
	}
	if l.DefaultWall != "" && !wallMaterialKnown(l.DefaultWall) {
		return errors.New("unknown default wall material")
	}
	if len(l.Floors) > floorPlanMaxFloors {
		return fmt.Errorf("at most %d floors", floorPlanMaxFloors)
	}
	floorIDs := map[string]bool{}
	for i := range l.Floors {
		f := &l.Floors[i]
		f.Name = strings.TrimSpace(f.Name)
		if !roomIDPattern.MatchString(f.ID) || floorIDs[f.ID] {
			return errors.New("floor IDs must be unique short identifiers")
		}
		floorIDs[f.ID] = true
		if f.Name == "" || len(f.Name) > 60 {
			return errors.New("floor names must be 1-60 characters")
		}
		if f.Slab != "" && f.Slab != "concrete" && f.Slab != "wood" {
			return errors.New("floor slab must be concrete or wood")
		}
	}
	if len(l.Floors) == 0 {
		l.Floors = nil
	}
	if len(l.Rooms) > floorPlanMaxRooms {
		return fmt.Errorf("at most %d rooms", floorPlanMaxRooms)
	}
	ids := map[string]bool{}
	for i := range l.Rooms {
		r := &l.Rooms[i]
		r.Name = strings.TrimSpace(r.Name)
		if !roomIDPattern.MatchString(r.ID) || ids[r.ID] {
			return errors.New("room IDs must be unique short identifiers")
		}
		ids[r.ID] = true
		if r.Name == "" || len(r.Name) > 60 {
			return errors.New("room names must be 1-60 characters")
		}
		if r.Floor != "" && !floorIDs[r.Floor] {
			return errors.New("room refers to an unknown floor")
		}
		if r.Group != "" && !roomIDPattern.MatchString(r.Group) {
			return errors.New("room group IDs must be short identifiers")
		}
		if !inExtent(r.X) || !inExtent(r.Y) || r.W < 0.5 || r.H < 0.5 || r.W > floorPlanMaxExtent || r.H > floorPlanMaxExtent {
			return errors.New("room position or size is out of range")
		}
		if r.Walls != nil {
			if err := r.Walls.validate(); err != nil {
				return err
			}
			if r.Walls.empty() {
				r.Walls = nil
			}
		}
	}
	for i := range l.Rooms {
		for j := i + 1; j < len(l.Rooms); j++ {
			if l.floorOf(l.Rooms[i].Floor) == l.floorOf(l.Rooms[j].Floor) &&
				l.Rooms[i].overlaps(l.Rooms[j]) {
				return errors.New("rooms must not overlap")
			}
		}
	}
	// Grouped rooms must be on the same floor and form a single edge-connected component.
	groupIdx := map[string][]int{}
	for i := range l.Rooms {
		if g := l.Rooms[i].Group; g != "" {
			groupIdx[g] = append(groupIdx[g], i)
		}
	}
	for _, idxs := range groupIdx {
		if len(idxs) == 1 {
			l.Rooms[idxs[0]].Group = ""
			continue
		}
		fl := l.floorOf(l.Rooms[idxs[0]].Floor)
		for _, idx := range idxs[1:] {
			if l.floorOf(l.Rooms[idx].Floor) != fl {
				return errors.New("grouped rooms must be on the same floor")
			}
		}
		seenPart := make([]bool, len(idxs))
		queue := []int{0}
		seenPart[0] = true
		visited := 0
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			visited++
			for next := range idxs {
				if seenPart[next] {
					continue
				}
				if _, ok := sharedRoomEdge(l.Rooms[idxs[cur]], l.Rooms[idxs[next]]); ok {
					seenPart[next] = true
					queue = append(queue, next)
				}
			}
		}
		if visited != len(idxs) {
			return errors.New("grouped rooms must touch along a shared edge")
		}
	}
	if len(l.Placements) > 200 {
		return errors.New("too many placements")
	}
	seen := map[string]bool{}
	for i := range l.Placements {
		p := &l.Placements[i]
		if !validUUID(p.DeviceID) || seen[p.DeviceID] {
			return errors.New("placements need a unique device ID")
		}
		seen[p.DeviceID] = true
		if !inExtent(p.X) || !inExtent(p.Y) {
			return errors.New("placement is out of range")
		}
		if p.Floor != "" && !floorIDs[p.Floor] {
			return errors.New("placement refers to an unknown floor")
		}
		if p.RoomID != "" && !ids[p.RoomID] {
			p.RoomID = ""
		}
	}
	if err := l.validateWallExtras(floorIDs); err != nil {
		return err
	}
	if len(l.Doors) > floorPlanMaxDoors {
		return fmt.Errorf("at most %d doors", floorPlanMaxDoors)
	}
	if len(l.Doors) == 0 {
		l.Doors = nil
	} else {
		roomByID := make(map[string]floorRoom, len(l.Rooms))
		for _, r := range l.Rooms {
			roomByID[r.ID] = r
		}
		doorIDs := map[string]bool{}
		for _, d := range l.Doors {
			if !roomIDPattern.MatchString(d.ID) || doorIDs[d.ID] {
				return errors.New("door IDs must be unique short identifiers")
			}
			doorIDs[d.ID] = true
			room, ok := roomByID[d.Room]
			if !ok {
				return errors.New("door refers to an unknown room")
			}
			if d.Side != "n" && d.Side != "e" && d.Side != "s" && d.Side != "w" {
				return errors.New("door side must be n, e, s, or w")
			}
			if !d.valid() {
				return errors.New("unknown door material or state")
			}
			if d.Floor != "" {
				if !floorIDs[d.Floor] {
					return errors.New("door refers to an unknown floor")
				}
				if l.floorOf(d.Floor) != l.floorOf(room.Floor) {
					return errors.New("door floor must match its room's floor")
				}
			}
			sideLen := room.W
			if d.Side == "e" || d.Side == "w" {
				sideLen = room.H
			}
			if math.IsNaN(d.At) || math.IsInf(d.At, 0) || math.IsNaN(d.Width) || math.IsInf(d.Width, 0) ||
				d.Width < floorDoorMinWidth || d.At < 0 || d.At+d.Width > sideLen+1e-6 {
				return errors.New("door position or width is out of range")
			}
			// Reject a door that sits entirely inside an open same-group join (where there is no wall).
			if room.Group != "" {
				dLo := room.X + d.At
				if d.Side == "e" || d.Side == "w" {
					dLo = room.Y + d.At
				}
				rem := []wallSpan{{dLo, dLo + d.Width}}
				for _, other := range l.Rooms {
					if other.ID == room.ID || other.Group != room.Group || l.floorOf(other.Floor) != l.floorOf(room.Floor) {
						continue
					}
					if m, ok := sharedRoomEdge(room, other); ok && m.sideA == d.Side {
						rem = subtractWallSpan(rem, m.lo, m.hi)
					}
				}
				if len(rem) == 0 {
					return errors.New("door cannot sit inside an open join between grouped rooms")
				}
			}
		}
	}
	return nil
}

type floorPlanResponse struct {
	floorLayout
	RoomHints []roomPresenceHint `json:"room_hints,omitempty"`
	UpdatedAt time.Time          `json:"updated_at"`
}

func (a *app) getFloorPlan(w http.ResponseWriter, r *http.Request) {
	var raw []byte
	var resp floorPlanResponse
	if err := a.db.QueryRow(r.Context(), `SELECT layout, updated_at FROM floor_plan WHERE id=TRUE`).Scan(&raw, &resp.UpdatedAt); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load floor plan")
		return
	}
	if err := json.Unmarshal(raw, &resp.floorLayout); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load floor plan")
		return
	}
	_ = resp.floorLayout.validate()
	if err := fillImage(r.Context(), a.db, &resp.floorLayout); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load floor plan")
		return
	}
	if hints, err := a.loadRoomPresenceHints(r.Context(), resp.floorLayout); err == nil {
		resp.RoomHints = hints
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *app) putFloorPlan(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_floor_plan") {
		return
	}
	var in floorLayout
	if err := decodeJSONBody(w, r, floorPlanBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid floor plan")
		return
	}
	if err := in.validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save floor plan")
		return
	}
	defer tx.Rollback(r.Context())
	// The picture itself is uploaded separately; a layout can only position one that is stored,
	// and a client that does not mention the image keeps the placement it already had.
	stored, err := lockLayout(r.Context(), tx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save floor plan")
		return
	}
	if in.Image == nil {
		in.Image = stored.Image
	} else {
		g := in.Image.geometry()
		in.Image = &g
	}
	if in.Image != nil {
		if err := fillImage(r.Context(), tx, &in); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save floor plan")
			return
		}
	}
	if in.Image != nil && in.Image.heightM() > floorPlanMaxExtent {
		writeError(w, http.StatusBadRequest, "the plan image is too tall for its width")
		return
	}
	if in.Image != nil {
		g := in.Image.geometry()
		in.Image = &g
	}
	raw, _ := json.Marshal(in)
	var resp floorPlanResponse
	resp.floorLayout = in
	// Placements must point at existing devices; the foreign-key-like check keeps stale IDs out.
	for _, p := range in.Placements {
		var one int
		if err := tx.QueryRow(r.Context(), `SELECT 1 FROM devices WHERE id=$1`, p.DeviceID).Scan(&one); err != nil {
			writeError(w, http.StatusBadRequest, "placement refers to an unknown device")
			return
		}
	}
	err = tx.QueryRow(r.Context(), `UPDATE floor_plan SET layout=$1, updated_by=$2, updated_at=NOW() WHERE id=TRUE RETURNING updated_at`,
		raw, actor.ID).Scan(&resp.UpdatedAt)
	if err == nil {
		err = setUserFact(r.Context(), tx, ufFloorPlan, "layout", actor.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "floor_plan.update", "floor_plan", "",
			map[string]any{"rooms": len(in.Rooms), "placements": len(in.Placements)})
	}
	if err == nil {
		err = fillImage(r.Context(), tx, &resp.floorLayout)
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save floor plan")
		return
	}
	if hints, err := a.loadRoomPresenceHints(r.Context(), resp.floorLayout); err == nil {
		resp.RoomHints = hints
	}
	writeJSON(w, http.StatusOK, resp)
}

// validateWallExtras checks the free walls and loss overrides (WD5). Overrides are clamped to 0-40 dB.
func (l *floorLayout) validateWallExtras(floorIDs map[string]bool) error {
	if len(l.Walls) > floorPlanMaxFree {
		return fmt.Errorf("at most %d free walls", floorPlanMaxFree)
	}
	if len(l.Walls) == 0 {
		l.Walls = nil
	}
	ids := map[string]bool{}
	for _, w := range l.Walls {
		if !roomIDPattern.MatchString(w.ID) || ids[w.ID] {
			return errors.New("wall IDs must be unique short identifiers")
		}
		ids[w.ID] = true
		if w.Floor != "" && !floorIDs[w.Floor] {
			return errors.New("wall refers to an unknown floor")
		}
		if !wallMaterialKnown(w.Material) {
			return errors.New("unknown wall material")
		}
		for _, v := range []float64{w.X1, w.Y1, w.X2, w.Y2} {
			if math.IsNaN(v) || !inExtent(v) {
				return errors.New("wall is out of range")
			}
		}
		if math.Hypot(w.X2-w.X1, w.Y2-w.Y1) < 0.1 {
			return errors.New("wall is too short")
		}
	}
	if len(l.LossOverrides) == 0 {
		l.LossOverrides = nil
		return nil
	}
	clamp := func(v float64) float64 { return math.Max(0, math.Min(40, v)) }
	for k, o := range l.LossOverrides {
		known := wallMaterialKnown(k)
		if strings.HasPrefix(k, "door:") {
			known = doorMaterialKnown(strings.TrimPrefix(k, "door:"))
		}
		if !known {
			return errors.New("unknown material in loss overrides")
		}
		if math.IsNaN(o.L24) || math.IsNaN(o.L5) {
			return errors.New("loss overrides must be numbers")
		}
		l.LossOverrides[k] = lossOverride{L24: clamp(o.L24), L5: clamp(o.L5)}
	}
	return nil
}
