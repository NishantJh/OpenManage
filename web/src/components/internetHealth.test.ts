import { describe, expect, it } from "vitest";
import { durationText, internetVerdict, linePath, niceMax } from "./internetHealth";

const pt = (t: number, loss: number, ms: number | null, jitter: number | null = 1) => ({
  t,
  loss,
  ms,
  jitter,
});

describe("internetVerdict", () => {
  it("is idle with no readings", () => {
    expect(internetVerdict([]).tone).toBe("idle");
    expect(internetVerdict([{ target: "gateway", points: [pt(1, 0, 1)] }]).tone).toBe("idle");
  });
  it("is steady on low delay and no loss", () => {
    const v = internetVerdict([{ target: "1.1.1.1", points: [pt(1000, 0, 12)] }], 1100);
    expect(v.tone).toBe("ok");
    expect(v.ms).toBe(12);
  });
  it("warns on loss or delay and flags down", () => {
    expect(internetVerdict([{ target: "1.1.1.1", points: [pt(1000, 10, 12)] }], 1100).tone).toBe(
      "warn",
    );
    expect(internetVerdict([{ target: "1.1.1.1", points: [pt(1000, 0, 200)] }], 1100).tone).toBe(
      "warn",
    );
    expect(
      internetVerdict([{ target: "9.9.9.9", points: [pt(1000, 100, null, null)] }], 1100).tone,
    ).toBe("bad");
  });
  it("is idle when the newest reading is old", () => {
    const v = internetVerdict([{ target: "1.1.1.1", points: [pt(1000, 0, 12)] }], 1000 + 7200);
    expect(v.tone).toBe("idle");
    expect(v.title).toBe("No recent readings");
  });
});

describe("linePath", () => {
  const x = (t: number) => t;
  const y = (v: number) => v;
  it("breaks the line over a gap", () => {
    const d = linePath(
      [
        { t: 0, v: 1 },
        { t: 60, v: 2 },
        { t: 600, v: 3 },
      ],
      x,
      y,
      60,
    );
    expect(d.match(/M/g)?.length).toBe(2);
  });
  it("skips null values", () => {
    expect(linePath([{ t: 0, v: null }], x, y, 60)).toBe("");
  });
});

describe("niceMax", () => {
  it("rounds up", () => {
    expect(niceMax(37)).toBe(50);
    expect(niceMax(0)).toBe(10);
    expect(niceMax(120)).toBe(200);
  });
});

describe("durationText", () => {
  it("reads plainly", () => {
    expect(durationText(60)).toBe("60 s");
    expect(durationText(180)).toBe("3 min");
    expect(durationText(3900)).toBe("1 h 5 min");
    expect(durationText(7200)).toBe("2 h");
  });
});

import {
  buildEvents,
  cardVerdict,
  warnCause,
  goodFor,
  gradeJitter,
  gradeLatency,
  gradeLoaded,
  gradeLoss,
  gradeUptime,
  lastSpeed,
  pctText,
  slowPeriods,
  stripCellS,
  stripCells,
} from "./internetHealth";

describe("grades", () => {
  it("grades latency against the normal and absolute limits", () => {
    expect(gradeLatency(22, 19)).toBe("good");
    expect(gradeLatency(29, 19)).toBe("good"); // 19 + 10
    expect(gradeLatency(30, 19)).toBe("fair");
    expect(gradeLatency(52, 40)).toBe("good"); // 52 is the limit
    expect(gradeLatency(53, 40)).toBe("fair");
    expect(gradeLatency(60, 30)).toBe("fair");
    expect(gradeLatency(120, 118)).toBe("fair"); // never good at 100 ms or more
    expect(gradeLatency(150, 150)).toBe("poor");
    expect(gradeLatency(50, null)).toBe("good");
  });
  it("grades jitter, loss, uptime and loaded delay", () => {
    expect([gradeJitter(9.9), gradeJitter(10), gradeJitter(30)]).toEqual(["good", "fair", "poor"]);
    expect([gradeLoss(0.9), gradeLoss(1), gradeLoss(5)]).toEqual(["good", "fair", "poor"]);
    expect([gradeUptime(99.9), gradeUptime(99), gradeUptime(98.9)]).toEqual([
      "good",
      "fair",
      "poor",
    ]);
    expect([gradeLoaded(8), gradeLoaded(30), gradeLoaded(100)]).toEqual(["good", "fair", "poor"]);
  });
  it("never rounds a loss up to 100 percent", () => {
    expect(pctText(99.96, 1)).toBe("99.9");
    expect(pctText(99.93, 2)).toBe("99.93");
    expect(pctText(100, 1)).toBe("100");
  });
});

