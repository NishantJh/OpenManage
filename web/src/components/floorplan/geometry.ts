import type {
  DoorKind,
  FloorDoor,
  FloorPlacement,
  FloorPlan as Plan,
  FloorRoom,
  FloorWalls,
  ImageCrop,
  WallMaterial,
  WifiClient,
} from "../../types";

// A wired device cannot be placed by Wi-Fi signal. It is shown in the room of the device
// whose port it is plugged into, resolved from the same keyed client id Usage links with.
export type WiredFocus = {
  id: string;
  deviceId: string;
  deviceName: string;
  port: string;
  name: string;
  macHint: string;
  ip?: string;
  // The stored place in plain words (C8): "Plugged into <device>, port <p>" or
  // "Behind <switch>, port unknown".
  attachment?: string;
};
export type DragKind =
  "room" | "ap" | "door" | "rhandle" | "draw" | "image" | "imgsize" | "cropa" | "cropb";
export type Drag = {
  kind: DragKind;
  key: string;
  dx: number;
  dy: number;
  extent: { x: number; y: number };
};
export type Dot = { c: WifiClient; x: number; y: number; room: string };
export type StartFn = (
  e: React.PointerEvent,
  kind: DragKind,
  key: string,
  ox: number,
  oy: number,
) => void;

export const FULL_CROP: ImageCrop = { x: 0, y: 0, w: 1, h: 1 },
  CROP_MIN = 0.05;
export const FT = 0.3048,
  MAX = 500,
  MIN_FT = 2,
  MAX_FT = 300,
  REFRESH_MS = 60000;
export const toFt = (m: number) => Math.round((m / FT) * 100) / 100;
export const MIN_SIZE = MIN_FT * FT,
  MAX_SIZE = MAX_FT * FT;
export const pollChoices: [number, string][] = [
  [60, "1 min"],
  [300, "5 min"],
  [600, "10 min"],
];
export const keepChoices: [number, string][] = [
  [1, "1 day"],
  [7, "7 days"],
  [30, "30 days"],
  [90, "90 days"],
  [365, "1 year"],
];
export const STEP = FT / 4,
  snapQ = (v: number) => Math.round(v / STEP) * STEP;
// Without radio data an access point is drawn with a typical indoor range of about 30 ft (walls are not modelled).
export const clamp = (v: number, hi: number) => Math.min(Math.max(v, 0), hi);
// Rooms may touch but never overlap; moves and resizes that would overlap are not applied.
export const EPS = 0.01;
export const overlaps = (a: FloorRoom, b: FloorRoom) =>
  a.x < b.x + b.w - EPS && a.x + a.w > b.x + EPS && a.y < b.y + b.h - EPS && a.y + a.h > b.y + EPS;
// Rooms only need to stay apart on the same floor; two floors may share the same rectangle.
export const isFree = (r: FloorRoom, rooms: FloorRoom[]) =>
  !rooms.some((o) => o.id !== r.id && (o.floor ?? "") === (r.floor ?? "") && overlaps(r, o));
export const inRoom = (r: FloorRoom, x: number, y: number, e = 0) =>
  x >= r.x - e && x <= r.x + r.w + e && y >= r.y - e && y <= r.y + r.h + e;
// The AP whose room holds the dot: the strongest-signal estimate, else the AP the device is on.
export const placedAt = (c: WifiClient) => c.estimated_device_id || c.device_id;
// A device whose name starts or ends with "br1" is assumed to live in Bedroom 1 (and "br2" in
// Bedroom 2), matching either "Bedroom 1" or "BR1" room names. A pin or calibration wins.
export const nameRoomToken = (name: string) =>
  name.match(/(?:^|[^a-z0-9])br(\d+)(?![0-9a-z])/i)?.[1];
