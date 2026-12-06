import { describe, expect, it } from "vitest";
import type { FloorDoor, FloorRoom, WifiClient } from "../../types";
import {
  applyBulkWallChange,
  bars,
  canonicalRoom,
  clamp,
  clampDoorToExposed,
  clampDoorsForRoom,
  clusterDots,
  doorAtFromPoint,
  doorGeometry,
  edgeSnap,
  effectiveWallMaterial,
  exposedWallIntervals,
  fitRoomName,
  freeWallSegments,
  guessedRoom,
  handlePos,
  hitWallForDoor,
  inRoom,
  innerSides,
  isFree,
  isGroupConnected,
  joinRooms,
  nameRoomToken,
  outerSides,
  overlaps,
  placeDots,
  planBulkWallChange,
  roomGroups,
  roomKey,
  roomWallsForDefault,
  setSharedWall,
  sharedNeighbours,
  sharedWall,
  sideJoinState,
  snapToWall,
  splitRoom,
  strongerWall,
  toFt,
  touchingJoinCandidates,
  unionOutlineLoops,
  unionOutlinePath,
  wallLines,
  wallMaterial,
  wallsOf,
} from "./geometry";

const room = (id: string, x: number, y: number, w: number, h: number, name = id): FloorRoom =>
  ({ id, name, x, y, w, h }) as FloorRoom;
const A = room("a", 0, 0, 4, 4, "Bedroom 1");
const B = room("b", 4, 0, 4, 4, "Kitchen");

describe("rooms", () => {
  it("touching rooms do not overlap, intersecting ones do", () => {
    expect(overlaps(A, B)).toBe(false);
    expect(overlaps(A, room("c", 3, 0, 4, 4))).toBe(true);
  });
  it("isFree ignores the room itself and only checks its own floor", () => {
    expect(isFree(A, [A, B])).toBe(true);
    expect(isFree(room("c", 3, 0, 4, 4), [A, B])).toBe(false);
    const upstairs = { ...room("d", 3, 0, 4, 4), floor: "first" };
    expect(isFree(upstairs, [A, B])).toBe(true);
    expect(isFree(upstairs, [{ ...A, floor: "first" }])).toBe(false);
  });
  it("inRoom honours the edge tolerance", () => {
    expect(inRoom(A, 4.005, 2)).toBe(false);
    expect(inRoom(A, 4.005, 2, 0.01)).toBe(true);
  });
  it("handlePos gives corners and edge midpoints", () => {
    expect(handlePos(A, "nw")).toEqual({ x: 0, y: 0 });
    expect(handlePos(A, "se")).toEqual({ x: 4, y: 4 });
    expect(handlePos(A, "n")).toEqual({ x: 2, y: 0 });
  });
  it("wallsOf skips the named room", () => {
    expect(wallsOf([A, B], "a")).toEqual({ xs: [4, 8], ys: [0, 4] });
  });
});

describe("helpers", () => {
  it("clamp, toFt, bars", () => {
    expect(clamp(-1, 5)).toBe(0);
    expect(clamp(9, 5)).toBe(5);
    expect(toFt(0.3048)).toBe(1);
    expect(bars(null)).toBe(0);
    expect(bars(-50)).toBe(4);
    expect(bars(-60)).toBe(3);
    expect(bars(-70)).toBe(2);
    expect(bars(-90)).toBe(1);
  });
  it("edgeSnap picks the closest edge within range", () => {
    const s = edgeSnap([1.1], [1, 5]);
    expect(s?.d).toBeCloseTo(-0.1);
    expect(s?.at).toBe(1);
    expect(edgeSnap([2], [1, 5])).toBeNull();
  });
});

