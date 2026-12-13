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