export const roomKey = (name: string) => name.toLowerCase().replace(/[^a-z0-9]/g, "");
export const guessedRoom = (c: WifiClient, rooms: FloorRoom[]) => {
  const n = nameRoomToken(c.label || c.name || "");
  if (!n || !rooms.length) return undefined;
  const keys = new Set(["bedroom" + n, "br" + n]);
  return rooms.find((r) => keys.has(roomKey(r.name)));
};
export const confidenceOpacity: Record<string, number> = {
  high: 1,
  medium: 0.8,
  low: 0.55,
  "associated-only": 0.9,
};
export const confidenceText: Record<string, string> = {
  high: "High confidence",
  medium: "Medium confidence",
  low: "Low confidence",
  "associated-only": "Room of the connected access point",
};
export const bars = (dbm: number | null) =>
  dbm === null ? 0 : dbm > -55 ? 4 : dbm > -65 ? 3 : dbm > -75 ? 2 : 1;

// Wall materials per room side (docs/device-data.md 9). Names and labels only: the loss per
// material lives on the server (cmd/openmanage/floor_plan.go) and never reaches the browser.
export const WALL_SIDES = ["n", "e", "s", "w"] as const;
export type WallSide = (typeof WALL_SIDES)[number];
export const wallSideName: Record<WallSide, string> = {
  n: "North",
  e: "East",
  s: "South",
  w: "West",
};
export const wallChoices: { value: WallMaterial; label: string }[] = [
  { value: "open", label: "Open (no wall)" },
  { value: "drywall", label: "Drywall" },
  { value: "glass", label: "Glass" },
  { value: "wood", label: "Wood" },
  { value: "brick", label: "Brick" },
  { value: "concrete", label: "Concrete" },
];
// A stronger wall loses more signal; a shared edge keeps the stronger material of the two rooms.
const wallRank: Record<WallMaterial, number> = {
  open: 0,
  glass: 1,
  drywall: 2,
  wood: 3,
  brick: 4,
  concrete: 5,
};
export const wallMaterial = (room: FloorRoom, side: WallSide): WallMaterial => {
  const m = room.walls?.[side];
  return m && m in wallRank ? m : "drywall";
};
export const strongerWall = (a: WallMaterial, b: WallMaterial): WallMaterial =>
  wallRank[a] >= wallRank[b] ? a : b;

export type WallLine = {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  material: WallMaterial;
};
export type SharedWall = WallLine & {
  roomA: string;
  sideA: WallSide;
  roomB: string;
  sideB: WallSide;
};

const near = (a: number, b: number) => Math.abs(a - b) <= EPS;
const span = (a1: number, a2: number, b1: number, b2: number): [number, number] | null => {
  const lo = Math.max(a1, b1),
    hi = Math.min(a2, b2);
  return hi - lo > EPS ? [lo, hi] : null;
};

// The edge two touching rooms on the same floor share, as one segment with the stronger of their
// two materials. Partial contacts (one wall longer than the other) give only the overlapping part.
export function sharedWall(a: FloorRoom, b: FloorRoom): SharedWall | null {
  if ((a.floor ?? "") !== (b.floor ?? "")) return null;
  const make = (
    sideA: WallSide,
    sideB: WallSide,
    x1: number,
    y1: number,
    x2: number,
    y2: number,
  ): SharedWall => ({
    roomA: a.id,
    sideA,
    roomB: b.id,
    sideB,
    x1,
    y1,
    x2,
    y2,
    material: strongerWall(wallMaterial(a, sideA), wallMaterial(b, sideB)),
  });
  if (near(a.x + a.w, b.x)) {
    const s = span(a.y, a.y + a.h, b.y, b.y + b.h);
    if (s) return make("e", "w", a.x + a.w, s[0], a.x + a.w, s[1]);
  }
  if (near(b.x + b.w, a.x)) {
    const s = span(a.y, a.y + a.h, b.y, b.y + b.h);
    if (s) return make("w", "e", a.x, s[0], a.x, s[1]);
  }
  if (near(a.y + a.h, b.y)) {
    const s = span(a.x, a.x + a.w, b.x, b.x + b.w);
    if (s) return make("s", "n", s[0], a.y + a.h, s[1], a.y + a.h);
  }
  if (near(b.y + b.h, a.y)) {
    const s = span(a.x, a.x + a.w, b.x, b.x + b.w);
    if (s) return make("n", "s", s[0], a.y, s[1], a.y);
  }
  return null;
}

type Interval = [number, number];