describe("walls", () => {
  it("missing sides read as drywall and an unknown name is ignored", () => {
    expect(wallMaterial(A, "n")).toBe("drywall");
    const odd = { ...A, walls: { n: "titanium" as never } } as FloorRoom;
    expect(wallMaterial(odd, "n")).toBe("drywall");
    const set = { ...A, walls: { n: "brick" } } as FloorRoom;
    expect(wallMaterial(set, "n")).toBe("brick");
    expect(wallMaterial(set, "s")).toBe("drywall");
  });
  it("orders materials by loss and keeps the stronger on a shared edge", () => {
    expect(strongerWall("drywall", "brick")).toBe("brick");
    expect(strongerWall("open", "glass")).toBe("glass");
    expect(strongerWall("concrete", "wood")).toBe("concrete");
  });
  it("finds the shared edge of touching rooms with the stronger material", () => {
    const a = { ...A, walls: { e: "drywall" } } as FloorRoom,
      b = { ...B, walls: { w: "brick" } } as FloorRoom,
      w = sharedWall(a, b)!;
    expect(w).toMatchObject({ sideA: "e", sideB: "w", material: "brick", x1: 4, x2: 4 });
    expect([w.y1, w.y2]).toEqual([0, 4]);
    // Vertical contact the other way round and horizontal contact.
    const below = room("c", 0, 4, 4, 3);
    expect(sharedWall(A, below)).toMatchObject({ sideA: "s", sideB: "n", y1: 4, y2: 4 });
    expect(sharedWall(room("d", 10, 10, 2, 2), below)).toBeNull();
  });
  it("keeps only the overlapping part of a partial shared edge", () => {
    const long = room("l", 4, 0, 4, 8),
      short = room("s", 0, 2, 4, 2),
      w = sharedWall(long, short)!;
    expect([w.y1, w.y2]).toEqual([2, 4]);
  });
  it("wallLines emits unshared wall parts in own and each shared edge once with stronger material", () => {
    // Equal touching rooms: 6 unshared edges in own, 1 shared edge.
    const eq = wallLines([
      { ...A, walls: { e: "brick" } },
      { ...B, walls: { w: "brick" } },
    ]);
    expect(eq.own).toHaveLength(6);
    expect(eq.shared).toHaveLength(1);
    expect(eq.shared[0].material).toBe("brick");

    // Unequal within 1 cm tolerance: still one shared edge using stronger material.
    const un = wallLines([
      { ...A, walls: { e: "open" } },
      { ...room("b", 4.005, 0, 4, 4), walls: { w: "brick" } },
    ]);
    expect(un.own).toHaveLength(6);
    expect(un.shared).toHaveLength(1);
    expect(un.shared[0].material).toBe("brick");

    // Partial contact: A(0..8) touches B(2..4) on x=4 -> A.e splits into [0..2], [4..8] plus shared [2..4].
    const partial = wallLines([
      { ...room("a", 0, 0, 4, 8), walls: { e: "drywall" } },
      { ...room("b", 4, 2, 4, 2), walls: { w: "brick" } },
    ]);
    const atX4Own = partial.own.filter((w) => w.x1 === 4 && w.x2 === 4);
    expect(atX4Own).toHaveLength(2);
    expect(partial.shared).toHaveLength(1);
    expect(partial.shared[0]).toMatchObject({ x1: 4, y1: 2, y2: 4, material: "brick" });
  });
  it("sharedNeighbours, effectiveWallMaterial, and setSharedWall keep touching sides in sync", () => {
    const a = { ...A, floor: "ground", walls: { e: "open" } } as FloorRoom;
    const b = { ...B, floor: "ground", walls: { w: "brick" } } as FloorRoom;
    const upstairs = { ...B, id: "u", floor: "first", walls: { w: "concrete" } } as FloorRoom;
    expect(sharedNeighbours(a, "e", [a, b, upstairs], "ground").map((n) => n.room.id)).toEqual([
      "b",
    ]);
    expect(effectiveWallMaterial(a, "e", [a, b, upstairs], "ground")).toMatchObject({
      material: "brick",
      differs: true,
    });
    const synced = setSharedWall([a, b, upstairs], "a", "e", "glass", "ground");
    expect(synced[0].walls?.e).toBe("glass");
    expect(synced[1].walls?.w).toBe("glass");
    expect(synced[2].walls?.w).toBe("concrete");
    expect(effectiveWallMaterial(synced[0], "e", synced, "ground").differs).toBe(false);
  });
  it("doors cut openings in own and shared walls, hit-test walls, and clamp on resize", () => {
    const a = { ...A, walls: { e: "brick", n: "brick" } } as FloorRoom;
    const b = { ...B, walls: { w: "brick" } } as FloorRoom;
    const dShared: FloorDoor = {
      id: "d1",
      room: "a",
      side: "e",
      at: 1.5,
      width: 1,
      kind: "doorway",
    };
    const dOuter: FloorDoor = { id: "d2", room: "a", side: "n", at: 1, width: 1, kind: "door" };
    const { own, shared } = wallLines([a, b], [dShared, dOuter]);
    // Shared edge [0..4] split around [1.5..2.5] -> two shared brick segments.
    expect(shared).toHaveLength(2);
    expect(shared.map((s) => [s.y1, s.y2])).toEqual([
      [0, 1.5],
      [2.5, 4],
    ]);
    // Outer north edge [0..4] split around [1..2] -> two north segments in own.
    const north = own.filter((w) => w.y1 === 0 && w.y2 === 0 && w.x2 <= 4);
    expect(north.map((w) => [w.x1, w.x2])).toEqual([
      [0, 1],
      [2, 4],
    ]);
    // Geometry & hit test:
    expect(doorGeometry(dShared, [a, b])).toMatchObject({ x1: 4, y1: 1.5, x2: 4, y2: 2.5, nx: -1 });
    expect(hitWallForDoor([a, b], 2, 0.2)).toMatchObject({ room: a, side: "n" });
    expect(hitWallForDoor([a, b], 2, 2)).toBeNull();
    expect(doorAtFromPoint(a, "n", 0.1, 0, 0.9)).toBe(0);
    // Clamping after shrinking room height to 2m:
    const clamped = clampDoorsForRoom([dShared, dOuter], { ...a, h: 2 });
    expect(clamped[0]).toMatchObject({ at: 1, width: 1 });
  });
  it("outerSides and innerSides classify full, partial, corner-only, and cross-floor neighbours", () => {
    expect(innerSides(A, [A])).toEqual([]);
    expect(outerSides(A, [A])).toEqual(["n", "e", "s", "w"]);
    expect(innerSides(A, [A, B])).toEqual(["e"]);
    expect(outerSides(A, [A, B])).toEqual(["n", "s", "w"]);
    // Corner-only contact (4,4) does not count as inner.
    const diag = room("d", 4, 4, 4, 4);
    expect(innerSides(A, [A, diag])).toEqual([]);
    expect(outerSides(A, [A, diag])).toEqual(["n", "e", "s", "w"]);
    // Partial edge overlap counts as inner on that side.
    const partialNorth = room("pn", 1, -2, 2, 2);
    expect(innerSides(A, [A, partialNorth])).toEqual(["n"]);
    // Room on a different floor does not make a side inner.
    const upperB = { ...B, id: "ub", floor: "first" };
    expect(innerSides(A, [A, upperB])).toEqual([]);
    // Interior cell in a 3x3 grid has 4 inner sides and 0 outer sides.
    const grid = [0, 1, 2].flatMap((gx) =>
      [0, 1, 2].map((gy) => room(`g${gx}${gy}`, gx * 2, gy * 2, 2, 2)),
    );
    const center = grid.find((r) => r.id === "g11")!;
    expect(innerSides(center, grid)).toEqual(["n", "e", "s", "w"]);
    expect(outerSides(center, grid)).toEqual([]);
    // 9-room 3x3 grid: 12 outer edges in 8 perimeter rooms, 24 shared edges across all 9 rooms.
    expect(planBulkWallChange(grid, "outside", "brick")).toEqual({ walls: 12, rooms: 8 });
    expect(planBulkWallChange(grid, "inside", "open")).toEqual({ walls: 24, rooms: 9 });
    const brickOut = applyBulkWallChange(grid, "", "", "outside", "brick");
    expect(
      innerSides(center, brickOut).every((s) => wallMaterial(brickOut[4], s) === "drywall"),
    ).toBe(true);
    const openIn = applyBulkWallChange(grid, "", "", "inside", "open");
    expect(sharedWall(openIn[0], openIn[3])?.material).toBe("open");
  });
  it("planBulkWallChange and applyBulkWallChange update only the targeted floor and sides", () => {
    const first = { ...A, id: "a1", floor: "ground", walls: { n: "brick" } } as FloorRoom;
    const second = { ...B, id: "b1", floor: "ground" } as FloorRoom;
    const upper = { ...A, id: "u1", floor: "first" } as FloorRoom;
    expect(planBulkWallChange([first, second], "outside", "concrete")).toEqual({
      walls: 6,
      rooms: 2,
    });
    expect(planBulkWallChange([first, second], "inside", "glass")).toEqual({
      walls: 2,
      rooms: 2,
    });
    expect(planBulkWallChange([first, second], "outside", "brick")).toEqual({
      walls: 5,
      rooms: 2,
    });
    const out = applyBulkWallChange([first, second, upper], "ground", "ground", "outside", "brick");
    expect(out[0].walls).toEqual({ n: "brick", s: "brick", w: "brick" });
    expect(out[1].walls).toEqual({ n: "brick", e: "brick", s: "brick" });
    expect(out[2]).toBe(upper);
    expect(roomWallsForDefault()).toBeUndefined();
    expect(roomWallsForDefault("drywall")).toBeUndefined();
    expect(roomWallsForDefault("concrete")).toEqual({
      n: "concrete",
      e: "concrete",
      s: "concrete",
      w: "concrete",
    });
  });

  it("handles joined L-shaped groups across outlines, walls, doors, join/split, and dot placement", () => {
    const leg1: FloorRoom = {
      id: "r1",
      name: "Living room",
      x: 0,
      y: 0,
      w: 6,
      h: 4,
      floor: "ground",
      group: "living",
      walls: { n: "glass", e: "brick", s: "drywall", w: "brick" },
    };
    const leg2: FloorRoom = {
      id: "r1b",
      name: "Living room",
      x: 0,
      y: 4,
      w: 3.5,
      h: 3,
      floor: "ground",
      group: "living",
      walls: { n: "brick", e: "drywall", s: "drywall", w: "brick" },
    };
    const kitchen: FloorRoom = {
      id: "r2",
      name: "Kitchen",
      x: 6,
      y: 0,
      w: 4,
      h: 4,
      floor: "ground",
      walls: { w: "brick" },
    };
    const groups = roomGroups([leg2, leg1, kitchen], "ground");
    expect(groups).toHaveLength(2);
    expect(groups[0]).toMatchObject({ id: "r1", name: "Living room", area: 34.5 });
    expect(groups[0].bounds).toEqual({ x: 0, y: 0, w: 6, h: 7 });
    expect(canonicalRoom("r1b", [leg1, leg2, kitchen], "ground")?.id).toBe("r1");

    // Union outline cancels the shared x:0..3.5, y=4 edge and produces one 6-vertex L loop.
    const loops = unionOutlineLoops([leg1, leg2]);
    expect(loops).toHaveLength(1);
    expect(loops[0]).toEqual([
      { x: 0, y: 0 },
      { x: 6, y: 0 },
      { x: 6, y: 4 },
      { x: 3.5, y: 4 },
      { x: 3.5, y: 7 },
      { x: 0, y: 7 },
    ]);
    expect(unionOutlinePath([leg1, leg2])).toBe("M0 0 L6 0 L6 4 L3.5 4 L3.5 7 L0 7 Z");
    // 1 cm edge tolerance cancels slightly offset internal edges too.
    const snapped = unionOutlineLoops([
      { ...room("s1", 0, 0, 4, 4), group: "g" },
      { ...room("s2", 4.005, 0, 4, 4), group: "g" },
    ]);
    expect(snapped[0]).toEqual([
      { x: 0, y: 0 },
      { x: 8.005, y: 0 },
      { x: 8.005, y: 4 },
      { x: 0, y: 4 },
    ]);

    // Open internal join emits no shared wall line and marks r1b.n open, r1.s partial.
    const { own, shared } = wallLines([leg1, leg2, kitchen]);
    expect(shared).toHaveLength(1);
    expect(shared[0]).toMatchObject({ x1: 6, x2: 6, roomA: "r1", roomB: "r2" });
    expect(own.some((w) => w.y1 === 4 && w.y2 === 4 && w.x1 < 3.5)).toBe(false);
    expect(sideJoinState(leg2, "n", [leg1, leg2], "ground")).toBe("open");
    expect(sideJoinState(leg1, "s", [leg1, leg2], "ground")).toBe("partial");
    expect(exposedWallIntervals(leg1, "s", [leg1, leg2], "ground")).toEqual([[3.5, 6]]);
    expect(innerSides(leg2, [leg1, leg2])).toEqual([]);
    expect(outerSides(leg2, [leg1, leg2])).toEqual(["e", "s", "w"]);

    // Door hit-testing ignores open same-group join line (x=1.5, y=4), but hits exposed part (x=4.5, y=4).
    expect(hitWallForDoor([leg1, leg2], 1.5, 4, 0.2, "ground")).toBeNull();
    expect(hitWallForDoor([leg1, leg2], 4.5, 4, 0.2, "ground")).toMatchObject({
      room: leg1,
      side: "s",
    });
    // Clamping drag/nudge/widening on partially-joined r1.s stays inside [3.5, 6].
    expect(clampDoorToExposed(leg1, "s", 1.0, 0.9, [leg1, leg2], "ground")).toEqual({
      at: 3.5,
      width: 0.9,
    });
    expect(clampDoorToExposed(leg1, "s", 4.0, 4.0, [leg1, leg2], "ground")).toEqual({
      at: 3.5,
      width: 2.5,
    });

    // Mixed omitted floor + explicit firstFloor ("ground") shares walls and joins symmetrically.
    const implicitFloor = { ...room("im", 0, 0, 4, 4), group: "mix" };
    const explicitFloor = { ...room("ex", 4, 0, 4, 4), floor: "ground", group: "mix" };
    expect(sharedWall(implicitFloor, explicitFloor, "ground")).not.toBeNull();
    expect(wallLines([implicitFloor, explicitFloor], [], "ground").shared).toHaveLength(0);
    expect(innerSides(implicitFloor, [implicitFloor, explicitFloor], "ground")).toEqual([]);

    // 40-char room IDs keep generated group ID <= 40 chars; 3-part bridge split dissolves safely.
    const longIdA = "r".repeat(40);
    const longJoined = joinRooms(
      {
        rooms: [room(longIdA, 0, 0, 4, 4, "A"), room("b40", 4, 0, 4, 4, "B")],
        placements: [],
      },
      longIdA,
      "b40",
    )!;
    expect(longJoined.rooms[0].group!.length).toBeLessThanOrEqual(40);
    const bridgeSplit = splitRoom(
      {
        rooms: [
          { ...room("u1", 0, 0, 4, 2, "U"), group: "ug" },
          { ...room("u2", 4, 0, 2, 2, "U"), group: "ug" },
          { ...room("u3", 6, 0, 4, 2, "U"), group: "ug" },
        ],
        placements: [],
      },
      "u2",
    )!;
    expect(bridgeSplit.rooms.every((r) => !r.group)).toBe(true);

    // Connectivity, joinRooms (drops door on the open join), and splitRoom.
    expect(isGroupConnected([leg1, leg2], "ground")).toBe(true);
    expect(isGroupConnected([leg2, kitchen], "ground")).toBe(false);
    const touching = touchingJoinCandidates(leg1, [leg1, leg2, kitchen], "ground");
    expect(touching.map((r) => r.id)).toEqual(["r2"]);
    const preJoinPlan = {
      rooms: [
        { ...room("a", 0, 0, 4, 4, "Hall"), walls: { e: "brick" as const } },
        { ...room("b", 4, 0, 3, 4, "Study"), walls: { w: "brick" as const } },
      ],
      placements: [],
      doors: [
        { id: "d-inner", room: "a", side: "e" as const, at: 1, width: 0.9, kind: "door" as const },
        { id: "d-outer", room: "a", side: "n" as const, at: 1, width: 0.9, kind: "door" as const },
      ],
    };
    const joined = joinRooms(preJoinPlan, "a", "b")!;
    expect(joined.rooms.every((r) => r.group && r.name === "Hall")).toBe(true);
    expect(joined.doors?.map((d) => d.id)).toEqual(["d-outer"]);
    const split = splitRoom(joined, "b")!;
    expect(split.rooms.every((r) => !r.group)).toBe(true);

    // Client dots forced into second leg still resolve under the group's name and place inside its parts.
    const dots = placeDots([leg1, leg2], [{ id: "c1", ap: { x: 1, y: 1 }, room: "r1b" }], 0.5);
    const pt = dots.get("c1")!;
    expect(pt.room).toBe("Living room");
    expect(inRoom(leg1, pt.x, pt.y) || inRoom(leg2, pt.x, pt.y)).toBe(true);
  });

  it("reads legacy plans with no doors or group cleanly", () => {
    const legacy = {
      rooms: [{ id: "r1", name: "Hall", x: 0, y: 0, w: 4, h: 4 }],
      placements: [{ device_id: "ap1", x: 2, y: 2 }],
    };
    expect(roomGroups(legacy.rooms)).toHaveLength(1);
    expect(wallLines(legacy.rooms, []).own).toHaveLength(4);
  });
});

