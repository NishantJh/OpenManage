// Pure helpers for the Internet health card (docs/dev/design/internet-health.md).

export type HealthPoint = {
  t: number;
  loss: number;
  ms: number | null;
  jitter: number | null;
  lo?: number | null;
  hi?: number | null;
};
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
  /** Newest speed tests (up to 5), whatever the range. */
  speed_recent?: SpeedPoint[];
  outages?: Outage[];
  summary?: Summary;
  wan?: Wan | null;
};

export type Cause = "provider_link" | "beyond_provider" | "unknown";
export type Outage = {
  start: number;
  end: number;
  seconds: number;
  ongoing: boolean;
  cause?: Cause;
};
export type Summary = {
  uptime_pct: number | null;
  measured_s: number;
  loss_pct: number | null;
  median_ms: number | null;
  p95_ms: number | null;
  jitter_ms: number | null;
  baseline_ms: number | null;
  last_at: number | null;
};
export type Wan = {
  proto?: string;
  addr?: string;
  private: boolean;
  uptime_s?: number;
  ip_changes_7d: number;
  ip_change_at: number[];
  gateway?: string;
  gateway_ms: number | null;
  dns_ms: number | null;
  checked_at: number;
};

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
  return { ...base, tone: "ok", title: "Internet is working well" };
}

/** The one internet state that Home and Internet > Connection show in words. */
export type InternetState = "working" | "slow" | "down" | "unknown";

