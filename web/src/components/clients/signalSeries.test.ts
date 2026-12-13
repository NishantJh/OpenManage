import { describe, expect, it } from "vitest";
import { buildSignalGeometry, signalBandOf, summarizeSignal } from "./signalSeries";

describe("signalSeries", () => {
  it("classifies dBm bands cleanly", () => {
    expect(signalBandOf(-55)).toBe("good");
    expect(signalBandOf(-65)).toBe("good");
    expect(signalBandOf(-70)).toBe("ok");
    expect(signalBandOf(-80)).toBe("weak");
    expect(signalBandOf(null)).toBe("none");
  });

  it("returns empty summary when no points exist", () => {
    const s = summarizeSignal([], "24h");
    expect(s.band).toBe("none");
    expect(s.latestMedian).toBeNull();
    expect(s.sentence).toContain("No signal readings");
  });

  it("summarizes strong and weak windows with averages", () => {
    const strong = summarizeSignal(
      [
        {
          hour: "2026-12-12T09:00:00Z",
          median_dbm: -58,
          min_dbm: -62,
          max_dbm: -55,
          link_rate_mbps: 866,
          retry_pct: 2.0,
          samples: 10,
        },
        {
          hour: "2026-12-12T10:00:00Z",
          median_dbm: -60,
          min_dbm: -64,
          max_dbm: -56,
          link_rate_mbps: 780,
          retry_pct: 4.0,
          samples: 10,
        },
      ],
      "24h",
    );
    expect(strong.band).toBe("good");
    expect(strong.minDbm).toBe(-64);
    expect(strong.maxDbm).toBe(-55);
    expect(strong.avgLinkRate).toBe(823);
    expect(strong.avgRetryPct).toBe(3.0);

    const weak = summarizeSignal(
      [
        {
          hour: "2026-12-12T10:00:00Z",
          median_dbm: -82,
          min_dbm: -85,
          max_dbm: -78,
          link_rate_mbps: 65,
          retry_pct: 20,
          samples: 5,
        },
      ],
      "7d",
    );
    expect(weak.band).toBe("weak");
    expect(weak.sentence).toContain("7 days");
  });

  it("builds SVG polyline and min/max band coordinates", () => {
    const g = buildSignalGeometry(
      [
        {
          hour: "2026-12-12T09:00:00Z",
          median_dbm: -60,
          min_dbm: -66,
          max_dbm: -55,
          link_rate_mbps: null,
          retry_pct: null,
          samples: 4,
        },
        {
          hour: "2026-12-12T10:00:00Z",
          median_dbm: -70,
          min_dbm: -75,
          max_dbm: -65,
          link_rate_mbps: null,
          retry_pct: null,
          samples: 4,
        },
      ],
      200,
      80,
    );
    expect(g.line.split(" ")).toHaveLength(2);
    expect(g.band.split(" ")).toHaveLength(4);
  });
});
