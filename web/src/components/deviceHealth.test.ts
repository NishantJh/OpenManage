import { describe, expect, it } from "vitest";
import type { HealthDetail } from "../types";
import { deviceReadText, healthNumbers, newestReadAt, tempWarnC } from "./deviceHealth";

const base: HealthDetail = {
  mem_total_kb: 262144,
  mem_available_kb: 131072,
  mem_used_percent: 50,
  load: [0.42, 0.2, 0.15],
  cpus: 6,
  overlay: { size_kb: 20480, used_kb: 3686, used_percent: 18 },
};

describe("healthNumbers", () => {
  it("reads the hottest sensor, or null without one", () => {
    expect(healthNumbers({ ...base, temperature_c: 52.3 }).temperature).toBe(52);
    expect(healthNumbers(base).temperature).toBeNull();
  });
  it("reads processor, memory and storage", () => {
    expect(healthNumbers(base)).toEqual({
      processor: 7,
      memory: 50,
      storage: 18,
      temperature: null,
    });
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
    ).toEqual({ processor: null, memory: null, storage: null, temperature: null });
    expect(healthNumbers(null)).toEqual({
      processor: null,
      memory: null,
      storage: null,
      temperature: null,
    });
  });

  it("keeps a busy processor at 100 percent", () => {
    expect(healthNumbers({ ...base, load: [8, 4, 2], cpus: 2 }).processor).toBe(100);
  });
});

describe("deviceReadText", () => {
  const now = Date.parse("2026-12-06T12:00:00Z");

  it("uses the newest read for an online device", () => {
    expect(
      deviceReadText({
        status: "online",
        lastSeenAt: "2026-12-06T11:29:00Z",
        readAt: "2026-12-06T11:59:50Z",
        now,
      }),
    ).toBe("Updated just now");
    expect(
      deviceReadText({
        status: "online",
        lastSeenAt: "2026-12-06T11:59:50Z",
        readAt: "2026-12-06T11:29:00Z",
        now,
      }),
    ).toBe("Updated just now");
  });

  it("says Last seen only when offline", () => {
    expect(
      deviceReadText({
        status: "offline",
        lastSeenAt: "2026-12-06T11:29:00Z",
        readAt: "2026-12-06T11:59:50Z",
        now,
      }),
    ).toBe("Last seen 31 min ago");
  });

  it("says what Degraded means", () => {
    expect(
      deviceReadText({ status: "degraded", lastSeenAt: "2026-12-06T11:59:50Z", now }),
    ).toContain("could not sign in or read all of it");
  });

  it("picks the later of the poll and read times", () => {
    expect(newestReadAt("2026-12-06T11:29:00Z", "2026-12-06T11:59:50Z")).toBe(
      "2026-12-06T11:59:50Z",
    );
    expect(newestReadAt("2026-12-06T11:59:50Z", "2026-12-06T11:29:00Z")).toBe(
      "2026-12-06T11:59:50Z",
    );
  });
});

describe("tempWarnC", () => {
  it("uses 80 by default and 10 under a lower sensor limit", () => {
    expect(tempWarnC()).toBe(80);
    expect(tempWarnC(115)).toBe(80);
    expect(tempWarnC(70)).toBe(60);
  });
});
