import { describe, expect, it } from "vitest";
import { signalBars, sparkPath } from "./chart";

describe("sparkPath", () => {
  it("is empty without values", () => expect(sparkPath([], 100, 20)).toBe(""));
  it("draws a flat line for one value", () => {
    expect(sparkPath([5], 100, 20)).toBe("M2.0 10.0 L98.0 10.0");
  });
  it("puts the max at the top and the min at the bottom", () => {
    expect(sparkPath([0, 10], 100, 20)).toBe("M2.0 18.0 L98.0 2.0");
  });
  it("ignores non-finite values", () => {
    expect(sparkPath([1, NaN, 3], 100, 20)).toBe(sparkPath([1, 3], 100, 20));
  });
});

describe("signalBars", () => {
  it("maps dBm to bars", () => {
    expect(signalBars(-50)).toBe(4);
    expect(signalBars(-60)).toBe(3);
    expect(signalBars(-70)).toBe(2);
    expect(signalBars(-80)).toBe(1);
    expect(signalBars(-90)).toBe(0);
  });
  it("treats unknown as none", () => {
    expect(signalBars(null)).toBe(0);
    expect(signalBars(undefined)).toBe(0);
  });
});
