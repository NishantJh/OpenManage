import type { FloorPlacement, FloorRoom, ReachAP, ReachGrid, ReachView } from "../../types";

// Pure helpers for the reach layer (UX10d, M3). The server sends 72 rays per band and access point,
// each ending where the signal falls to that band's floor; everything here reads those numbers
// and never models walls in the browser.
const TAU = Math.PI * 2;

export type ReachBandLabel = "Strong" | "Good" | "Weak";
export type ReachBandKey = "strong" | "usable" | "weak";
export type RectBox = { x: number; y: number; w: number; h: number };

const bandRank: Record<ReachBandLabel, number> = {
  Weak: 0,
  Good: 1,
  Strong: 2,
};

export function bandKeyForLabel(label: ReachBandLabel): ReachBandKey {
  return label === "Good" ? "usable" : label === "Strong" ? "strong" : "weak";
}

export function reachBandForDBm(dbm: number, floors: ReachView["floors"]): ReachBandLabel {
  if (dbm >= floors.strong) return "Strong";
  if (dbm >= floors.usable) return "Good";
  return "Weak";
}

// A closed polygon for one band, relative to the access point at (0, 0).
export function reachPolygon(rays: number[]): string {
  return rays
    .map((d, i) => {
      const angle = (TAU * i) / rays.length;
      return (Math.cos(angle) * d).toFixed(2) + "," + (Math.sin(angle) * d).toFixed(2);
    })
    .join(" ");
}

// One band's distance at a bearing, interpolated between the two nearest rays.
export function rayAt(rays: number[], bearing: number): number {
  const n = rays.length;
  if (!n) return 0;
  const pos = ((((bearing % TAU) + TAU) % TAU) / TAU) * n;
  const i = Math.floor(pos) % n;
  const f = pos - Math.floor(pos);
  const a = rays[i],
    b = rays[(i + 1) % n];
  return a + (b - a) * f;
}

// dBm at a plan point from one access point, interpolated between its three band edges. The
// strong edge uses P0 at the access point so a point close to it reads a real number, not -60.
export function pointDBM(
  ap: ReachAP,
  at: { x: number; y: number },
  x: number,
  y: number,
  floors: ReachView["floors"],
): number {
  const bearing = Math.atan2(y - at.y, x - at.x),
    d = Math.hypot(x - at.x, y - at.y),
    strong = rayAt(ap.rays.strong, bearing),
    usable = rayAt(ap.rays.usable, bearing),
    weak = rayAt(ap.rays.weak, bearing);
  if (d <= strong) {
    const t = d / Math.max(1e-6, strong);
    return ap.p0_used + (floors.strong - ap.p0_used) * t;
  }
  if (d <= usable) {
    const t = (d - strong) / Math.max(1e-6, usable - strong);
    return floors.strong + (floors.usable - floors.strong) * t;
  }
  if (d <= weak) {
    const t = (d - usable) / Math.max(1e-6, weak - usable);
    return floors.usable + (floors.weak - floors.usable) * t;
  }
  return floors.weak - Math.min(15, (d - weak) * 2);
}

// Bilinearly interpolates the server-computed 2D physics signal grid (direct + open-portal
// diffraction) at (x, y). Returns null if the point is outside the grid bounds.
export function sampleReachGrid(grid: ReachGrid | undefined, x: number, y: number): number | null {
  if (!grid || grid.cols < 2 || grid.rows < 2 || grid.step <= 0) return null;
  const fx = (x - grid.x0) / grid.step;
  const fy = (y - grid.y0) / grid.step;
  if (fx < 0 || fy < 0 || fx > grid.cols - 1 || fy > grid.rows - 1) return null;
  const ix = Math.min(grid.cols - 2, Math.floor(fx));
  const iy = Math.min(grid.rows - 2, Math.floor(fy));
  const tx = fx - ix;
  const ty = fy - iy;
  const row0 = iy * grid.cols;
  const row1 = (iy + 1) * grid.cols;
  const v00 = grid.dbm[row0 + ix];
  const v10 = grid.dbm[row0 + ix + 1];
  const v01 = grid.dbm[row1 + ix];
  const v11 = grid.dbm[row1 + ix + 1];
  const top = v00 + (v10 - v00) * tx;
  const bot = v01 + (v11 - v01) * tx;
  return top + (bot - top) * ty;
}