function subtractInterval(list: Interval[], lo: number, hi: number): Interval[] {
  const out: Interval[] = [];
  for (const [s0, s1] of list) {
    if (hi <= s0 + EPS || lo >= s1 - EPS) {
      out.push([s0, s1]);
      continue;
    }
    if (lo - s0 > EPS) out.push([s0, lo]);
    if (s1 - hi > EPS) out.push([hi, s1]);
  }
  return out;
}

export const DOOR_MIN_W = 0.3,
  DOOR_MAX_W = 5,
  DOOR_DEFAULT_W = 0.9;
export const doorChoices: { value: DoorKind; label: string }[] = [
  { value: "doorway", label: "Open doorway" },
  { value: "door", label: "Wood door" },
  { value: "glass", label: "Glass door" },
];

export type DoorGeom = {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  cx: number;
  cy: number;
  nx: number;
  ny: number;
  horiz: boolean;
  sideLen: number;
};

export function roomSideLen(room: FloorRoom, side: WallSide): number {
  return side === "n" || side === "s" ? room.w : room.h;
}

// World coordinates of a door along its host room's wall plus inward normal (nx, ny).
export function doorGeometry(door: FloorDoor, rooms: FloorRoom[]): DoorGeom | null {
  const r = rooms.find((x) => x.id === door.room);
  if (!r) return null;
  const sideLen = roomSideLen(r, door.side);
  const w = Math.min(Math.max(DOOR_MIN_W, door.width), sideLen);
  const at = Math.min(Math.max(0, door.at), Math.max(0, sideLen - w));
  let x1 = r.x,
    y1 = r.y,
    x2 = r.x,
    y2 = r.y,
    nx = 0,
    ny = 0;
  const horiz = door.side === "n" || door.side === "s";
  if (door.side === "n") {
    x1 = r.x + at;
    x2 = x1 + w;
    y1 = y2 = r.y;
    ny = 1;
  } else if (door.side === "s") {
    x1 = r.x + at;
    x2 = x1 + w;
    y1 = y2 = r.y + r.h;
    ny = -1;
  } else if (door.side === "w") {
    x1 = x2 = r.x;
    y1 = r.y + at;
    y2 = y1 + w;
    nx = 1;
  } else {
    x1 = x2 = r.x + r.w;
    y1 = r.y + at;
    y2 = y1 + w;
    nx = -1;
  }
  return { x1, y1, x2, y2, cx: (x1 + x2) / 2, cy: (y1 + y2) / 2, nx, ny, horiz, sideLen };
}

export function doorAtFromPoint(
  room: FloorRoom,
  side: WallSide,
  x: number,
  y: number,
  width: number,
  snap = true,
): number {
  const sideLen = roomSideLen(room, side);
  const w = Math.min(width, sideLen);
  const offset = side === "n" || side === "s" ? x - room.x : y - room.y;
  const raw = offset - w / 2;
  const snapped = snap ? Math.round(raw * 20) / 20 : raw;
  return Math.min(Math.max(0, snapped), Math.max(0, sideLen - w));
}

// Finds the closest room wall within `maxDist` metres of `(x, y)` for placing a door.
export function hitWallForDoor(
  rooms: FloorRoom[],
  x: number,
  y: number,
  maxDist = 0.5,
): { room: FloorRoom; side: WallSide; offset: number; sideLen: number } | null {
  let best: { room: FloorRoom; side: WallSide; offset: number; sideLen: number; d: number } | null =
    null;
  const clampRange = (v: number, lo: number, hi: number) => Math.min(Math.max(v, lo), hi);
  for (const r of rooms) {
    const candidates: {
      side: WallSide;
      cx: number;
      cy: number;
      offset: number;
      sideLen: number;
    }[] = [
      {
        side: "n",
        cx: clampRange(x, r.x, r.x + r.w),
        cy: r.y,
        offset: clampRange(x, r.x, r.x + r.w) - r.x,
        sideLen: r.w,
      },
      {
        side: "s",
        cx: clampRange(x, r.x, r.x + r.w),
        cy: r.y + r.h,
        offset: clampRange(x, r.x, r.x + r.w) - r.x,
        sideLen: r.w,
      },
      {
        side: "w",
        cx: r.x,
        cy: clampRange(y, r.y, r.y + r.h),
        offset: clampRange(y, r.y, r.y + r.h) - r.y,
        sideLen: r.h,
      },
      {
        side: "e",
        cx: r.x + r.w,
        cy: clampRange(y, r.y, r.y + r.h),
        offset: clampRange(y, r.y, r.y + r.h) - r.y,
        sideLen: r.h,
      },
    ];
    for (const c of candidates) {
      if (c.sideLen < DOOR_MIN_W) continue;
      const d = Math.hypot(x - c.cx, y - c.cy);
      if (d <= maxDist && (!best || d < best.d)) best = { ...c, room: r, d };
    }
  }
  return best
    ? { room: best.room, side: best.side, offset: best.offset, sideLen: best.sideLen }
    : null;
}

