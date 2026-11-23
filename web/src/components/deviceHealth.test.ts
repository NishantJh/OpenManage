import { describe, expect, it } from "vitest";
import type { HealthDetail } from "../types";
import { healthNumbers } from "./deviceHealth";

const base: HealthDetail = {
  mem_total_kb: 262144,
  mem_available_kb: 131072,
  mem_used_percent: 50,
  load: [0.42, 0.2, 0.15],
  cpus: 6,
  overlay: { size_kb: 20480, used_kb: 3686, used_percent: 18 },
};

describe("healthNumbers", () => {
  it("reads processor, memory and storage", () => {
    expect(healthNumbers(base)).toEqual({ processor: 7, memory: 50, storage: 18 });
  });

  it("uses /tmp when no flash overlay was read", () => {
    expect(
      healthNumbers({
        ...base,
        overlay: undefined,
        tmp: { size_kb: 100, used_kb: 41, used_percent: 41 },
      }).storage,
    ).toBe(41);
  });

  it("leaves out numbers a device did not report", () => {
    expect(
      healthNumbers({ mem_total_kb: 0, mem_available_kb: 0, mem_used_percent: 0, cpus: 0 }),
    ).toEqual({ processor: null, memory: null, storage: null });
    expect(healthNumbers(null)).toEqual({ processor: null, memory: null, storage: null });
  });

  it("keeps a busy processor at 100 percent", () => {
    expect(healthNumbers({ ...base, load: [8, 4, 2], cpus: 2 }).processor).toBe(100);
  });
});
