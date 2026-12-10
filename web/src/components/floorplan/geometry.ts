import type {
  DoorMaterial,
  DoorState,
  FloorDoor,
  FloorPlacement,
  FloorPlan as Plan,
  FloorRoom,
  FloorWalls,
  FreeWall,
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
  "room" | "ap" | "door" | "rhandle" | "draw" | "wall" | "image" | "imgsize" | "cropa" | "cropb";
export type Drag = {
  kind: DragKind;
  key: string;
  dx: number;
  dy: number;
  extent: { x: number; y: number };
};
export type Dot = { c: WifiClient; x: number; y: number; room: string };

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
  { value: "coated_glass", label: "Tinted or energy-saving glass" },
  { value: "metal", label: "Metal (lift, cabinet, foil)" },
];
// Typical loss in dB per material (2.4 GHz, 5 GHz). Mirrors cmd/openmanage/floor_plan.go; the server
// computes the estimate and these numbers only fill the Expert table's starting values.
export const DEFAULT_LOSS: Record<string, [number, number]> = {
  open: [0, 0],
  glass: [2, 3],
  drywall: [3, 5],
  wood: [4, 6],
  brick: [6, 10],
  concrete: [10, 16],
  coated_glass: [10, 18],
  metal: [20, 30],
  "door:wood": [3, 4],
  "door:solid_wood": [5, 7],
  "door:glass": [2, 3],
  "door:metal": [12, 18],
};
export const SLAB_LOSS = { concrete: [15, 20], wood: [6, 9] } as const;
export const FREE_WALL_MIN = 0.1;
// Plain hint under each material: how much of the signal it stops.
export const wallBlocks: Record<WallMaterial, string> = {
  open: "blocks nothing",
  glass: "blocks a little",
  drywall: "blocks a little",
  wood: "blocks a little",
  brick: "blocks some",
  concrete: "blocks a lot",
  coated_glass: "blocks a lot",
  metal: "blocks almost everything",
};
// A stronger wall loses more signal; a shared edge keeps the stronger material of the two rooms.
const wallRank: Record<WallMaterial, number> = {
  open: 0,
  glass: 1,
  drywall: 2,
  wood: 3,
  brick: 4,
  concrete: 5,
  coated_glass: 6,
  metal: 7,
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
export function sharedWall(a: FloorRoom, b: FloorRoom, firstFloor = ""): SharedWall | null {
  if ((a.floor || firstFloor) !== (b.floor || firstFloor)) return null;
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
export const doorChoices: { value: DoorMaterial; label: string }[] = [
  { value: "wood", label: "Wood" },
  { value: "solid_wood", label: "Heavy wood" },
  { value: "glass", label: "Glass" },
  { value: "metal", label: "Metal or fire door" },
  { value: "none", label: "No door (doorway)" },
];
// Old plans carry only kind: doorway = no door, door = wood (shut), glass = glass (shut).
export function doorMaterialOf(d: FloorDoor): DoorMaterial {
  if (d.material) return d.material;
  return d.kind === "doorway" ? "none" : d.kind === "glass" ? "glass" : "wood";
}
export function doorStateOf(d: FloorDoor): DoorState {
  if (d.material) return d.state ?? "closed";
  return d.kind === "doorway" ? "open" : "closed";
}
export function doorLabel(d: FloorDoor): string {
  const m = doorMaterialOf(d);
  if (m === "none") return "Doorway";
  const name = doorChoices.find((c) => c.value === m)?.label ?? "Door";
  return `${name}${name.toLowerCase().includes("door") ? "" : " door"}, ${doorStateOf(d)}`;
}
// A door that currently lets signal through like a doorway.
export const doorIsOpen = (d: FloorDoor): boolean =>
  doorMaterialOf(d) === "none" || doorStateOf(d) === "open";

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

// Returns the enclosing exposed [lo, hi] interval along `side` of `room` (in room-local metres)
// outside open same-group joins, falling back to [0, sideLen] when no exposed span exists.
export function doorExposedBounds(
  room: FloorRoom,
  side: WallSide,
  at: number,
  width: number,
  rooms: FloorRoom[],
  firstFloor = "",
): { lo: number; hi: number } {
  const sideLen = roomSideLen(room, side);
  if (!room.group || !rooms.length) return { lo: 0, hi: sideLen };
  const exposed = exposedWallIntervals(room, side, rooms, firstFloor);
  if (!exposed.length) return { lo: 0, hi: sideLen };
  const origin = side === "n" || side === "s" ? room.x : room.y;
  const spans = exposed
    .map(([e0, e1]): Interval => [Math.max(0, e0 - origin), Math.min(sideLen, e1 - origin)])
    .filter(([a, b]) => b - a > EPS);
  if (!spans.length) return { lo: 0, hi: sideLen };
  const mid = at + width / 2;
  const hit =
    spans.find(([a, b]) => mid >= a - EPS && mid <= b + EPS) ??
    spans.reduce((best, s) => {
      const distS = mid < s[0] ? s[0] - mid : mid > s[1] ? mid - s[1] : 0;
      const distB = mid < best[0] ? best[0] - mid : mid > best[1] ? mid - best[1] : 0;
      return distS < distB ? s : best;
    });
  return { lo: hit[0], hi: hit[1] };
}

// Clamps a door's width and offset into the enclosing exposed wall segment on a partially-joined wall.
export function clampDoorToExposed(
  room: FloorRoom,
  side: WallSide,
  at: number,
  width: number,
  rooms: FloorRoom[],
  firstFloor = "",
): { at: number; width: number } {
  const sideLen = roomSideLen(room, side);
  const { lo, hi } = doorExposedBounds(room, side, at, width, rooms, firstFloor);
  const spanLen = hi - lo;
  const maxW = spanLen >= DOOR_MIN_W ? Math.min(sideLen, spanLen) : sideLen;
  const w = Math.min(Math.max(DOOR_MIN_W, width), maxW);
  const minAt = spanLen >= DOOR_MIN_W ? lo : 0;
  const maxAt = spanLen >= DOOR_MIN_W ? Math.max(lo, hi - w) : Math.max(0, sideLen - w);
  return { at: Math.min(Math.max(minAt, at), maxAt), width: w };
}

export function doorAtFromPoint(
  room: FloorRoom,
  side: WallSide,
  x: number,
  y: number,
  width: number,
  snap = true,
  rooms: FloorRoom[] = [],
  firstFloor = "",
): number {
  const sideLen = roomSideLen(room, side);
  const offset = side === "n" || side === "s" ? x - room.x : y - room.y;
  const { lo, hi } = doorExposedBounds(room, side, offset - width / 2, width, rooms, firstFloor);
  const spanLen = hi - lo;
  const w = Math.min(width, spanLen >= DOOR_MIN_W ? spanLen : sideLen);
  const raw = offset - w / 2;
  const snapped = snap ? Math.round(raw * 20) / 20 : raw;
  const minAt = spanLen >= DOOR_MIN_W ? lo : 0;
  const maxAt = spanLen >= DOOR_MIN_W ? Math.max(lo, hi - w) : Math.max(0, sideLen - w);
  return Math.min(Math.max(minAt, snapped), maxAt);
}

export type Pt = { x: number; y: number };

// True when two rooms belong to the same joined L-shaped group on the same floor.
export function sameGroup(a: FloorRoom, b: FloorRoom, firstFloor = ""): boolean {
  return Boolean(
    a.group &&
    b.group &&
    a.group === b.group &&
    (a.floor || firstFloor) === (b.floor || firstFloor),
  );
}

export type RoomGroup = {
  key: string;
  id: string;
  name: string;
  primary: FloorRoom;
  parts: FloorRoom[];
  area: number;
  bounds: { x: number; y: number; w: number; h: number };
};

// Returns all parts belonging to `room`'s joined group on the same floor, or `[room]` if ungrouped.
export function groupParts(rooms: FloorRoom[], room: FloorRoom, firstFloor = ""): FloorRoom[] {
  if (!room.group) return [room];
  const fl = room.floor || firstFloor;
  return rooms.filter((r) => r.group === room.group && (r.floor || firstFloor) === fl);
}

// Collapses joined room parts sharing a non-empty `group` on the same floor into one logical
// room, picking the largest-area part (tie-breaking by slice order) as primary to match Go.
export function roomGroups(rooms: FloorRoom[], firstFloor = ""): RoomGroup[] {
  const groups: RoomGroup[] = [];
  const byGroup = new Map<string, number>();
  for (const r of rooms) {
    if (!r.group) {
      groups.push({
        key: "room:" + r.id,
        id: r.id,
        name: r.name,
        primary: r,
        parts: [r],
        area: r.w * r.h,
        bounds: { x: r.x, y: r.y, w: r.w, h: r.h },
      });
      continue;
    }
    const key = (r.floor || firstFloor) + "\0" + r.group;
    const idx = byGroup.get(key);
    if (idx === undefined) {
      byGroup.set(key, groups.length);
      groups.push({
        key,
        id: r.id,
        name: r.name,
        primary: r,
        parts: [r],
        area: r.w * r.h,
        bounds: { x: r.x, y: r.y, w: r.w, h: r.h },
      });
      continue;
    }
    const g = groups[idx];
    g.parts.push(r);
    g.area += r.w * r.h;
    const x1 = Math.min(g.bounds.x, r.x);
    const y1 = Math.min(g.bounds.y, r.y);
    const x2 = Math.max(g.bounds.x + g.bounds.w, r.x + r.w);
    const y2 = Math.max(g.bounds.y + g.bounds.h, r.y + r.h);
    g.bounds = { x: x1, y: y1, w: x2 - x1, h: y2 - y1 };
    if (r.w * r.h > g.primary.w * g.primary.h) {
      g.primary = r;
      g.id = r.id;
      g.name = r.name;
    }
  }
  return groups;
}

export function canonicalRoom(
  roomId: string,
  rooms: FloorRoom[],
  firstFloor = "",
): FloorRoom | undefined {
  for (const g of roomGroups(rooms, firstFloor)) {
    if (g.parts.some((p) => p.id === roomId)) return g.primary;
  }
  return undefined;
}

function clusterCoords(vals: number[]): number[] {
  const sorted = [...vals].sort((a, b) => a - b);
  const out: number[] = [];
  let start = -Infinity;
  for (const v of sorted) {
    if (out.length === 0 || v - start > EPS) {
      start = v;
      out.push(Math.round(v * 1e4) / 1e4);
    }
  }
  return out;
}

function coordIndex(coords: number[], v: number): number {
  let best = 0;
  let bestD = Infinity;
  for (let i = 0; i < coords.length; i++) {
    const d = Math.abs(coords[i] - v);
    if (d < bestD) {
      bestD = d;
      best = i;
    }
  }
  return best;
}

// Rectilinear union boundary loops for a set of touching rectangular parts, cancelling shared
// internal edges (within EPS = 1 cm) and simplifying collinear vertices.
export function unionOutlineLoops(parts: FloorRoom[]): Pt[][] {
  if (!parts.length) return [];
  const xs = clusterCoords(parts.flatMap((p) => [p.x, p.x + p.w]));
  const ys = clusterCoords(parts.flatMap((p) => [p.y, p.y + p.h]));
  const nx = xs.length - 1;
  const ny = ys.length - 1;
  if (nx <= 0 || ny <= 0) return [];
  const filled: boolean[][] = Array.from({ length: ny }, () => Array(nx).fill(false));
  for (const p of parts) {
    const ix0 = coordIndex(xs, p.x);
    const ix1 = coordIndex(xs, p.x + p.w);
    const iy0 = coordIndex(ys, p.y);
    const iy1 = coordIndex(ys, p.y + p.h);
    for (let iy = iy0; iy < iy1; iy++) {
      for (let ix = ix0; ix < ix1; ix++) filled[iy][ix] = true;
    }
  }
  const has = (ix: number, iy: number) =>
    ix >= 0 && ix < nx && iy >= 0 && iy < ny && filled[iy][ix];
  // Directions in SVG +y-down coordinates keep filled interior on the right: 0=E, 1=S, 2=W, 3=N.
  type GridEdge = { x1: number; y1: number; x2: number; y2: number; dir: number };
  const edges: GridEdge[] = [];
  for (let iy = 0; iy < ny; iy++) {
    for (let ix = 0; ix < nx; ix++) {
      if (!filled[iy][ix]) continue;
      if (!has(ix, iy - 1)) edges.push({ x1: ix, y1: iy, x2: ix + 1, y2: iy, dir: 0 });
      if (!has(ix + 1, iy)) edges.push({ x1: ix + 1, y1: iy, x2: ix + 1, y2: iy + 1, dir: 1 });
      if (!has(ix, iy + 1)) edges.push({ x1: ix + 1, y1: iy + 1, x2: ix, y2: iy + 1, dir: 2 });
      if (!has(ix - 1, iy)) edges.push({ x1: ix, y1: iy + 1, x2: ix, y2: iy, dir: 3 });
    }
  }
  const byStart = new Map<string, number[]>();
  edges.forEach((e, idx) => {
    const k = `${e.x1},${e.y1}`;
    const list = byStart.get(k);
    if (list) list.push(idx);
    else byStart.set(k, [idx]);
  });
  const used = Array(edges.length).fill(false);
  const loops: Pt[][] = [];
  for (let startIdx = 0; startIdx < edges.length; startIdx++) {
    if (used[startIdx]) continue;
    const raw: Pt[] = [];
    let curIdx = startIdx;
    while (true) {
      used[curIdx] = true;
      const e = edges[curIdx];
      raw.push({ x: xs[e.x1], y: ys[e.y1] });
      const candidates = byStart.get(`${e.x2},${e.y2}`) ?? [];
      const order = [(e.dir + 1) % 4, e.dir, (e.dir + 3) % 4, (e.dir + 2) % 4];
      let nextIdx = -1;
      for (const wantDir of order) {
        const match = candidates.find(
          (idx) => (idx === startIdx || !used[idx]) && edges[idx].dir === wantDir,
        );
        if (match !== undefined) {
          nextIdx = match;
          break;
        }
      }
      if (nextIdx === -1 || nextIdx === startIdx) break;
      curIdx = nextIdx;
    }
    const simplified: Pt[] = [];
    for (let i = 0; i < raw.length; i++) {
      const prev = raw[(i - 1 + raw.length) % raw.length];
      const cur = raw[i];
      const next = raw[(i + 1) % raw.length];
      const sameX = Math.abs(prev.x - cur.x) < 1e-6 && Math.abs(cur.x - next.x) < 1e-6;
      const sameY = Math.abs(prev.y - cur.y) < 1e-6 && Math.abs(cur.y - next.y) < 1e-6;
      if (!sameX && !sameY) simplified.push(cur);
    }
    if (simplified.length >= 3) loops.push(simplified);
  }
  return loops;
}

export function unionOutlinePath(parts: FloorRoom[]): string {
  return unionOutlineLoops(parts)
    .map((loop) => loop.map((pt, i) => `${i === 0 ? "M" : "L"}${pt.x} ${pt.y}`).join(" ") + " Z")
    .join(" ");
}

// Portions along `side` of `room` that are NOT covered by an open join to a same-group neighbour.
export function exposedWallIntervals(
  room: FloorRoom,
  side: WallSide,
  rooms: FloorRoom[],
  firstFloor = "",
): Interval[] {
  const horiz = side === "n" || side === "s";
  let rem: Interval[] = horiz ? [[room.x, room.x + room.w]] : [[room.y, room.y + room.h]];
  const rf = room.floor || firstFloor;
  const normRoom = { ...room, floor: rf };
  for (const o of rooms) {
    if (o.id === room.id || !sameGroup(room, o, firstFloor)) continue;
    const s = sharedWall(normRoom, { ...o, floor: o.floor || firstFloor });
    if (!s || s.sideA !== side) continue;
    rem = subtractInterval(rem, horiz ? s.x1 : s.y1, horiz ? s.x2 : s.y2);
  }
  return rem;
}

export function sideJoinState(
  room: FloorRoom,
  side: WallSide,
  rooms: FloorRoom[],
  firstFloor = "",
): "none" | "partial" | "open" {
  if (!room.group) return "none";
  const exposed = exposedWallIntervals(room, side, rooms, firstFloor);
  if (exposed.length === 0) return "open";
  const totalExposed = exposed.reduce((s, [a, b]) => s + (b - a), 0);
  return totalExposed < roomSideLen(room, side) - EPS ? "partial" : "none";
}

// True when `parts` all share a floor and form one edge-connected component.
export function isGroupConnected(parts: FloorRoom[], firstFloor = ""): boolean {
  if (parts.length <= 1) return true;
  const fl = parts[0].floor || firstFloor;
  const norm = parts.map((p) => ({ ...p, floor: p.floor || firstFloor }));
  if (norm.some((p) => p.floor !== fl)) return false;
  const seen = new Set<number>([0]);
  const queue = [0];
  while (queue.length > 0) {
    const cur = queue.shift()!;
    for (let i = 0; i < norm.length; i++) {
      if (seen.has(i)) continue;
      if (sharedWall(norm[cur], norm[i])) {
        seen.add(i);
        queue.push(i);
      }
    }
  }
  return seen.size === norm.length;
}

// Neighbouring rooms on the same floor that touch `room` along a shared edge and are not already joined to it.
export function touchingJoinCandidates(
  room: FloorRoom,
  rooms: FloorRoom[],
  firstFloor = "",
): FloorRoom[] {
  const rf = room.floor || firstFloor;
  const normRoom = { ...room, floor: rf };
  return rooms.filter(
    (o) =>
      o.id !== room.id &&
      (o.floor || firstFloor) === rf &&
      !sameGroup(room, o, firstFloor) &&
      sharedWall(normRoom, { ...o, floor: rf }) !== null,
  );
}

// Removes any doors that lie entirely on an open same-group join (where no wall exists).
export function sanitizeGroupDoors(
  doors: FloorDoor[] | undefined,
  rooms: FloorRoom[],
  firstFloor = "",
): FloorDoor[] | undefined {
  if (!doors?.length) return undefined;
  const byId = new Map(rooms.map((r) => [r.id, r]));
  const kept = doors.filter((d) => {
    const r = byId.get(d.room);
    if (!r) return false;
    if (!r.group) return true;
    const exposed = exposedWallIntervals(r, d.side, rooms, firstFloor);
    const origin = d.side === "n" || d.side === "s" ? r.x : r.y;
    const dLo = origin + d.at;
    const dHi = dLo + d.width;
    return exposed.some(([e0, e1]) => Math.min(e1, dHi) - Math.max(e0, dLo) > EPS);
  });
  return kept.length ? kept : undefined;
}

// Joins two touching rooms (or their existing groups) into one logical room in a single step,
// picking a shared canonical name and removing doors caught inside the now-open inner join.
export function joinRooms(plan: Plan, idA: string, idB: string, firstFloor = ""): Plan | null {
  const a = plan.rooms.find((r) => r.id === idA);
  const b = plan.rooms.find((r) => r.id === idB);
  if (!a || !b || a.id === b.id) return null;
  const fl = a.floor || firstFloor;
  if ((b.floor || firstFloor) !== fl || sameGroup(a, b, firstFloor)) return null;
  if (!sharedWall({ ...a, floor: fl }, { ...b, floor: fl })) return null;
  const partsA = groupParts(plan.rooms, a, firstFloor);
  const partsB = groupParts(plan.rooms, b, firstFloor);
  const moveIds = new Set([...partsA.map((p) => p.id), ...partsB.map((p) => p.id)]);
  const usedGroups = new Set(plan.rooms.map((r) => r.group).filter(Boolean));
  let groupId = a.group || b.group || `g_${a.id.slice(0, 34)}`;
  if (!a.group && !b.group && usedGroups.has(groupId)) {
    let n = 1;
    const base = groupId.slice(0, 34);
    while (usedGroups.has(`${base}_${n}`)) n++;
    groupId = `${base}_${n}`;
  }
  const mergedParts = [...partsA, ...partsB];
  const largest = mergedParts.reduce((best, p) => (p.w * p.h > best.w * best.h ? p : best), a);
  const canonicalName = largest.name;
  const rooms = plan.rooms.map((r) =>
    moveIds.has(r.id) ? { ...r, group: groupId, name: canonicalName } : r,
  );
  const doors = sanitizeGroupDoors(plan.doors, rooms, firstFloor);
  return { ...plan, rooms, doors };
}

// Removes `roomId` from its joined group (dissolving singleton groups and disconnected remnants).
export function splitRoom(plan: Plan, roomId: string, firstFloor = ""): Plan | null {
  const target = plan.rooms.find((r) => r.id === roomId);
  if (!target?.group) return null;
  const members = groupParts(plan.rooms, target, firstFloor);
  const rest = members.filter((m) => m.id !== target.id);
  const dissolveAll = rest.length <= 1 || !isGroupConnected(rest, firstFloor);
  const clearIds = new Set(dissolveAll ? members.map((m) => m.id) : [target.id]);
  const baseName = target.name;
  const rooms = plan.rooms.map((r) => {
    if (!clearIds.has(r.id)) return r;
    const { group: _g, ...plain } = r;
    if (r.id === target.id && members.some((m) => m.id !== target.id && m.name === baseName)) {
      return { ...plain, name: `${baseName} (part)`.slice(0, 60) };
    }
    return plain;
  });
  return { ...plan, rooms };
}

// Finds the closest exposed room wall within `maxDist` metres of `(x, y)` for placing a door,
// skipping edges fully covered by open same-group joins.
export function hitWallForDoor(
  rooms: FloorRoom[],
  x: number,
  y: number,
  maxDist = 0.5,
  firstFloor = "",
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
      const exposed = exposedWallIntervals(r, c.side, rooms, firstFloor);
      if (exposed.length === 0) continue;
      const origin = c.side === "n" || c.side === "s" ? r.x : r.y;
      const coord = origin + c.offset;
      if (!exposed.some(([lo, hi]) => coord >= lo - EPS && coord <= hi + EPS)) continue;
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
  firstFloor = "",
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
      const w = sharedWall(rooms[i], rooms[j], firstFloor);
      if (!w) continue;
      const horiz = w.sideA === "n" || w.sideA === "s";
      const lo = horiz ? w.x1 : w.y1;
      const hi = horiz ? w.x2 : w.y2;
      const coord = horiz ? w.y1 : w.x1;
      rem[i][w.sideA] = subtractInterval(rem[i][w.sideA], lo, hi);
      rem[j][w.sideB] = subtractInterval(rem[j][w.sideB], lo, hi);
      if (sameGroup(rooms[i], rooms[j], firstFloor)) continue;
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

// Splits an axis-aligned free wall against any collinear doors (matching reach.go's 0.01 m
// tolerance) so the visible wall stroke leaves doorways open; diagonal walls stay intact.
export function freeWallSegments(
  wall: FreeWall,
  doors: FloorDoor[],
  rooms: FloorRoom[],
): { x1: number; y1: number; x2: number; y2: number }[] {
  const horiz = Math.abs(wall.y1 - wall.y2) <= EPS;
  const vert = !horiz && Math.abs(wall.x1 - wall.x2) <= EPS;
  if (!horiz && !vert) {
    return [{ x1: wall.x1, y1: wall.y1, x2: wall.x2, y2: wall.y2 }];
  }
  const coord = horiz ? (wall.y1 + wall.y2) / 2 : (wall.x1 + wall.x2) / 2;
  const lo = horiz ? Math.min(wall.x1, wall.x2) : Math.min(wall.y1, wall.y2);
  const hi = horiz ? Math.max(wall.x1, wall.x2) : Math.max(wall.y1, wall.y2);
  let spans: Interval[] = [[lo, hi]];
  let cut = false;
  for (const d of doors) {
    const g = doorGeometry(d, rooms);
    if (!g || g.horiz !== horiz) continue;
    const dCoord = horiz ? g.y1 : g.x1;
    if (Math.abs(dCoord - coord) > EPS) continue;
    const dLo = horiz ? g.x1 : g.y1;
    const dHi = horiz ? g.x2 : g.y2;
    if (dHi <= lo + EPS || dLo >= hi - EPS) continue;
    cut = true;
    spans = subtractInterval(spans, dLo, dHi);
  }
  if (!cut) {
    return [{ x1: wall.x1, y1: wall.y1, x2: wall.x2, y2: wall.y2 }];
  }
  return spans.map(([s0, s1]) =>
    horiz ? { x1: s0, y1: coord, x2: s1, y2: coord } : { x1: coord, y1: s0, x2: coord, y2: s1 },
  );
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
    if (o.id === room.id || sameGroup(room, o, firstFloor)) continue;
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

// Sides of `room` that touch any room outside its own group on the same floor.
// Sides 100% covered by an internal join to the same group are neither inner nor outer walls.
export function innerSides(room: FloorRoom, rooms: FloorRoom[], firstFloor = ""): WallSide[] {
  const inner = new Set<WallSide>();
  const rf = room.floor || firstFloor;
  for (const o of rooms) {
    if (o.id === room.id || (o.floor || firstFloor) !== rf || sameGroup(room, o, firstFloor)) {
      continue;
    }
    const s = sharedWall(room, o, firstFloor);
    if (s && exposedWallIntervals(room, s.sideA, rooms, firstFloor).length > 0) inner.add(s.sideA);
  }
  return WALL_SIDES.filter((side) => inner.has(side));
}

// Sides of `room` with exposed wall and no touching neighbour outside its own group.
export function outerSides(room: FloorRoom, rooms: FloorRoom[], firstFloor = ""): WallSide[] {
  const inner = new Set(innerSides(room, rooms, firstFloor));
  return WALL_SIDES.filter(
    (side) => !inner.has(side) && exposedWallIntervals(room, side, rooms, firstFloor).length > 0,
  );
}

export function targetedSides(
  room: FloorRoom,
  rooms: FloorRoom[],
  scope: WallScope,
  firstFloor = "",
): WallSide[] {
  if (scope === "outside") return outerSides(room, rooms, firstFloor);
  if (scope === "inside") return innerSides(room, rooms, firstFloor);
  return WALL_SIDES.filter(
    (side) => exposedWallIntervals(room, side, rooms, firstFloor).length > 0,
  );
}

// Counts how many room sides and distinct rooms on the floor change when setting `scope` to `material`.
export function planBulkWallChange(
  rooms: FloorRoom[],
  scope: WallScope,
  material: WallMaterial,
  firstFloor = "",
): { walls: number; rooms: number } {
  let walls = 0,
    changedRooms = 0;
  for (const r of rooms) {
    const diff = targetedSides(r, rooms, scope, firstFloor).filter(
      (s) => wallMaterial(r, s) !== material,
    );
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
    const sides = targetedSides(r, floorRooms, scope, firstFloorId).filter(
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
// placementRoom resolves which room on the current floor owns an AP placement:
// explicit room_id wins when valid on this floor, otherwise strict interior containment,
// otherwise within a small 5 cm wall tolerance.
export function placementRoom(
  ap: FloorPlacement,
  floorRooms: FloorRoom[],
  firstFloor = "",
): FloorRoom | undefined {
  if (ap.room_id) {
    const explicit = floorRooms.find((r) => r.id === ap.room_id);
    if (explicit) return canonicalRoom(explicit.id, floorRooms, firstFloor) ?? explicit;
  }
  const strict = floorRooms.find(
    (r) => ap.x > r.x && ap.x < r.x + r.w && ap.y > r.y && ap.y < r.y + r.h,
  );
  if (strict) return canonicalRoom(strict.id, floorRooms, firstFloor) ?? strict;
  const near = floorRooms.find((r) => inRoom(r, ap.x, ap.y, 0.05));
  return near ? (canonicalRoom(near.id, floorRooms, firstFloor) ?? near) : undefined;
}

export function snapToWall(rooms: FloorRoom[], x: number, y: number) {
  let best: { x: number; y: number; d: number; in: boolean; room_id?: string } | null = null;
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
        best = { ...e, in: inside, room_id: inside ? r.id : undefined };
  }
  if (best) return { x: best.x, y: best.y, room_id: best.room_id };
  const inside = rooms.find((r) => x > r.x && x < r.x + r.w && y > r.y && y < r.y + r.h);
  return { x, y, room_id: inside?.id };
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
// are spread over those rooms instead of all landing in the first one. Joined room parts count as
// one logical room. Each device gets its own stable spot inside that room, nudged apart so dots
// (minD plan units) do not overlap. Not a measured position.
export function placeDots(
  rooms: FloorRoom[],
  items: { id: string; ap: { x: number; y: number }; room?: string }[],
  minD: number,
  firstFloor = "",
) {
  const out = new Map<string, { x: number; y: number; room: string }>(),
    taken = new Map<string, { x: number; y: number }[]>();
  const groups = roomGroups(rooms, firstFloor);
  const byPartId = new Map<string, RoomGroup>();
  for (const g of groups) for (const p of g.parts) byPartId.set(p.id, g);
  for (const it of [...items].sort((a, b) => (a.id < b.id ? -1 : 1))) {
    const touchingGroups: RoomGroup[] = [];
    const seenKeys = new Set<string>();
    for (const r of rooms) {
      if (!inRoom(r, it.ap.x, it.ap.y, EPS)) continue;
      const g = byPartId.get(r.id);
      if (g && !seenKeys.has(g.key)) {
        seenKeys.add(g.key);
        touchingGroups.push(g);
      }
    }
    const forced = it.room ? byPartId.get(it.room) : undefined;
    const nearestPart = [...rooms].sort(
      (a, b) =>
        Math.hypot(a.x + a.w / 2 - it.ap.x, a.y + a.h / 2 - it.ap.y) -
        Math.hypot(b.x + b.w / 2 - it.ap.x, b.y + b.h / 2 - it.ap.y),
    )[0];
    const group =
      forced ??
      (touchingGroups.length
        ? touchingGroups[hash(it.id) % touchingGroups.length]
        : nearestPart
          ? byPartId.get(nearestPart.id)
          : undefined);
    if (!group) {
      out.set(it.id, {
        x: it.ap.x + (frac(hash(it.id) / 4294967296) - 0.5) * 2,
        y: it.ap.y + 0.3 + 0.6 * frac(hash(it.id + "y") / 4294967296),
        room: "",
      });
      continue;
    }
    const used = taken.get(group.key) ?? [],
      h1 = hash(it.id) / 4294967296,
      h2 = hash(it.id + "y") / 4294967296;
    let best = {
        x: group.primary.x + group.primary.w / 2,
        y: group.primary.y + group.primary.h / 2,
      },
      bestD = -1;
    for (let k = 0; k < 40; k++) {
      const part = group.parts[k % group.parts.length];
      const m = Math.min(0.4, part.w / 4, part.h / 4);
      const x = part.x + m + frac(h1 + k * 0.6180339887) * (part.w - 2 * m),
        y = part.y + m + frac(h2 + k * 0.7548776662) * (part.h - 2 * m);
      const d = used.length ? Math.min(...used.map((u) => Math.hypot(u.x - x, u.y - y))) : Infinity;
      if (d > bestD) {
        best = { x, y };
        bestD = d;
      }
      if (d >= minD) break;
    }
    used.push(best);
    taken.set(group.key, used);
    out.set(it.id, { ...best, room: group.name });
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

export function wallsOutsideGroup(rooms: FloorRoom[], skipIds: Set<string>) {
  const o = rooms.filter((r) => !skipIds.has(r.id));
  return { xs: o.flatMap((r) => [r.x, r.x + r.w]), ys: o.flatMap((r) => [r.y, r.y + r.h]) };
}

// Free check when moving all parts of a joined group together: parts stay inside [0, MAX]
// and never overlap any room outside their own group on the same floor.
export function isGroupFree(
  movedParts: FloorRoom[],
  allRooms: FloorRoom[],
  firstFloor = "",
): boolean {
  const ids = new Set(movedParts.map((p) => p.id));
  for (const m of movedParts) {
    if (m.x < 0 || m.y < 0 || m.x + m.w > MAX || m.y + m.h > MAX) return false;
    const fl = m.floor || firstFloor;
    if (allRooms.some((o) => !ids.has(o.id) && (o.floor || firstFloor) === fl && overlaps(m, o))) {
      return false;
    }
  }
  return true;
}

// An L-shaped room as two touching rectangles that share one group, so it reads as one room.
// `x`,`y` is the top-left of the L's bounding box; the leg runs down the left side.
export function lShapeParts(
  id: string,
  name: string,
  x: number,
  y: number,
): Pick<FloorRoom, "id" | "name" | "x" | "y" | "w" | "h" | "group">[] {
  const group = `g_${id}`.slice(0, 40);
  const arm = 5 * FT;
  return [
    { id: id + "a", name, group, x, y, w: arm, h: 12 * FT },
    { id: id + "b", name, group, x: x + arm, y: y + 12 * FT - arm, w: 7 * FT, h: arm },
  ];
}
