// Pure helpers for the Internet health card (docs/dev/design/internet-health.md).

export type HealthPoint = { t: number; loss: number; ms: number | null; jitter: number | null };
export type HealthSeries = { target: string; points: HealthPoint[] };
export type SpeedPoint = {
  t: number;
  down_mbps: number;
  up_mbps: number;
  idle_ms: number;
  loaded_ms: number;
  shaped: boolean;
};
export type InternetHealth = {
  enabled: boolean;
  device: { id: string; name: string } | null;
  range?: string;
  bucket_s?: number;
  series: HealthSeries[];
  speed: SpeedPoint[];
  outages?: Outage[];
};

export type Outage = { start: number; end: number; seconds: number; ongoing: boolean };

/** "3 min", "1 h 5 min", "45 s". */
export function durationText(sec: number): string {
  if (sec < 90) return `${Math.max(1, Math.round(sec))} s`;
  const m = Math.round(sec / 60);
  if (m < 60) return `${m} min`;
  const h = Math.floor(m / 60);
  return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
}

export type Verdict = {
  tone: "ok" | "warn" | "bad" | "idle";
  title: string;
  ms: number | null;
  loss: number | null;
  jitter: number | null;
};

/** Newest bucket older than this (widest bucket is 30 min) means sampling stopped. */
const STALE_AFTER_S = 3600;

const avg = (v: number[]) => (v.length ? v.reduce((a, b) => a + b, 0) / v.length : null);

export function targetLabel(target: string, simple: boolean): string {
  if (target === "gateway") return simple ? "Your router's link" : "Gateway";
  if (target === "1.1.1.1") return simple ? "Internet (Cloudflare)" : "1.1.1.1";
  if (target === "9.9.9.9") return simple ? "Internet (Quad9)" : "9.9.9.9";
  return target;
}

/** Latest reading over the public hosts only, using the newest bucket of each. */
export function internetVerdict(series: HealthSeries[], now: number = Date.now() / 1000): Verdict {
  const pub = series.filter((s) => s.target !== "gateway");
  const last = pub.map((s) => s.points[s.points.length - 1]).filter(Boolean);
  if (last.length === 0)
    return { tone: "idle", title: "No readings yet", ms: null, loss: null, jitter: null };
  const newest = Math.max(...last.map((p) => p.t));
  // Sampling stopped (device offline): an old reading is not a current verdict.
  if (now - newest > STALE_AFTER_S)
    return { tone: "idle", title: "No recent readings", ms: null, loss: null, jitter: null };
  const recent = last.filter((p) => p.t >= newest - 600);
  const loss = avg(recent.map((p) => p.loss)) ?? 0;
  const ms = avg(recent.flatMap((p) => (p.ms == null ? [] : [p.ms])));
  const jitter = avg(recent.flatMap((p) => (p.jitter == null ? [] : [p.jitter])));
  const base = { ms, loss, jitter };
  if (loss >= 50) return { ...base, tone: "bad", title: "Internet looks down" };
  if (loss >= 5 || (ms != null && ms >= 150) || (jitter != null && jitter >= 30))
    return { ...base, tone: "warn", title: "Internet is slow or unstable" };
  return { ...base, tone: "ok", title: "Internet is steady" };
}

/** SVG path for a line over time. A gap wider than 3 buckets breaks the line. */
export function linePath(
  points: { t: number; v: number | null }[],
  x: (t: number) => number,
  y: (v: number) => number,
  bucketS: number,
): string {
  let d = "";
  let prev: number | null = null;
  for (const p of points) {
    if (p.v == null) {
      prev = null;
      continue;
    }
    const cmd = prev == null || p.t - prev > bucketS * 3 ? "M" : "L";
    d += `${cmd}${x(p.t).toFixed(1)} ${y(p.v).toFixed(1)}`;
    prev = p.t;
  }
  return d;
}

/** Round the top of an axis up to 1, 2, 5 or 10 times a power of ten. */
export function niceMax(v: number): number {
  if (!(v > 0)) return 10;
  const p = Math.pow(10, Math.floor(Math.log10(v)));
  const n = v / p;
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * p;
}

/** One line for the public hosts: the mean of the hosts that answered in each bucket. */
export function mergePublic(series: HealthSeries[]): HealthPoint[] {
  const by = new Map<number, HealthPoint[]>();
  for (const s of series) {
    if (s.target === "gateway") continue;
    for (const p of s.points) by.set(p.t, [...(by.get(p.t) ?? []), p]);
  }
  const mean = (v: number[]) => (v.length ? v.reduce((a, b) => a + b, 0) / v.length : null);
  return [...by.entries()]
    .sort((a, b) => a[0] - b[0])
    .map(([t, ps]) => ({
      t,
      loss: mean(ps.map((p) => p.loss)) ?? 0,
      ms: mean(ps.flatMap((p) => (p.ms == null ? [] : [p.ms]))),
      jitter: mean(ps.flatMap((p) => (p.jitter == null ? [] : [p.jitter]))),
    }));
}