describe("room guess from device name", () => {
  it("reads br tokens", () => {
    expect(nameRoomToken("phone-br1")).toBe("1");
    expect(nameRoomToken("br2 tv")).toBe("2");
    expect(nameRoomToken("abr1x")).toBeUndefined();
  });
  it("matches Bedroom N or BRN room names", () => {
    expect(roomKey("Bed-Room 1")).toBe("bedroom1");
    const c = { label: "tablet br1" } as WifiClient;
    expect(guessedRoom(c, [A, B])?.id).toBe("a");
    expect(guessedRoom({ name: "tv" } as WifiClient, [A, B])).toBeUndefined();
    expect(guessedRoom(c, [])).toBeUndefined();
  });
});

describe("fitRoomName", () => {
  it("handles empty names", () => {
    expect(fitRoomName("  ", 100)).toEqual({ fontPx: 11, lines: [""] });
  });
  it("wraps at word boundaries and keeps font in 9-13", () => {
    const r = fitRoomName("Master bedroom closet", 80);
    expect(r.fontPx).toBeGreaterThanOrEqual(9);
    expect(r.fontPx).toBeLessThanOrEqual(13);
    expect(r.lines.join(" ")).toBe("Master bedroom closet");
    expect(r.lines.length).toBeGreaterThan(1);
  });
});