// Clamps doors attached to `room` after it is resized; drops any door whose wall is now < 0.3 m.
export function clampDoorsForRoom(doors: FloorDoor[], room: FloorRoom): FloorDoor[] {
  return doors.flatMap((d) => {
    if (d.room !== room.id) return [d];
    const sideLen = roomSideLen(room, d.side);
    if (sideLen < DOOR_MIN_W) return [];
    const width = Math.min(Math.max(DOOR_MIN_W, d.width), sideLen);
    const at = Math.min(Math.max(0, d.at), Math.max(0, sideLen - width));
    return [{ ...d, width, at }];
  });
}

// Every wall segment once: unshared parts in `own` and touching overlaps once in `shared` with
// the stronger material, matching Go reachRoomWalls. Doors cut gaps in both own and shared lines.
export function wallLines(
  rooms: FloorRoom[],
  doors: FloorDoor[] = [],
): { own: WallLine[]; shared: SharedWall[] } {
  const rem = rooms.map((r): Record<WallSide, Interval[]> => ({
    n: [[r.x, r.x + r.w]],
    e: [[r.y, r.y + r.h]],
    s: [[r.x, r.x + r.w]],
    w: [[r.y, r.y + r.h]],
  }));
  const doorBoxes = doors
    .map((d) => doorGeometry(d, rooms))
    .filter((g): g is DoorGeom => g !== null)
    .map((g) => ({
      horiz: g.horiz,
      coord: g.horiz ? g.y1 : g.x1,
      lo: g.horiz ? g.x1 : g.y1,
      hi: g.horiz ? g.x2 : g.y2,
    }));
  const cutDoors = (horiz: boolean, coord: number, lo: number, hi: number): Interval[] => {
    let spans: Interval[] = [[lo, hi]];
    for (const db of doorBoxes) {
      if (db.horiz !== horiz || Math.abs(db.coord - coord) > EPS) continue;
      spans = subtractInterval(spans, db.lo, db.hi);
    }
    return spans;
  };
  const shared: SharedWall[] = [];
  for (let i = 0; i < rooms.length; i++)
    for (let j = i + 1; j < rooms.length; j++) {
      const w = sharedWall(rooms[i], rooms[j]);
      if (!w) continue;
      const horiz = w.sideA === "n" || w.sideA === "s";
      const lo = horiz ? w.x1 : w.y1;
      const hi = horiz ? w.x2 : w.y2;
      const coord = horiz ? w.y1 : w.x1;
      rem[i][w.sideA] = subtractInterval(rem[i][w.sideA], lo, hi);
      rem[j][w.sideB] = subtractInterval(rem[j][w.sideB], lo, hi);
      for (const [s0, s1] of cutDoors(horiz, coord, lo, hi)) {
        shared.push({
          ...w,
          x1: horiz ? s0 : coord,
          y1: horiz ? coord : s0,
          x2: horiz ? s1 : coord,
          y2: horiz ? coord : s1,
        });
      }
    }
  const own: WallLine[] = [];
  rooms.forEach((r, i) => {
    for (const side of WALL_SIDES) {
      const material = wallMaterial(r, side);
      const horiz = side === "n" || side === "s";
      const coord = side === "n" ? r.y : side === "s" ? r.y + r.h : side === "w" ? r.x : r.x + r.w;
      for (const [lo, hi] of rem[i][side]) {
        for (const [s0, s1] of cutDoors(horiz, coord, lo, hi)) {
          if (horiz) own.push({ x1: s0, y1: coord, x2: s1, y2: coord, material });
          else own.push({ x1: coord, y1: s0, x2: coord, y2: s1, material });
        }
      }
    }
  });
  return { own, shared };
}