export function internetState(h: InternetHealth | null | undefined): InternetState {
  if (!h?.device || !h.enabled) return "unknown";
  if ((h.outages ?? []).some((o) => o.ongoing)) return "down";
  const tone = internetVerdict(h.series ?? []).tone;
  return tone === "bad" ? "down" : tone === "warn" ? "slow" : tone === "ok" ? "working" : "unknown";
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

/** One line for the public hosts: the mean of the hosts that answered in each bucket. The band
 *  spans the lowest and highest reading of any public host in the bucket. */
export function mergePublic(series: HealthSeries[]): HealthPoint[] {
  const by = new Map<number, HealthPoint[]>();
  for (const s of series) {
    if (s.target === "gateway") continue;
    for (const p of s.points) by.set(p.t, [...(by.get(p.t) ?? []), p]);
  }
  const mean = (v: number[]) => (v.length ? v.reduce((a, b) => a + b, 0) / v.length : null);
  const ext = (v: number[], f: (...n: number[]) => number) => (v.length ? f(...v) : null);
  return [...by.entries()]
    .sort((a, b) => a[0] - b[0])
    .map(([t, ps]) => ({
      t,
      loss: mean(ps.map((p) => p.loss)) ?? 0,
      ms: mean(ps.flatMap((p) => (p.ms == null ? [] : [p.ms]))),
      jitter: mean(ps.flatMap((p) => (p.jitter == null ? [] : [p.jitter]))),
      lo: ext(
        ps.flatMap((p) => ((p.lo ?? p.ms) == null ? [] : [(p.lo ?? p.ms) as number])),
        Math.min,
      ),
      hi: ext(
        ps.flatMap((p) => ((p.hi ?? p.ms) == null ? [] : [(p.hi ?? p.ms) as number])),
        Math.max,
      ),
    }));
}

// ---- grades ----

export type Grade = "good" | "fair" | "poor";
export const gradeTone = (g: Grade) =>
  (g === "good" ? "ok" : g === "fair" ? "warn" : "bad") as "ok" | "warn" | "bad";

/** Latency against the 7-day normal: good within 30% or 10 ms of it, and under 100 ms. */
export function gradeLatency(ms: number, baseline: number | null): Grade {
  const near = baseline == null || ms <= Math.max(baseline * 1.3, baseline + 10);
  if (near && ms < 100) return "good";
  return ms < 150 ? "fair" : "poor";
}
export const gradeJitter = (ms: number): Grade => (ms < 10 ? "good" : ms < 30 ? "fair" : "poor");
export const gradeLoss = (pct: number): Grade => (pct < 1 ? "good" : pct < 5 ? "fair" : "poor");
export const gradeUptime = (pct: number): Grade =>
  pct >= 99.9 ? "good" : pct >= 99 ? "fair" : "poor";
/** Extra delay while a test loads the line: under 30 ms good, under 100 ms fair. */
export const gradeLoaded = (extraMs: number): Grade =>
  extraMs < 30 ? "good" : extraMs < 100 ? "fair" : "poor";

/** A percentage that never rounds up to 100 while something was lost. */
export function pctText(v: number, digits: number): string {
  if (v >= 100) return "100";
  const f = Math.pow(10, digits);
  const r = Math.floor(v * f) / f;
  return r.toFixed(digits).replace(/\.0+$/, "");
}

// ---- good for ----

export type Rating = "great" | "good" | "fair" | "poor";
export type UseCase = "video" | "games" | "streaming" | "browsing";

type Lim = [ms: number, jitter: number, loss: number];
function rate(ms: number, jitter: number, loss: number, great: Lim, good: Lim, fair: Lim): Rating {
  const ok = (l: Lim) => ms < l[0] && jitter < l[1] && loss < l[2];
  return ok(great) ? "great" : ok(good) ? "good" : ok(fair) ? "fair" : "poor";
}

/** Cloudflare AIM style ratings from delay, jitter and loss. Down is the last speed test. */
export function goodFor(
  m: { ms: number; jitter: number; loss: number; downMbps?: number | null },
  isDown = false,
): { use: UseCase; rating: Rating }[] {
  const inf = Infinity;
  const video = rate(m.ms, m.jitter, m.loss, [60, 15, 0.5], [100, 30, 1], [200, 50, 3]);
  const games = rate(m.ms, m.jitter, m.loss, [20, 6, 0.3], [50, 15, 1], [100, 30, 3]);
  const browsing = rate(m.ms, 0, m.loss, [100, inf, 1], [200, inf, 3], [400, inf, 8]);
  let streaming = rate(m.ms, 0, m.loss, [150, inf, 1], [250, inf, 2], [400, inf, 5]);
  if (m.downMbps != null && m.downMbps < 25) streaming = "poor";
  const all: [UseCase, Rating][] = [
    ["video", video],
    ["games", games],
    ["streaming", streaming],
    ["browsing", browsing],
  ];
  return all.map(([use, r]) => ({ use, rating: isDown ? "poor" : r }));
}

// ---- strip ----

export type Cell = "up" | "some" | "down" | "none";

/** Strip cell length: 15 min on a day (30 on a phone), 5 min on an hour, 2 h on a week. */
export function stripCellS(rangeS: number, narrow: boolean): number {
  if (rangeS <= 3600) return narrow ? 600 : 300;
  if (rangeS <= 86400) return narrow ? 1800 : 900;
  return narrow ? 14400 : 7200;
}

/** Up, some loss, down or no reading for each cell. An outage that touches a cell makes it down. */
export function stripCells(
  series: HealthSeries[],
  outages: Outage[],
  from: number,
  to: number,
  cellS: number,
): Cell[] {
  const pub = mergePublic(series);
  const n = Math.max(1, Math.ceil((to - from) / cellS));
  const cells: Cell[] = [];
  for (let i = 0; i < n; i++) {
    const a = from + i * cellS;
    const b = a + cellS;
    if (outages.some((o) => o.start < b && o.end + 60 > a)) {
      cells.push("down");
      continue;
    }
    const ps = pub.filter((p) => p.t >= a && p.t < b);
    if (ps.length === 0) cells.push("none");
    else
      cells.push(
        Math.max(...ps.map((p) => p.loss)) >= 50
          ? "down"
          : ps.some((p) => p.loss >= 5)
            ? "some"
            : "up",
      );
  }
  return cells;
}

// ---- events ----

export type EventKind = "outage" | "slow" | "ip";
export type HealthEvent = {
  kind: EventKind;
  t: number;
  title: string;
  detail: string;
  ongoing?: boolean;
};

const CAUSE_SIMPLE: Record<Cause, string> = {
  provider_link: "Your provider's line dropped. The router's own link to the provider failed too.",
  beyond_provider:
    "The router still reached your provider, so the problem was further out on the Internet.",
  unknown: "The router has no reading of its link to your provider for this time.",
};
const CAUSE_EXPERT: Record<Cause, string> = {
  provider_link: "gateway also lost → ISP access link",
  beyond_provider: "gateway answered → beyond ISP access",
  unknown: "no gateway readings",
};

/** Runs of buckets with the median at least 1.5x the normal and 10 ms above it, lasting 15 min+. */
export function slowPeriods(
  pub: HealthPoint[],
  baseline: number | null,
  bucketS: number,
): { start: number; seconds: number; median: number }[] {
  if (baseline == null) return [];
  const slow = (p: HealthPoint) => p.ms != null && p.ms >= baseline * 1.5 && p.ms >= baseline + 10;
  const out: { start: number; seconds: number; median: number }[] = [];
  let run: HealthPoint[] = [];
  const flush = () => {
    if (run.length) {
      const seconds = run[run.length - 1].t - run[0].t + bucketS;
      if (seconds >= 900) {
        const v = run.map((p) => p.ms as number).sort((a, b) => a - b);
        const mid = v.length >> 1;
        out.push({
          start: run[0].t,
          seconds,
          median: v.length % 2 ? v[mid] : (v[mid - 1] + v[mid]) / 2,
        });
      }
    }
    run = [];
  };
  for (const p of pub) {
    if (slow(p) && (run.length === 0 || p.t - run[run.length - 1].t <= bucketS * 1.5)) run.push(p);
    else {
      flush();
      if (slow(p)) run.push(p);
    }
  }
  flush();
  return out;
}

/** Outages, slow periods and WAN address changes in the range, newest first. */
export function buildEvents(o: {
  series: HealthSeries[];
  outages: Outage[];
  baseline: number | null;
  bucketS: number;
  wan?: Wan | null;
  from: number;
  to: number;
  simple: boolean;
  at: (t: number) => string;
}): HealthEvent[] {
  const ev: HealthEvent[] = [];
  const { simple } = o;
  for (const x of o.outages) {
    const cause = x.cause ?? "unknown";
    const len = durationText(x.seconds);
    ev.push({
      kind: "outage",
      t: x.start,
      ongoing: x.ongoing,
      title: simple
        ? x.ongoing
          ? `Internet is down now (${len} so far)`
          : `Internet down for ${len}`
        : x.ongoing
          ? `Outage now · ${len} so far`
          : `Outage · ${len}`,
      detail: simple
        ? CAUSE_SIMPLE[cause]
        : `Loss of 50% or more to 1.1.1.1 and 9.9.9.9; ${CAUSE_EXPERT[cause]}`,
    });
  }
  if (o.baseline != null) {
    for (const s of slowPeriods(mergePublic(o.series), o.baseline, o.bucketS)) {
      const len = durationText(s.seconds);
      const pct = Math.round((s.median / o.baseline - 1) * 100);
      ev.push({
        kind: "slow",
        t: s.start,
        title: simple ? `Slow for ${len}` : `Latency +${pct}% for ${len}`,
        detail: simple
          ? `Delay was about ${Math.round(s.median)} ms. Normal for you is ${Math.round(o.baseline)} ms.`
          : `Median ${Math.round(s.median)} ms vs baseline ${Math.round(o.baseline)} ms`,
      });
    }
  }
  for (const t of o.wan?.ip_change_at ?? []) {
    if (t < o.from || t > o.to) continue;
    const pppoe = o.wan?.proto === "pppoe";
    ev.push({
      kind: "ip",
      t,
      title: simple
        ? "New Internet address"
        : pppoe
          ? "PPPoE reconnect, new WAN IP"
          : "WAN IP changed",
      detail: simple
        ? "Your provider gave the router a new address (normal for many lines)."
        : `${o.wan?.ip_changes_7d ?? 1} IP change${o.wan?.ip_changes_7d === 1 ? "" : "s"} in 7 days`,
    });
  }
  return ev.sort((a, b) => b.t - a.t);
}

// ---- verdict ----

const RANGE_WORD: Record<string, string> = {
  "1h": "the last hour",
  "24h": "the last 24 hours",
  "7d": "the last 7 days",
};
export const rangeWord = (range: string) => RANGE_WORD[range] ?? "this time";

export type CardVerdict = { tone: Verdict["tone"]; title: string; detail: string };

/**
 * The banner text. It never says the line is steady or working well while an outage is in the
 * range without naming the outage, and an ongoing outage is always "Internet is down now".
 */
/** Names what tripped the warning, using the same limits as internetVerdict. */
export function warnCause(v: Verdict, simple: boolean): string {
  const c: string[] = [];
  if (v.loss != null && v.loss >= 5)
    c.push(simple ? `lost data ${Math.round(v.loss)}%` : `packet loss ${Math.round(v.loss)}%`);
  if (v.ms != null && v.ms >= 150)
    c.push(simple ? `slow replies ${Math.round(v.ms)} ms` : `latency ${Math.round(v.ms)} ms`);
  if (v.jitter != null && v.jitter >= 30)
    c.push(
      simple ? `unsteady delay ${Math.round(v.jitter)} ms` : `jitter ${Math.round(v.jitter)} ms`,
    );
  return c.length ? `Right now: ${c.join(", ")}.` : "";
}

export function cardVerdict(o: {
  state: Verdict;
  outages: Outage[];
  summary?: Summary;
  range: string;
  simple: boolean;
  at: (t: number) => string;
}): CardVerdict {
  const { state, outages, summary, simple } = o;
  const ongoing = outages.find((x) => x.ongoing);
  if (state.tone === "idle") return { tone: "idle", title: state.title, detail: "" };
  const word = rangeWord(o.range);
  const up = summary?.uptime_pct;
  const upText =
    up != null ? `${simple ? "Up" : "Availability"} ${pctText(up, simple ? 1 : 2)}%` : "";
  if (ongoing || state.tone === "bad") {
    const since = ongoing ? ` since ${o.at(ongoing.start)}` : "";
    return {
      tone: "bad",
      title: "Internet is down now",
      detail: `The router cannot reach the Internet${since}.`,
    };
  }
  const past = outages.filter((x) => !x.ongoing);
  const down = past.reduce((a, x) => a + x.seconds, 0);
  const n = past.length;
  const what = simple
    ? `${n} short drop${n === 1 ? "" : "s"} in ${word} (${durationText(down)} in total)`
    : `${n} outage${n === 1 ? "" : "s"} in ${word} (${durationText(down)} down)`;
  if (state.tone === "warn") {
    return {
      tone: "warn",
      title: simple ? "Internet is slow or unstable" : "Degraded",
      detail: [warnCause(state, simple), n ? `${what}.` : "", upText ? `${upText}.` : ""]
        .filter(Boolean)
        .join(" "),
    };
  }
  if (n > 0) {
    const fine = up == null || up >= 99;
    return {
      tone: fine ? "ok" : "warn",
      title: simple ? "Internet works now, with drops earlier" : "Healthy now, outages earlier",
      detail: `${what}. ${upText ? upText + "." : ""}`.trim(),
    };
  }
  return {
    tone: "ok",
    title: simple ? "Internet is working well" : "Healthy",
    detail: `${simple ? "No drops" : "No outages"} in ${word}.${upText ? " " + upText + "." : ""}`,
  };
}

// ---- speed ----

export type SpeedSummary = {
  down: number;
  up: number;
  extraMs: number;
  grade: Grade;
  t: number;
};
export function lastSpeed(tests: SpeedPoint[]): SpeedSummary | null {
  const s = tests[tests.length - 1];
  if (!s) return null;
  const extra = Math.max(0, s.loaded_ms - s.idle_ms);
  return { down: s.down_mbps, up: s.up_mbps, extraMs: extra, grade: gradeLoaded(extra), t: s.t };
}