describe("snapToWall", () => {
  it("snaps a point near a wall onto it", () => {
    const s = snapToWall([A], 4.3, 2);
    expect(s?.x).toBeCloseTo(4);
    expect(s?.y).toBeCloseTo(2);
  });
  it("sets an inside point just inside the wall", () => {
    const s = snapToWall([A], 3.8, 2);
    expect(s?.x).toBeCloseTo(3.85);
  });
});

describe("placeDots", () => {
  const items = ["x", "y", "z"].map((id) => ({ id, ap: { x: 2, y: 2 } }));
  it("is deterministic and keeps dots inside the room", () => {
    const a = placeDots([A, B], items, 0.5),
      b = placeDots([A, B], [...items].reverse(), 0.5);
    for (const it of items) {
      const p = a.get(it.id)!;
      expect(p).toEqual(b.get(it.id));
      expect(p.room).toBe("Bedroom 1");
      expect(inRoom(A, p.x, p.y)).toBe(true);
    }
  });
  it("honours a forced room", () => {
    const p = placeDots([A, B], [{ id: "x", ap: { x: 2, y: 2 }, room: "b" }], 0.5).get("x")!;
    expect(p.room).toBe("Kitchen");
  });
  it("still places dots when there are no rooms", () => {
    expect(placeDots([], items, 0.5).get("x")?.room).toBe("");
  });
});

