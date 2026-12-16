// Pure helpers for TimeChart. No DOM.

/** Round the top of an axis up to 1, 2, 5 or 10 times a power of ten. */
export function niceMax(v: number): number {
  if (!(v > 0)) return 10;
  const p = Math.pow(10, Math.floor(Math.log10(v)));
  const n = v / p;
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * p;
}

/** Gridline values from 0 to max: 0, max/2, max (or 4 steps when there is room). */
export function yTicks(max: number, room: number): number[] {
  const steps = room >= 150 ? 4 : 2;
  return Array.from({ length: steps + 1 }, (_, i) => (max / steps) * i);
}

/** Index of the time closest to t. times must be sorted. -1 when empty. */
export function nearestIndex(times: number[], t: number): number {
  if (times.length === 0) return -1;
  let lo = 0;
  let hi = times.length - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (times[mid] < t) lo = mid + 1;
    else hi = mid;
  }
  if (lo > 0 && t - times[lo - 1] <= times[lo] - t) return lo - 1;
  return lo;
}

/** Sorted unique times. */
export function mergeTimes(...lists: number[][]): number[] {
  return [...new Set(lists.flat())].sort((a, b) => a - b);
}

/** SVG path for a line over time. A gap wider than gapS breaks the line. */
export function linePath(
  points: { t: number; v: number | null }[],
  x: (t: number) => number,
  y: (v: number) => number,
  gapS: number,
): string {
  let d = "";
  let prev: number | null = null;
  for (const p of points) {
    if (p.v == null) {
      prev = null;
      continue;
    }
    const cmd = prev == null || p.t - prev > gapS ? "M" : "L";
    d += `${cmd}${x(p.t).toFixed(1)} ${y(p.v).toFixed(1)}`;
    prev = p.t;
  }
  return d;
}

/** Closed polygons for a min-max band. Runs split at gaps wider than gapS or missing values. */
export function bandPath(
  points: { t: number; lo: number | null; hi: number | null }[],
  x: (t: number) => number,
  y: (v: number) => number,
  gapS: number,
): string {
  const runs: { t: number; lo: number; hi: number }[][] = [];
  let cur: { t: number; lo: number; hi: number }[] = [];
  for (const p of points) {
    if (p.lo == null || p.hi == null) {
      if (cur.length) runs.push(cur);
      cur = [];
      continue;
    }
    if (cur.length && p.t - cur[cur.length - 1].t > gapS) {
      runs.push(cur);
      cur = [];
    }
    cur.push({ t: p.t, lo: p.lo, hi: p.hi });
  }
  if (cur.length) runs.push(cur);
  return runs
    .map((r) => {
      const top = r.map((p) => `${x(p.t).toFixed(1)} ${y(p.hi).toFixed(1)}`);
      const bottom = [...r].reverse().map((p) => `${x(p.t).toFixed(1)} ${y(p.lo).toFixed(1)}`);
      return `M${top.join("L")}L${bottom.join("L")}Z`;
    })
    .join("");
}
