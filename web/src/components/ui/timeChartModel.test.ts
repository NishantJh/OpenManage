import { describe, expect, it } from "vitest";
import { bandPath, linePath, mergeTimes, nearestIndex, niceMax, yTicks } from "./timeChartModel";

describe("timeChartModel helpers", () => {
  it("rounds the axis top up", () => {
    expect(niceMax(0)).toBe(10);
    expect(niceMax(37)).toBe(50);
    expect(niceMax(101)).toBe(200);
  });
  it("gives 0 to max ticks", () => {
    expect(yTicks(50, 200)).toEqual([0, 12.5, 25, 37.5, 50]);
    expect(yTicks(50, 80)).toEqual([0, 25, 50]);
  });
  it("finds the nearest time", () => {
    const t = [10, 20, 40];
    expect(nearestIndex(t, 1)).toBe(0);
    expect(nearestIndex(t, 26)).toBe(1);
    expect(nearestIndex(t, 31)).toBe(2);
    expect(nearestIndex(t, 99)).toBe(2);
    expect(nearestIndex([], 5)).toBe(-1);
  });
  it("merges times", () => {
    expect(mergeTimes([3, 1], [2, 3])).toEqual([1, 2, 3]);
  });
  it("breaks lines at gaps and nulls", () => {
    const id = (n: number) => n;
    const d = linePath(
      [
        { t: 0, v: 1 },
        { t: 1, v: 2 },
        { t: 2, v: null },
        { t: 3, v: 3 },
        { t: 9, v: 4 },
      ],
      id,
      id,
      2,
    );
    expect(d).toBe("M0.0 1.0L1.0 2.0M3.0 3.0M9.0 4.0");
  });
  it("closes band runs", () => {
    const id = (n: number) => n;
    const d = bandPath(
      [
        { t: 0, lo: 1, hi: 3 },
        { t: 1, lo: 2, hi: 4 },
        { t: 2, lo: null, hi: null },
      ],
      id,
      id,
      5,
    );
    expect(d).toBe("M0.0 3.0L1.0 4.0L1.0 2.0L0.0 1.0Z");
  });
});