export type SharedNeighbour = { room: FloorRoom; side: WallSide; shared: SharedWall };

// All touching neighbours along `side` of `room` on the same floor.
export function sharedNeighbours(
  room: FloorRoom,
  side: WallSide,
  rooms: FloorRoom[],
  firstFloor = "",
): SharedNeighbour[] {
  const rf = room.floor || firstFloor;
  const normRoom = { ...room, floor: rf };
  const out: SharedNeighbour[] = [];
  for (const o of rooms) {
    if (o.id === room.id) continue;
    const ofloor = o.floor || firstFloor;
    if (ofloor !== rf) continue;
    const s = sharedWall(normRoom, { ...o, floor: ofloor });
    if (s && s.sideA === side) out.push({ room: o, side: s.sideB, shared: s });
  }
  return out;
}

// Effective wall material for one room side: keeps the stronger material when touching sides of
// an older plan disagree and flags `differs` so the UI can show a hint.
export function effectiveWallMaterial(
  room: FloorRoom,
  side: WallSide,
  rooms: FloorRoom[],
  firstFloor = "",
): { material: WallMaterial; differs: boolean; neighbours: SharedNeighbour[] } {
  const own = wallMaterial(room, side);
  const neighbours = sharedNeighbours(room, side, rooms, firstFloor);
  let material = own;
  let differs = false;
  for (const nb of neighbours) {
    const nbMat = wallMaterial(nb.room, nb.side);
    if (nbMat !== own) differs = true;
    material = strongerWall(material, nbMat);
  }
  return { material, differs, neighbours };
}

// Writes `material` to `side` of `roomId` and to the touching side of every sharing neighbour on
// the same floor in one immutable update.
export function setSharedWall(
  rooms: FloorRoom[],
  roomId: string,
  side: WallSide,
  material: WallMaterial,
  firstFloor = "",
): FloorRoom[] {
  const target = rooms.find((r) => r.id === roomId);
  if (!target) return rooms;
  const neighbours = sharedNeighbours(target, side, rooms, firstFloor);
  const updates = new Map<string, Partial<Record<WallSide, WallMaterial>>>();
  updates.set(target.id, { [side]: material });
  for (const nb of neighbours) {
    updates.set(nb.room.id, { ...updates.get(nb.room.id), [nb.side]: material });
  }
  return rooms.map((r) => {
    const patch = updates.get(r.id);
    return patch ? { ...r, walls: { ...r.walls, ...patch } } : r;
  });
}

export type WallScope = "outside" | "inside" | "all";
export const wallScopeChoices: { value: WallScope; label: string }[] = [
  { value: "outside", label: "Outside walls" },
  { value: "inside", label: "Inside walls between rooms" },
  { value: "all", label: "All walls" },
];

// Sides of `room` that touch any other room on the same floor (including partial contacts).
export function innerSides(room: FloorRoom, rooms: FloorRoom[]): WallSide[] {
  const inner = new Set<WallSide>();
  for (const o of rooms) {
    if (o.id === room.id || (o.floor ?? "") !== (room.floor ?? "")) continue;
    const s = sharedWall(room, o);
    if (s) inner.add(s.sideA);
  }
  return WALL_SIDES.filter((side) => inner.has(side));
}

// Sides of `room` with no touching neighbour on the same floor.
export function outerSides(room: FloorRoom, rooms: FloorRoom[]): WallSide[] {
  const inner = new Set(innerSides(room, rooms));
  return WALL_SIDES.filter((side) => !inner.has(side));
}

export function targetedSides(room: FloorRoom, rooms: FloorRoom[], scope: WallScope): WallSide[] {
  if (scope === "outside") return outerSides(room, rooms);
  if (scope === "inside") return innerSides(room, rooms);
  return [...WALL_SIDES];
}