// The strongest access point at a plan point, with the band it lands in.
// Uses the server's 2D physics grid (which includes open-door / open-wall diffraction) when
// available, falling back to radial ray interpolation otherwise.
export function reachAt(
  view: ReachView,
  placements: FloorPlacement[],
  x: number,
  y: number,
): { dbm: number; label: ReachBandLabel; device_id: string } | null {
  let best: { dbm: number; device_id: string } | null = null;
  for (const ap of view.aps) {
    const at = placements.find((p) => p.device_id === ap.device_id);
    if (!at) continue;
    const dbm = pointDBM(ap, at, x, y, view.floors);
    if (!best || dbm > best.dbm) best = { dbm, device_id: ap.device_id };
  }
  if (!best) return null;
  const gridDBM = sampleReachGrid(view.grid, x, y);
  const dbm = gridDBM !== null ? gridDBM : best.dbm;
  return { dbm, device_id: best.device_id, label: reachBandForDBm(dbm, view.floors) };
}

// Mean reach of one band, for the per-access-point readout.
export function reachRadius(rays: number[]): number {
  if (!rays.length) return 0;
  return rays.reduce((s, d) => s + d, 0) / rays.length;
}

// Signal band across a room's (or joined room group's) interior. When an active AP sits inside
// the room itself, use the median across its interior sample points so a single shadowed extreme
// corner cannot falsely label an AP's own room Weak. For rooms without an AP, use the worst of
// the interior points so weak corners are still surfaced.
export function groupReachBand(
  view: ReachView,
  placements: FloorPlacement[],
  parts: FloorRoom[],
): { label: ReachBandLabel; key: ReachBandKey; dbm: number } | null {
  const pts: [number, number][] = [];
  for (const room of parts) {
    const ix = Math.min(0.35, room.w / 4);
    const iy = Math.min(0.35, room.h / 4);
    pts.push(
      [room.x + room.w / 2, room.y + room.h / 2],
      [room.x + ix, room.y + iy],
      [room.x + room.w - ix, room.y + iy],
      [room.x + ix, room.y + room.h - iy],
      [room.x + room.w - ix, room.y + room.h - iy],
    );
  }
  const activeIds = new Set(view.aps.filter((a) => !a.other_floor).map((a) => a.device_id));
  const partIds = new Set(parts.map((p) => p.id));
  const hasAPInside = placements.some(
    (p) =>
      activeIds.has(p.device_id) &&
      ((p.room_id !== undefined && partIds.has(p.room_id)) ||
        parts.some((r) => p.x > r.x && p.x < r.x + r.w && p.y > r.y && p.y < r.y + r.h)),
  );
  const samples: { label: ReachBandLabel; dbm: number }[] = [];
  for (const [x, y] of pts) {
    const hit = reachAt(view, placements, x, y);
    if (!hit) return null;
    samples.push({ label: hit.label, dbm: hit.dbm });
  }
  if (!samples.length) return null;
  let worst = samples[0];
  for (const s of samples) {
    if (
      bandRank[s.label] < bandRank[worst.label] ||
      (bandRank[s.label] === bandRank[worst.label] && s.dbm < worst.dbm)
    ) {
      worst = s;
    }
  }
  if (hasAPInside && worst.label === "Weak") {
    samples.sort((a, b) => a.dbm - b.dbm);
    const med = samples[Math.floor(samples.length / 2)];
    if (med.label !== "Weak") return { ...med, key: bandKeyForLabel(med.label) };
  }
  return { ...worst, key: bandKeyForLabel(worst.label) };
}

export function roomReachBand(
  view: ReachView,
  placements: FloorPlacement[],
  room: FloorRoom,
): { label: ReachBandLabel; key: ReachBandKey; dbm: number } | null {
  return groupReachBand(view, placements, [room]);
}

const intersects = (a: RectBox, b: RectBox) =>
  a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y;

export type RoomChipLayout = {
  cx: number;
  cy: number;
  w: number;
  h: number;
};

// Places a room's band chip near its centre, avoiding the room's title/area header and any AP
// marker or label pill. Returns null when the room is too small or crowded to fit cleanly.
export function reachChipLayout(
  room: FloorRoom,
  label: ReachBandLabel,
  px: number,
  topUsedPx: number,
  apObstacles: RectBox[],
): RoomChipLayout | null {
  const wpx = room.w / px;
  const hpx = room.h / px;
  const chipWpx = Math.max(46, label.length * 7 + 16);
  const chipHpx = 21;
  const padPx = 8;
  if (wpx < chipWpx + padPx * 2 || hpx < topUsedPx + chipHpx + padPx * 2) return null;
  const w = chipWpx * px;
  const h = chipHpx * px;
  const pad = padPx * px;
  const margin = 4 * px;
  const minY = room.y + topUsedPx * px + pad + h / 2;
  const maxY = room.y + room.h - pad - h / 2;
  if (minY > maxY + 1e-6) return null;
  const clampY = (y: number) => Math.min(Math.max(y, minY), maxY);
  const midY = clampY(room.y + room.h / 2);
  const midX = room.x + room.w / 2;
  const minX = room.x + pad + w / 2;
  const maxX = room.x + room.w - pad - w / 2;
  const candidates: [number, number][] = [
    [midX, midY],
    [midX, maxY],
    [midX, minY],
    [minX, midY],
    [maxX, midY],
    [minX, maxY],
    [maxX, maxY],
  ];
  for (const [cx, cy] of candidates) {
    const box: RectBox = {
      x: cx - w / 2 - margin,
      y: cy - h / 2 - margin,
      w: w + margin * 2,
      h: h + margin * 2,
    };
    if (!apObstacles.some((o) => intersects(box, o))) {
      return { cx, cy, w, h };
    }
  }
  return null;
}

