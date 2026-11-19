import { describe, expect, it } from "vitest";
import type { ReachView } from "../../types";
import { fadeDelays, pointDBM, reachAt, reachPolygon, reachRadius, rayAt } from "./reach";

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
    expect(reachAt(view(), placements, 6, 0)?.label).toBe("Usable");
    expect(reachAt(view(), placements, 60, 0)?.label).toBe("Weak");
    expect(reachAt(view(), [], 6, 0)).toBeNull();
    // An access point with no placement is ignored.
    expect(reachAt(view(), [{ device_id: "ap2", x: 20, y: 0 }], 0, 0)?.device_id).toBe("ap2");
  });
});

describe("fadeDelays and reachRadius", () => {
  it("spaces the copies evenly over the loop", () => {
    expect(fadeDelays(3, 4000)).toEqual([0, 1333, 2667]);
    expect(fadeDelays(0, 4000)).toEqual([]);
  });
  it("averages the rays of one band", () => {
    expect(reachRadius([2, 4, 6])).toBe(4);
    expect(reachRadius([])).toBe(0);
  });
});