// Counts how many room sides and distinct rooms on the floor change when setting `scope` to `material`.
export function planBulkWallChange(
  rooms: FloorRoom[],
  scope: WallScope,
  material: WallMaterial,
): { walls: number; rooms: number } {
  let walls = 0,
    changedRooms = 0;
  for (const r of rooms) {
    const diff = targetedSides(r, rooms, scope).filter((s) => wallMaterial(r, s) !== material);
    if (diff.length > 0) {
      walls += diff.length;
      changedRooms++;
    }
  }
  return { walls, rooms: changedRooms };
}

// Returns updated rooms array with `scope` sides on `floorId` set to `material`.
export function applyBulkWallChange(
  allRooms: FloorRoom[],
  floorId: string,
  firstFloorId: string,
  scope: WallScope,
  material: WallMaterial,
): FloorRoom[] {
  const floorRooms = allRooms.filter((r) => (r.floor || firstFloorId) === floorId);
  return allRooms.map((r) => {
    if ((r.floor || firstFloorId) !== floorId) return r;
    const sides = targetedSides(r, floorRooms, scope).filter(
      (s) => wallMaterial(r, s) !== material,
    );
    if (sides.length === 0) return r;
    const walls: FloorWalls = { ...r.walls };
    for (const side of sides) walls[side] = material;
    return { ...r, walls };
  });
}

// Initial walls for a newly drawn room based on plan.default_wall (missing/drywall keeps JSON compact).
export function roomWallsForDefault(defaultWall?: WallMaterial): FloorWalls | undefined {
  if (!defaultWall || defaultWall === "drywall") return undefined;
  return { n: defaultWall, e: defaultWall, s: defaultWall, w: defaultWall };
}

// Room names are drawn at a fixed screen size; in a narrow room a single line would run into the
// neighbouring room. Shrink to fit the longest word, wrap at word boundaries, and let the caller
// clip the result to the room as a final guard.
export function fitRoomName(name: string, availPx: number) {
  const words = name.split(/\s+/).filter(Boolean);
  if (!words.length) return { fontPx: 11, lines: [""] };
  const longest = Math.max(...words.map((w) => w.length));
  const fontPx = Math.max(9, Math.min(13, availPx / (longest * 0.62)));
  const maxChars = Math.max(1, Math.floor(availPx / (fontPx * 0.62)));
  const lines: string[] = [];
  let cur = "";
  for (const w of words) {
    if (!cur) cur = w;
    else if ((cur + " " + w).length <= maxChars) cur += " " + w;
    else {
      lines.push(cur);
      cur = w;
    }
  }
  if (cur) lines.push(cur);
  return { fontPx, lines: lines.slice(0, 3) };
}

export const WALL_SNAP = 0.8,
  WALL_INSET = 0.15,
  PAD = 1.4; // PAD leaves room around the plan for APs on outer walls and their labels// Access points hang on walls, so a dragged AP snaps to the nearest wall of the room it is
// in (or next to) when it is within WALL_SNAP metres of it. Rooms often share walls, so an AP
// dropped inside a room is set just inside that room's wall (WALL_INSET) so it belongs to that
// room alone; one dropped outside every room sits on the outer wall.
export function snapToWall(rooms: FloorRoom[], x: number, y: number) {
  let best: { x: number; y: number; d: number; in: boolean } | null = null;
  for (const r of rooms) {
    const cx = Math.min(Math.max(x, r.x), r.x + r.w),
      cy = Math.min(Math.max(y, r.y), r.y + r.h);
    const inside = x > r.x && x < r.x + r.w && y > r.y && y < r.y + r.h,
      k = inside ? Math.min(WALL_INSET, r.w / 2, r.h / 2) : 0;
    const edges = [
      { x: r.x + k, y: cy, d: Math.abs(x - r.x) },
      { x: r.x + r.w - k, y: cy, d: Math.abs(x - r.x - r.w) },
      { x: cx, y: r.y + k, d: Math.abs(y - r.y) },
      { x: cx, y: r.y + r.h - k, d: Math.abs(y - r.y - r.h) },
    ];
    const near =
      x >= r.x - WALL_SNAP &&
      x <= r.x + r.w + WALL_SNAP &&
      y >= r.y - WALL_SNAP &&
      y <= r.y + r.h + WALL_SNAP;
    if (!near) continue;
    for (const e of edges)
      if (
        e.d <= WALL_SNAP &&
        (!best || (inside && !best.in) || (inside === best.in && e.d < best.d))
      )
        best = { ...e, in: inside };
  }
  return best ? { x: best.x, y: best.y } : { x, y };
}