export type ReachZones = {
  strongPath: string;
  usablePath: string;
  weakPath: string;
  weakClipPath: string;
};

type EdgeRef = { key: string; x: number; y: number };

const interp = (a: number, b: number, t: number) => {
  const d = b - a;
  if (Math.abs(d) < 1e-9) return 0.5;
  return Math.min(1, Math.max(0, (t - a) / d));
};

// Extracts closed iso-contours (>= threshold) from a regular vertex grid using Marching Squares.
// Assumes the outer ring of vertices sits strictly below `threshold` so all loops close cleanly.
function traceContours(
  vals: Float64Array,
  cols: number,
  rows: number,
  gx0: number,
  gy0: number,
  step: number,
  threshold: number,
): string {
  const segs: [EdgeRef, EdgeRef][] = [];
  const w = cols + 1;
  const hEdge = (cx: number, cy: number, a: number, b: number): EdgeRef => ({
    key: `H:${cx},${cy}`,
    x: gx0 + (cx + interp(a, b, threshold)) * step,
    y: gy0 + cy * step,
  });
  const vEdge = (cx: number, cy: number, a: number, b: number): EdgeRef => ({
    key: `V:${cx},${cy}`,
    x: gx0 + cx * step,
    y: gy0 + (cy + interp(a, b, threshold)) * step,
  });

  for (let cy = 0; cy < rows; cy++) {
    const row0 = cy * w;
    const row1 = (cy + 1) * w;
    for (let cx = 0; cx < cols; cx++) {
      const v0 = vals[row0 + cx];
      const v1 = vals[row0 + cx + 1];
      const v2 = vals[row1 + cx + 1];
      const v3 = vals[row1 + cx];
      const mask =
        (v0 >= threshold ? 8 : 0) |
        (v1 >= threshold ? 4 : 0) |
        (v2 >= threshold ? 2 : 0) |
        (v3 >= threshold ? 1 : 0);
      if (mask === 0 || mask === 15) continue;
      const top = () => hEdge(cx, cy, v0, v1);
      const right = () => vEdge(cx + 1, cy, v1, v2);
      const bottom = () => hEdge(cx, cy + 1, v3, v2);
      const left = () => vEdge(cx, cy, v0, v3);
      switch (mask) {
        case 1:
          segs.push([bottom(), left()]);
          break;
        case 2:
          segs.push([right(), bottom()]);
          break;
        case 3:
          segs.push([right(), left()]);
          break;
        case 4:
          segs.push([top(), right()]);
          break;
        case 5: {
          const avg = (v0 + v1 + v2 + v3) * 0.25;
          if (avg >= threshold) {
            segs.push([top(), left()], [bottom(), right()]);
          } else {
            segs.push([top(), right()], [bottom(), left()]);
          }
          break;
        }
        case 6:
          segs.push([top(), bottom()]);
          break;
        case 7:
          segs.push([top(), left()]);
          break;
        case 8:
          segs.push([left(), top()]);
          break;
        case 9:
          segs.push([bottom(), top()]);
          break;
        case 10: {
          const avg = (v0 + v1 + v2 + v3) * 0.25;
          if (avg >= threshold) {
            segs.push([left(), bottom()], [right(), top()]);
          } else {
            segs.push([left(), top()], [right(), bottom()]);
          }
          break;
        }
        case 11:
          segs.push([right(), top()]);
          break;
        case 12:
          segs.push([left(), right()]);
          break;
        case 13:
          segs.push([bottom(), right()]);
          break;
        case 14:
          segs.push([left(), bottom()]);
          break;
      }
    }
  }

  if (!segs.length) return "";
  const byStart = new Map<string, number[]>();
  for (let i = 0; i < segs.length; i++) {
    const k = segs[i][0].key;
    const list = byStart.get(k);
    if (list) list.push(i);
    else byStart.set(k, [i]);
  }
  const used = new Uint8Array(segs.length);
  const paths: string[] = [];
  for (let i = 0; i < segs.length; i++) {
    if (used[i]) continue;
    used[i] = 1;
    const pts: EdgeRef[] = [segs[i][0]];
    const startKey = segs[i][0].key;
    let cur = segs[i][1];
    while (cur.key !== startKey) {
      pts.push(cur);
      const nextList = byStart.get(cur.key);
      let nextIdx = -1;
      if (nextList) {
        for (const candidate of nextList) {
          if (!used[candidate]) {
            nextIdx = candidate;
            break;
          }
        }
      }
      if (nextIdx < 0) break;
      used[nextIdx] = 1;
      cur = segs[nextIdx][1];
    }
    if (pts.length >= 3) {
      const cmds = pts.map(
        (p, idx) => `${idx === 0 ? "M" : "L"}${p.x.toFixed(2)},${p.y.toFixed(2)}`,
      );
      paths.push(cmds.join("") + "Z");
    }
  }
  return paths.join(" ");
}

