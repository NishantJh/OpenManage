import { describe, expect, it } from "vitest";
import type { SqmSpeedTest } from "../../types";
import { isAlreadySmooth, sqmVerdict } from "./sqmHelpers";

const t = (idle: number, loaded: number): SqmSpeedTest => ({
  down_mbps: 100,
  up_mbps: 20,
  idle_ms: idle,
  loaded_ms: loaded,
  host: "h",
  metered: false,
  tested_at: "2026-01-01T00:00:00Z",
});

describe("sqmVerdict", () => {
  it("calls A to C worse", () => expect(sqmVerdict(t(10, 12), t(10, 35))).toBe("worse"));
  it("calls D to A better", () => expect(sqmVerdict(t(10, 80), t(10, 14))).toBe("better"));
  it("calls same grade same", () => expect(sqmVerdict(t(10, 12), t(10, 14))).toBe("same"));
  it("ignores edge jitter", () => expect(sqmVerdict(t(10, 15), t(10, 17))).toBe("same"));
  it("is unknown without after", () => expect(sqmVerdict(t(10, 12), null)).toBe("unknown"));
  it("skips when already A", () => {
    expect(isAlreadySmooth(t(10, 13))).toBe(true);
    expect(isAlreadySmooth(t(10, 40))).toBe(false);
  });
});
