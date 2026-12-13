import { describe, expect, it } from "vitest";
import { describeLink, formatSpeedWords, summarizeSpeedChange } from "./linkLabel";

describe("formatSpeedWords", () => {
  it("formats gigabit and megabit speeds cleanly", () => {
    expect(formatSpeedWords(1000)).toBe("1 Gbit");
    expect(formatSpeedWords(2500)).toBe("2.5 Gbit");
    expect(formatSpeedWords(866)).toBe("866 Mbit");
    expect(formatSpeedWords(null)).toBe("");
    expect(formatSpeedWords(0)).toBe("");
  });
});

describe("describeLink", () => {
  it("formats fast cable links in Simple and Expert", () => {
    const fact = {
      medium: "cable",
      speedMbps: 1000,
      capableMbps: 1000,
      port: "lan3",
      duplex: "full",
      hops: 1,
    };
    const s = describeLink(fact, true);
    expect(s.label).toBe("Cable, fast");
    expect(s.hopBadge).toBe("1 hop");
    expect(s.slow).toBe(false);
    expect(s.iconKind).toBe("uplink");

    const e = describeLink(fact, false);
    expect(e.label).toBe("1 Gbit (full)");
    expect(e.port).toBe("lan3");
    expect(e.hopBadge).toBe("1 hop");
    expect(e.slow).toBe(false);
  });

  it("flags slow cable only when both ends can do more", () => {
    const slowCable = describeLink(
      { medium: "cable", speedMbps: 100, capableMbps: 1000, hops: 2 },
      true,
    );
    expect(slowCable.slow).toBe(true);
    expect(slowCable.label).toBe("Cable, slow");
    expect(slowCable.slowReason).toContain("100 Mbit");
    expect(slowCable.slowReason).toContain("1 Gbit");
    expect(slowCable.hopBadge).toBe("2 hops");

    const fastEthOnly = describeLink(
      { medium: "cable", speedMbps: 100, capableMbps: 100, hops: 1 },
      false,
    );
    expect(fastEthOnly.slow).toBe(false);
    expect(fastEthOnly.label).toBe("100 Mbit");

    // Capability unknown: a 100 Mbit link may be 100 Mbit-only, so it is not called slow.
    const unknownCap = describeLink({ medium: "cable", speedMbps: 100, hops: 1 }, true);
    expect(unknownCap.slow).toBe(false);
  });

  it("handles Wi-Fi backhaul speed and retry thresholds", () => {
    const fastWifi = describeLink({ medium: "wifi_backhaul", speedMbps: 866, hops: 2 }, false);
    expect(fastWifi.iconKind).toBe("radio");
    expect(fastWifi.label).toBe("Wi-Fi 866 Mbit");
    expect(fastWifi.slow).toBe(false);

    const slowWifi = describeLink({ medium: "wifi_backhaul", speedMbps: 130, hops: 2 }, true);
    expect(slowWifi.slow).toBe(true);
    expect(slowWifi.label).toBe("Wi-Fi, slow");
    expect(slowWifi.slowReason).toContain("under 200 Mbit");

    const highRetries = describeLink(
      { medium: "wifi_backhaul", speedMbps: 433, retriesPct: 22 },
      true,
    );
    expect(highRetries.slow).toBe(true);
    expect(highRetries.slowReason).toContain("15%");
  });

  it("handles null speed and null hops gracefully", () => {
    const unknown = describeLink({ medium: "cable", speedMbps: null, hops: null }, true);
    expect(unknown.label).toBe("Cable");
    expect(unknown.hopBadge).toBe("");
    expect(unknown.slow).toBe(false);
  });
});

describe("summarizeSpeedChange", () => {
  it("formats a slowdown and speedup as a one-line summary", () => {
    expect(
      summarizeSpeedChange([
        {
          up: true,
          prev_up: true,
          prev_speed_mbps: 1000,
          speed_mbps: 100,
          at: "2026-12-03T10:00:00Z",
        },
      ]),
    ).toBe("Slowed to 100 Mbit on Dec 3");
    expect(
      summarizeSpeedChange([
        {
          up: true,
          prev_up: true,
          prev_speed_mbps: 100,
          speed_mbps: 1000,
          at: "2026-12-04T10:00:00Z",
        },
      ]),
    ).toBe("Sped up to 1 Gbit on Dec 4");
    expect(summarizeSpeedChange([])).toBe("");
  });
});