describe("goodFor", () => {
  const r = (m: Parameters<typeof goodFor>[0]) =>
    Object.fromEntries(goodFor(m).map((x) => [x.use, x.rating]));
  it("rates a clean line great", () => {
    expect(r({ ms: 15, jitter: 3, loss: 0 })).toEqual({
      video: "great",
      games: "great",
      streaming: "great",
      browsing: "great",
    });
  });
  it("lets jitter and loss hurt calls and games more than browsing", () => {
    const x = r({ ms: 60, jitter: 20, loss: 2 });
    expect(x.video).toBe("fair");
    expect(x.games).toBe("fair");
    expect(x.browsing).toBe("good");
  });
  it("needs 25 Mbit/s for 4K when a test exists", () => {
    expect(r({ ms: 15, jitter: 3, loss: 0, downMbps: 20 }).streaming).toBe("poor");
    expect(r({ ms: 15, jitter: 3, loss: 0, downMbps: 25 }).streaming).toBe("great");
  });
  it("is poor everywhere while down", () => {
    expect(goodFor({ ms: 15, jitter: 3, loss: 0 }, true).every((x) => x.rating === "poor")).toBe(
      true,
    );
  });
});

describe("strip", () => {
  const pts = (loss: number[]) => loss.map((l, i) => pt(1000 + i * 300, l, 20));
  it("picks cell length by range and width", () => {
    expect(stripCellS(86400, false)).toBe(900);
    expect(stripCellS(86400, true)).toBe(1800);
  });
  it("marks up, some loss, down and no reading", () => {
    const series = [{ target: "1.1.1.1", points: pts([0, 0, 0, 10, 0, 0, 100, 0, 0]) }];
    const cells = stripCells(series, [], 1000, 1000 + 900 * 4, 900);
    // cells: [0..900) [900..1800) [1800..2700) [2700..3600)
    expect(cells).toEqual(["up", "some", "down", "none"]);
  });
  it("marks a cell down when an outage touches it", () => {
    const series = [{ target: "1.1.1.1", points: pts([0, 0, 0, 0, 0, 0, 0, 0, 0]) }];
    const outage = { start: 2000, end: 2000, seconds: 60, ongoing: false };
    expect(stripCells(series, [outage], 1000, 3700, 900)).toEqual(["up", "down", "up"]);
  });
});

describe("events", () => {
  const at = (t: number) => String(t);
  const base = { baseline: 20, bucketS: 300, from: 0, to: 100000, simple: true, at };
  it("finds slow periods of 15 min or more", () => {
    const slow = (n: number) => Array.from({ length: n }, (_, i) => pt(i * 300, 0, 40));
    expect(slowPeriods(slow(2), 20, 300)).toEqual([]);
    expect(slowPeriods(slow(3), 20, 300)).toEqual([{ start: 0, seconds: 900, median: 40 }]);
    expect(slowPeriods(slow(3), null, 300)).toEqual([]);
    // 1.5x of 20 is 30, but +10 ms is also needed: 29 ms is not slow
    expect(slowPeriods([pt(0, 0, 29), pt(300, 0, 29), pt(600, 0, 29)], 20, 300)).toEqual([]);
  });
  it("words outage causes", () => {
    const outages = [
      { start: 100, end: 100, seconds: 60, ongoing: false, cause: "provider_link" as const },
      { start: 300, end: 300, seconds: 60, ongoing: false, cause: "beyond_provider" as const },
      { start: 500, end: 500, seconds: 60, ongoing: false, cause: "unknown" as const },
    ];
    const simple = buildEvents({ ...base, series: [], outages });
    expect(simple.map((e) => e.detail)).toEqual([
      expect.stringContaining("no reading"),
      expect.stringContaining("further out"),
      expect.stringContaining("failed too"),
    ]);
    const expert = buildEvents({ ...base, simple: false, series: [], outages });
    expect(expert[2].detail).toContain("gateway also lost → ISP access link");
    expect(expert[1].detail).toContain("beyond ISP access");
    expect(expert[0].detail).toContain("no gateway readings");
  });
  it("adds WAN address changes inside the range only", () => {
    const wan = {
      private: false,
      ip_changes_7d: 2,
      ip_change_at: [50, 500000],
      gateway_ms: null,
      dns_ms: null,
      checked_at: 1,
    };
    const ev = buildEvents({ ...base, series: [], outages: [], wan });
    expect(ev).toHaveLength(1);
    expect(ev[0].kind).toBe("ip");
  });
});