const hash = (s: string) => {
  let h = 2166136261;
  for (const ch of s) {
    h ^= ch.charCodeAt(0);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
};
const frac = (v: number) => v - Math.floor(v);
// A client's dot goes in the room that holds the AP it is associated with (the nearest room if
// the AP sits outside every room). An AP on a wall shared by two rooms serves both, so its clients
// are spread over those rooms instead of all landing in the first one. Each device gets its own stable spot inside that room, nudged
// apart so dots (minD plan units) do not overlap. Not a measured position.
export function placeDots(
  rooms: FloorRoom[],
  items: { id: string; ap: { x: number; y: number }; room?: string }[],
  minD: number,
) {
  const out = new Map<string, { x: number; y: number; room: string }>(),
    taken = new Map<string, { x: number; y: number }[]>();
  for (const it of [...items].sort((a, b) => (a.id < b.id ? -1 : 1))) {
    const touching = rooms.filter((r) => inRoom(r, it.ap.x, it.ap.y, EPS)),
      forced = it.room ? rooms.find((r) => r.id === it.room) : undefined,
      room =
        forced ??
        (touching.length
          ? touching[hash(it.id) % touching.length]
          : [...rooms].sort(
              (a, b) =>
                Math.hypot(a.x + a.w / 2 - it.ap.x, a.y + a.h / 2 - it.ap.y) -
                Math.hypot(b.x + b.w / 2 - it.ap.x, b.y + b.h / 2 - it.ap.y),
            )[0]);
    if (!room) {
      out.set(it.id, {
        x: it.ap.x + (frac(hash(it.id) / 4294967296) - 0.5) * 2,
        y: it.ap.y + 0.3 + 0.6 * frac(hash(it.id + "y") / 4294967296),
        room: "",
      });
      continue;
    }
    const used = taken.get(room.id) ?? [],
      m = Math.min(0.4, room.w / 4, room.h / 4),
      h1 = hash(it.id) / 4294967296,
      h2 = hash(it.id + "y") / 4294967296;
    let best = { x: room.x + room.w / 2, y: room.y + room.h / 2 },
      bestD = -1;
    for (let k = 0; k < 40; k++) {
      const x = room.x + m + frac(h1 + k * 0.6180339887) * (room.w - 2 * m),
        y = room.y + m + frac(h2 + k * 0.7548776662) * (room.h - 2 * m);
      const d = used.length ? Math.min(...used.map((u) => Math.hypot(u.x - x, u.y - y))) : Infinity;
      if (d > bestD) {
        best = { x, y };
        bestD = d;
      }
      if (d >= minD) break;
    }
    used.push(best);
    taken.set(room.id, used);
    out.set(it.id, { ...best, room: room.name });
  }
  return out;
}

// The picture's drawn geometry: the shown part is `cr` (fractions); the full picture is drawn larger and clipped to it.
export function imageView(plan: Plan) {
  const cr = plan.image?.crop ?? FULL_CROP;
  return plan.image && plan.image.px_w && plan.image.px_h
    ? (() => {
        const fullW = plan.image.width_m / cr.w,
          fullH = (fullW * plan.image.px_h) / plan.image.px_w;
        return {
          ...plan.image,
          cr,
          fullW,
          fullH,
          fullX: plan.image.x - cr.x * fullW,
          fullY: plan.image.y - cr.y * fullH,
          h: fullH * cr.h,
        };
      })()
    : null;
}
export type ImgView = NonNullable<ReturnType<typeof imageView>>;

// Moves the picture, rooms and access points together so the top-left-most thing sits on the canvas corner (also pulls back anything that ended up before the origin, e.g. after widening a crop).
export function latch(p: Plan): Plan {
  if (!p.image) return p;
  const dx = Math.min(p.image.x, ...p.rooms.map((r) => r.x), ...p.placements.map((a) => a.x)),
    dy = Math.min(p.image.y, ...p.rooms.map((r) => r.y), ...p.placements.map((a) => a.y));
  if (dx === 0 && dy === 0) return p;
  const mx = dx,
    my = dy;
  return {
    ...p,
    image: { ...p.image, x: p.image.x - mx, y: p.image.y - my },
    rooms: p.rooms.map((r) => ({ ...r, x: r.x - mx, y: r.y - my })),
    placements: p.placements.map((a) => ({ ...a, x: a.x - mx, y: a.y - my })),
  };
}

// More than three dots in one spot are shown as one count bubble (the focused dot always stays visible).
export function clusterDots(dots: Dot[], near: number, keep: string) {
  const used = new Set<string>(),
    clusters: { x: number; y: number; dots: Dot[] }[] = [];
  for (const d of dots) {
    if (used.has(d.c.id) || d.c.id === keep) continue;
    const group = dots.filter(
      (o) => !used.has(o.c.id) && o.c.id !== keep && Math.hypot(o.x - d.x, o.y - d.y) <= near,
    );
    if (group.length > 3) {
      group.forEach((o) => used.add(o.c.id));
      clusters.push({
        x: group.reduce((s, o) => s + o.x, 0) / group.length,
        y: group.reduce((s, o) => s + o.y, 0) / group.length,
        dots: group,
      });
    }
  }
  return { singles: dots.filter((d) => !used.has(d.c.id)), clusters };
}

// Editing helpers: edges snap to other rooms' walls within SNAP_M, and a guide line is drawn on the wall they land on.
export const SNAP_M = 0.25;
export type Guides = { x?: number; y?: number };
export const HANDLES = ["nw", "n", "ne", "e", "se", "s", "sw", "w"] as const;
export type Handle = (typeof HANDLES)[number];
export const handlePos = (r: FloorRoom, h: Handle) => ({
  x: h.includes("w") ? r.x : h.includes("e") ? r.x + r.w : r.x + r.w / 2,
  y: h.includes("n") ? r.y : h.includes("s") ? r.y + r.h : r.y + r.h / 2,
});
export function edgeSnap(vals: number[], to: number[]): { d: number; at: number } | null {
  let best: { d: number; at: number } | null = null;
  for (const v of vals)
    for (const t of to) {
      const d = t - v;
      if (Math.abs(d) <= SNAP_M && (!best || Math.abs(d) < Math.abs(best.d))) best = { d, at: t };
    }
  return best;
}
export function wallsOf(rooms: FloorRoom[], skip: string) {
  const o = rooms.filter((r) => r.id !== skip);
  return { xs: o.flatMap((r) => [r.x, r.x + r.w]), ys: o.flatMap((r) => [r.y, r.y + r.h]) };
}

export type ForeignRouterMapNode = {
  id: string;
  name: string;
  detail: string;
  x: number;
  y: number;
};

// Computes a deterministic read-only canvas position for the unmanaged foreign router (AO5).
// Never stored in floor_plan.placements (the Go handler requires enrolled device UUIDs).
export function foreignRouterCanvasPos(
  rooms: Pick<FloorRoom, "x" | "y" | "w" | "h">[],
  placements: Pick<FloorPlacement, "x" | "y">[],
): { x: number; y: number } {
  if (rooms.length === 0) {
    let x = 2.2;
    const y = 1.5;
    while (placements.some((p) => Math.hypot(p.x - x, p.y - y) < 1.3)) x += 2.2;
    return { x, y };
  }
  const minX = Math.min(...rooms.map((r) => r.x));
  const maxX = Math.max(...rooms.map((r) => r.x + r.w));
  const maxY = Math.max(...rooms.map((r) => r.y + r.h));
  // Keep right and clear of the bottom-left SVG ScaleBar even on narrow 390 px screens.
  let x = Math.max(minX + 4.8, maxX - 1.8);
  const y = maxY + 1.1;
  while (placements.some((p) => Math.hypot(p.x - x, p.y - y) < 1.3)) x += 2.4;
  return { x, y };
}
