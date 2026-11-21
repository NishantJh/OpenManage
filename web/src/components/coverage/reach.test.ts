import { describe, expect, it } from "vitest";
import type { ReachView } from "../../types";
import { heatID, heatStops, pointDBM, reachAt, reachPolygon, reachRadius, rayAt } from "./reach";

const floorRays = (d: number) => Array.from({ length: 72 }, () => d);

const view = (): ReachView => ({
  band: "5",
  floors: { strong: -60, usable: -67, weak: -75 },
  note: "Estimate, not a measurement",
  aps: [
    {
      device_id: "ap1",
      p0_used: -40,
      adjusted_by: 0,
      rays: { strong: floorRays(4), usable: floorRays(8), weak: floorRays(12) },
    },
    {
      device_id: "ap2",
      p0_used: -40,
      adjusted_by: 0,
      rays: { strong: floorRays(1), usable: floorRays(2), weak: floorRays(3) },
    },
  ],
});

describe("reachPolygon", () => {
  it("draws one point per ray, starting east", () => {
    const p = reachPolygon([1, 1, 1, 1]);
    const pts = p.split(" ");
    expect(pts).toHaveLength(4);
    expect(pts[0]).toBe("1.00,0.00");
    expect(p).not.toContain("NaN");
  });
});

describe("rayAt", () => {
  it("reads the ray and interpolates between neighbours, wrapping at 2π", () => {
    const rays = [10, 20, 30, 40];
    expect(rayAt(rays, 0)).toBe(10);
    expect(rayAt(rays, Math.PI / 4)).toBeCloseTo(15);
    expect(rayAt(rays, -Math.PI / 4)).toBeCloseTo(25);
  });
});

describe("pointDBM", () => {
  const ap = view().aps[0];
  it("interpolates between the band edges", () => {
    expect(pointDBM(ap, { x: 0, y: 0 }, 2, 0, view().floors)).toBeCloseTo(-50);
    expect(pointDBM(ap, { x: 0, y: 0 }, 6, 0, view().floors)).toBeCloseTo(-63.5);
    expect(pointDBM(ap, { x: 0, y: 0 }, 10, 0, view().floors)).toBeCloseTo(-71);
  });
  it("falls below the weak floor outside it", () => {
    expect(pointDBM(ap, { x: 0, y: 0 }, 40, 0, view().floors)).toBeLessThan(-75);
  });
});

describe("reachAt", () => {
  it("picks the strongest access point and names the band", () => {
    const placements = [
      { device_id: "ap1", x: 0, y: 0 },
      { device_id: "ap2", x: 20, y: 0 },
    ];
    expect(reachAt(view(), placements, 1, 0)).toMatchObject({ label: "Strong", device_id: "ap1" });
    expect(reachAt(view(), placements, 19, 0)).toMatchObject({ device_id: "ap2" });
    expect(reachAt(view(), placements, 6, 0)?.label).toBe("Good");
    expect(reachAt(view(), placements, 60, 0)?.label).toBe("Weak");
    expect(reachAt(view(), [], 6, 0)).toBeNull();
    // An access point with no placement is ignored.
    expect(reachAt(view(), [{ device_id: "ap2", x: 20, y: 0 }], 0, 0)?.device_id).toBe("ap2");
  });
});

describe("reachRadius", () => {
  it("averages the rays of one band", () => {
    expect(reachRadius([2, 4, 6])).toBe(4);
    expect(reachRadius([])).toBe(0);
  });
});

describe("heat gradient", () => {
  it("fades from the access point outward and keeps the bands ordered", () => {
    for (const band of ["strong", "usable", "weak"] as const) {
      const stops = heatStops(band);
      expect(stops[0].offset).toBe(0);
      expect(stops.at(-1)?.offset).toBe(1);
      expect(stops[0].opacity).toBe(1);
      expect(stops.at(-1)!.opacity).toBeLessThan(1);
      for (let i = 1; i < stops.length; i++) {
        expect(stops[i].opacity).toBeLessThan(stops[i - 1].opacity);
      }
    }
    expect(heatStops("strong")[1].opacity).toBeGreaterThan(heatStops("weak")[1].opacity);
  });
  it("names one gradient per access point and band", () => {
    expect(heatID("ap-1", "strong")).toBe("fp-reach-heat-ap-1-strong");
    expect(heatID("ap-1", "strong")).not.toBe(heatID("ap-1", "weak"));
  });
});