describe("cardVerdict", () => {
  const at = (t: number) => `t${t}`;
  const ok = { tone: "ok" as const, title: "", ms: 20, loss: 0, jitter: 2 };
  const summary = {
    uptime_pct: 99.93,
    measured_s: 86400,
    loss_pct: 0.1,
    median_ms: 20,
    p95_ms: 30,
    jitter_ms: 2,
    baseline_ms: 19,
    last_at: 1,
  };
  const drop = { start: 100, end: 100, seconds: 60, ongoing: false };
  it("never says working well when an outage is in the range", () => {
    const v = cardVerdict({ state: ok, outages: [drop], summary, range: "24h", simple: true, at });
    expect(v.title).not.toMatch(/working well|steady/i);
    expect(v.detail).toContain("1 short drop");
    const e = cardVerdict({ state: ok, outages: [drop], summary, range: "24h", simple: false, at });
    expect(e.title).not.toMatch(/^Healthy$/);
    expect(e.detail).toContain("1 outage");
  });
  it("says working well only without an outage", () => {
    const v = cardVerdict({ state: ok, outages: [], summary, range: "24h", simple: true, at });
    expect(v.title).toBe("Internet is working well");
    expect(v.detail).toContain("No drops");
  });
  it("is bad and says down now for an ongoing outage", () => {
    const v = cardVerdict({
      state: ok,
      outages: [{ ...drop, ongoing: true }],
      summary,
      range: "24h",
      simple: false,
      at,
    });
    expect(v.tone).toBe("bad");
    expect(v.title).toBe("Internet is down now");
  });
});

describe("lastSpeed", () => {
  it("uses the newest test and grades the extra delay under load", () => {
    expect(lastSpeed([])).toBeNull();
    const s = lastSpeed([
      { t: 1, down_mbps: 1, up_mbps: 1, idle_ms: 10, loaded_ms: 200, shaped: false },
      { t: 2, down_mbps: 182, up_mbps: 196, idle_ms: 12, loaded_ms: 20, shaped: false },
    ]);
    expect(s).toMatchObject({ down: 182, extraMs: 8, grade: "good" });
  });
});

describe("warnCause", () => {
  it("names loss, delay and jitter", () => {
    const v = { tone: "warn", title: "", ms: 200, loss: 8, jitter: 40 } as const;
    expect(warnCause(v, false)).toBe("Right now: packet loss 8%, latency 200 ms, jitter 40 ms.");
    expect(warnCause({ ...v, ms: 20, jitter: 2 }, true)).toBe("Right now: lost data 8%.");
  });
});

describe("privateWanNote", () => {
  it("only 100.64/10 is CGNAT", async () => {
    const { privateWanNote } = await import("./InternetHealthParts");
    expect(privateWanNote("100.72.1.5")).toContain("CGNAT");
    expect(privateWanNote("192.168.1.50")).toContain("double NAT");
    expect(privateWanNote("10.0.0.2")).toContain("double NAT");
  });
});