describe("clusterDots", () => {
  const dot = (id: string, x: number, y: number) => ({ c: { id } as WifiClient, x, y, room: "" });
  it("clusters more than three nearby dots, never the kept one", () => {
    const dots = [
      dot("1", 0, 0),
      dot("2", 0.1, 0),
      dot("3", 0, 0.1),
      dot("4", 0.1, 0.1),
      dot("k", 0, 0),
    ];
    const r = clusterDots(dots, 0.5, "k");
    expect(r.clusters).toHaveLength(1);
    expect(r.clusters[0].dots).toHaveLength(4);
    expect(r.singles.map((d) => d.c.id)).toEqual(["k"]);
  });
  it("leaves three or fewer alone", () => {
    const r = clusterDots([dot("1", 0, 0), dot("2", 0, 0), dot("3", 0, 0)], 0.5, "");
    expect(r.clusters).toHaveLength(0);
    expect(r.singles).toHaveLength(3);
  });
});

describe("lShapeParts", () => {
  it("makes two touching parts that form one connected group", async () => {
    const { lShapeParts, isGroupConnected, roomGroups } = await import("./geometry");
    const parts = lShapeParts("rx", "Hall", 0, 0) as never[];
    expect(isGroupConnected(parts)).toBe(true);
    expect(roomGroups(parts)).toHaveLength(1);
  });
});

