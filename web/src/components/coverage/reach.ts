import type { FloorPlacement, ReachAP, ReachView } from "../../types";

// Pure helpers for the reach layer (UX10d). The server sends 72 rays per band and access point,
// each ending where the signal falls to that band's floor; everything here reads those numbers
// and never models walls in the browser.
const TAU = Math.PI * 2;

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

// The strongest access point at a plan point, with the band it lands in.
export function reachAt(
  view: ReachView,
  placements: FloorPlacement[],
  x: number,
  y: number,
): { dbm: number; label: "Strong" | "Good" | "Weak"; device_id: string } | null {
  let best: { dbm: number; device_id: string } | null = null;
  for (const ap of view.aps) {
    const at = placements.find((p) => p.device_id === ap.device_id);
    if (!at) continue;
    const dbm = pointDBM(ap, at, x, y, view.floors);
    if (!best || dbm > best.dbm) best = { dbm, device_id: ap.device_id };
  }
  if (!best) return null;
  const label =
    best.dbm >= view.floors.strong ? "Strong" : best.dbm >= view.floors.usable ? "Good" : "Weak";
  return { ...best, label };
}

// Mean reach of one band, for the per-access-point readout.
export function reachRadius(rays: number[]): number {
  if (!rays.length) return 0;
  return rays.reduce((s, d) => s + d, 0) / rays.length;
}

export type HeatStop = { offset: number; opacity: number };

// Stops for one access point's heat: the band colour is strongest at the access point and fades
// toward the wall-shaped edge, so neighbouring access points overlap without a hard seam.
export function heatStops(band: "strong" | "usable" | "weak"): HeatStop[] {
  switch (band) {
    case "strong":
      return [
        { offset: 0, opacity: 1 },
        { offset: 0.6, opacity: 0.72 },
        { offset: 1, opacity: 0.34 },
      ];
    case "usable":
      return [
        { offset: 0, opacity: 1 },
        { offset: 0.6, opacity: 0.62 },
        { offset: 1, opacity: 0.26 },
      ];
    default:
      return [
        { offset: 0, opacity: 1 },
        { offset: 0.6, opacity: 0.55 },
        { offset: 1, opacity: 0.2 },
      ];
  }
}

// Radial gradient id for one access point and band. UUID hyphens are safe in an SVG id.
export const heatID = (deviceID: string, band: "strong" | "usable" | "weak") =>
  "fp-reach-heat-" + deviceID + "-" + band;