// Samples the combined reach field over a ~0.25 m grid and returns three non-overlapping SVG path
// layers (`fill-rule="evenodd"`) plus the weak-reach contour for clipping outside rooms.
export function buildReachZones(
  view: ReachView,
  placements: FloorPlacement[],
  bounds: RectBox,
  cellSize = 0.25,
): ReachZones {
  const active = view.aps
    .map((ap) => {
      const at = placements.find((p) => p.device_id === ap.device_id);
      return at ? { ap, at } : null;
    })
    .filter((x): x is { ap: ReachAP; at: FloorPlacement } => x !== null);
  if (!active.length || bounds.w <= 0 || bounds.h <= 0) {
    return { strongPath: "", usablePath: "", weakPath: "", weakClipPath: "" };
  }
  const step = Math.max(cellSize, Math.ceil((Math.max(bounds.w, bounds.h) / 140) * 4) / 4);
  const pad = step * 2;
  const gx0 = bounds.x - pad;
  const gy0 = bounds.y - pad;
  const cols = Math.max(3, Math.ceil((bounds.w + pad * 2) / step) + 1);
  const rows = Math.max(3, Math.ceil((bounds.h + pad * 2) / step) + 1);
  const vals = new Float64Array((cols + 1) * (rows + 1));
  const w = cols + 1;
  for (let iy = 0; iy <= rows; iy++) {
    const y = gy0 + iy * step;
    for (let ix = 0; ix <= cols; ix++) {
      if (ix === 0 || iy === 0 || ix === cols || iy === rows) {
        vals[iy * w + ix] = -999;
        continue;
      }
      const x = gx0 + ix * step;
      const gridVal = sampleReachGrid(view.grid, x, y);
      if (gridVal !== null) {
        vals[iy * w + ix] = gridVal;
        continue;
      }
      let best = -999;
      for (const { ap, at } of active) {
        const dbm = pointDBM(ap, at, x, y, view.floors);
        if (dbm > best) best = dbm;
      }
      vals[iy * w + ix] = best;
    }
  }

  const strongContour = traceContours(vals, cols, rows, gx0, gy0, step, view.floors.strong);
  const usableContour = traceContours(vals, cols, rows, gx0, gy0, step, view.floors.usable);
  const weakContour = traceContours(vals, cols, rows, gx0, gy0, step, view.floors.weak);
  const boundsRect = `M${bounds.x.toFixed(2)},${bounds.y.toFixed(2)}h${bounds.w.toFixed(2)}v${bounds.h.toFixed(2)}h${(-bounds.w).toFixed(2)}Z`;

  return {
    strongPath: strongContour,
    usablePath: usableContour
      ? strongContour
        ? usableContour + " " + strongContour
        : usableContour
      : "",
    weakPath: usableContour ? boundsRect + " " + usableContour : boundsRect,
    weakClipPath: weakContour,
  };
}

// Placements for the reach drawing: this floor's access points plus the ones the server shows from the
// floor above or below that are online, which come with their own place on that floor.
export function withOtherFloorAPs(
  view: ReachView,
  placements: FloorPlacement[],
  online: (id: string) => boolean = () => true,
): FloorPlacement[] {
  const extra: FloorPlacement[] = [];
  for (const ap of view.aps) {
    if (ap.other_floor && ap.x !== undefined && ap.y !== undefined && online(ap.device_id))
      extra.push({ device_id: ap.device_id, x: ap.x, y: ap.y, floor: ap.floor });
  }
  return extra.length ? [...placements, ...extra] : placements;
}