describe("freeWallSegments", () => {
  it("splits an axis-aligned free wall around a collinear doorway", () => {
    const door: FloorDoor = {
      id: "d1",
      room: "a",
      side: "e",
      at: 1.5,
      width: 0.9,
      material: "none",
    };
    const vert = { id: "w1", x1: 4, y1: 0, x2: 4, y2: 4, material: "brick" as const };
    expect(freeWallSegments(vert, [door], [A, B])).toEqual([
      { x1: 4, y1: 0, x2: 4, y2: 1.5 },
      { x1: 4, y1: 2.4, x2: 4, y2: 4 },
    ]);

    const hDoor: FloorDoor = {
      id: "d2",
      room: "a",
      side: "s",
      at: 1,
      width: 1,
      material: "wood",
      state: "open",
    };
    const horiz = { id: "w2", x1: 0, y1: 4, x2: 4, y2: 4, material: "drywall" as const };
    expect(freeWallSegments(horiz, [hDoor], [A])).toEqual([
      { x1: 0, y1: 4, x2: 1, y2: 4 },
      { x1: 2, y1: 4, x2: 4, y2: 4 },
    ]);
  });

  it("keeps diagonal and non-collinear free walls intact", () => {
    const door: FloorDoor = {
      id: "d1",
      room: "a",
      side: "e",
      at: 1.5,
      width: 0.9,
      material: "none",
    };
    const diag = { id: "w3", x1: 0, y1: 0, x2: 4, y2: 4, material: "brick" as const };
    expect(freeWallSegments(diag, [door], [A])).toEqual([{ x1: 0, y1: 0, x2: 4, y2: 4 }]);

    const parallel = { id: "w4", x1: 2, y1: 0, x2: 2, y2: 4, material: "brick" as const };
    expect(freeWallSegments(parallel, [door], [A])).toEqual([{ x1: 2, y1: 0, x2: 2, y2: 4 }]);
  });
});
