import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { FloorRoom, ReachView } from "../../types";
import ReachLayer, { ReachLegend } from "./ReachLayer";
import CoverageLayer from "./CoverageLayer";
import {
  buildReachZones,
  groupReachBand,
  pointDBM,
  rayAt,
  reachAt,
  reachBandForDBm,
  reachChipLayout,
  reachPolygon,
  reachRadius,
  roomReachBand,
  withOtherFloorAPs,
} from "./reach";

const floorRays = (d: number) => Array.from({ length: 72 }, () => d);

const view = (): ReachView => ({
  band: "5",
  floors: { strong: -65, usable: -75, weak: -82 },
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
    expect(pointDBM(ap, { x: 0, y: 0 }, 2, 0, view().floors)).toBeCloseTo(-52.5);
    expect(pointDBM(ap, { x: 0, y: 0 }, 6, 0, view().floors)).toBeCloseTo(-70);
    expect(pointDBM(ap, { x: 0, y: 0 }, 10, 0, view().floors)).toBeCloseTo(-78.5);
  });
  it("falls below the weak floor outside it", () => {
    expect(pointDBM(ap, { x: 0, y: 0 }, 40, 0, view().floors)).toBeLessThan(-82);
  });
});

describe("reachAt and band classification", () => {
  it("maps dBm values to ordered band labels", () => {
    const floors = view().floors;
    expect(reachBandForDBm(-55, floors)).toBe("Strong");
    expect(reachBandForDBm(-65, floors)).toBe("Strong");
    expect(reachBandForDBm(-65.1, floors)).toBe("Good");
    expect(reachBandForDBm(-75, floors)).toBe("Good");
    expect(reachBandForDBm(-75.1, floors)).toBe("Weak");
    expect(reachBandForDBm(-82, floors)).toBe("Weak");
  });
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

describe("buildReachZones", () => {
  it("returns empty paths when no active placements exist", () => {
    expect(buildReachZones(view(), [], { x: -1, y: -1, w: 12, h: 12 })).toEqual({
      strongPath: "",
      usablePath: "",
      weakPath: "",
      weakClipPath: "",
    });
  });

  it("builds closed contours for Strong, Good, and Weak without NaN", () => {
    const zones = buildReachZones(view(), [{ device_id: "ap1", x: 5, y: 5 }], {
      x: -1,
      y: -1,
      w: 20,
      h: 14,
    });
    expect(zones.strongPath).toMatch(/^M.*Z$/);
    expect(zones.usablePath).toMatch(/^M.*Z$/);
    expect(zones.weakPath).toMatch(/^M.*Z$/);
    expect(zones.weakClipPath).toMatch(/^M.*Z$/);
    // Good punches Strong out via evenodd so strongPath is appended inside usablePath.
    expect(zones.usablePath.includes(zones.strongPath)).toBe(true);
    expect(zones.strongPath + zones.usablePath + zones.weakPath).not.toContain("NaN");
  });
});

describe("roomReachBand and chip layout", () => {
  const placements = [{ device_id: "ap1", x: 2, y: 2 }];
  const smallStrongRoom: FloorRoom = { id: "r1", name: "Study", x: 0, y: 0, w: 3, h: 3 };
  const mixedRoom: FloorRoom = { id: "r2", name: "Hall", x: 0, y: 0, w: 7, h: 3 };
  const farRoom: FloorRoom = { id: "r3", name: "Garage", x: 8, y: 0, w: 4, h: 4 };

  it("takes the worst band across centre and corners", () => {
    expect(roomReachBand(view(), placements, smallStrongRoom)).toMatchObject({
      label: "Strong",
      key: "strong",
    });
    // Corner (7, 3) is 5.1m from ap1 -> Good, while centre is Strong -> room chip reads Good.
    expect(roomReachBand(view(), placements, mixedRoom)).toMatchObject({
      label: "Good",
      key: "usable",
    });
    expect(roomReachBand(view(), placements, farRoom)).toMatchObject({
      label: "Weak",
      key: "weak",
    });
    expect(roomReachBand(view(), [], smallStrongRoom)).toBeNull();
    // Joined L-shaped room checks every part so the weaker leg governs the single group chip.
    const legA: FloorRoom = { id: "la", name: "Living", x: 0, y: 0, w: 3, h: 3, group: "liv" };
    const legB: FloorRoom = { id: "lb", name: "Living", x: 3, y: 0, w: 6, h: 3, group: "liv" };
    expect(groupReachBand(view(), placements, [legA, legB])).toMatchObject({
      label: "Good",
      key: "usable",
    });
  });

  it("reads Strong for a concrete-walled room with an inset AP and Weak behind the wall", () => {
    const room: FloorRoom = {
      id: "r-concrete",
      name: "Living room",
      x: 0,
      y: 0,
      w: 16,
      h: 4,
      walls: { n: "concrete", e: "concrete", s: "concrete", w: "concrete" },
    };
    const behindWall: FloorRoom = {
      id: "r-behind",
      name: "Hall",
      x: 16,
      y: 0,
      w: 6,
      h: 4,
      walls: { n: "concrete", e: "concrete", s: "concrete", w: "concrete" },
    };
    const ap = { device_id: "ap1", x: 8, y: 0.15 };
    const floors = { strong: -65, usable: -75, weak: -82 };
    const concreteLoss = 16;
    const p0 = -40;
    const dist = (loss: number, floor: number) => Math.pow(10, (p0 - loss - floor) / 22);
    const raysFor = (floor: number) =>
      Array.from({ length: 72 }, (_, k) => {
        const a = (2 * Math.PI * k) / 72;
        const dx = Math.cos(a);
        const dy = Math.sin(a);
        const tx = dx > 1e-9 ? (16 - ap.x) / dx : dx < -1e-9 ? (0 - ap.x) / dx : Infinity;
        const ty = dy > 1e-9 ? (4 - ap.y) / dy : dy < -1e-9 ? (0 - ap.y) / dy : Infinity;
        const tWall = Math.min(tx, ty);
        const dFree = dist(0, floor);
        const dWall = dist(concreteLoss, floor);
        if (dFree <= tWall) return dFree;
        if (dWall <= tWall) return tWall;
        return dWall;
      });
    const concreteView: ReachView = {
      band: "5",
      floors,
      note: "Estimate, not a measurement",
      aps: [
        {
          device_id: "ap1",
          p0_used: p0,
          adjusted_by: 0,
          rays: {
            strong: raysFor(floors.strong),
            usable: raysFor(floors.usable),
            weak: raysFor(floors.weak),
          },
        },
      ],
    };
    expect(roomReachBand(concreteView, [ap], room)).toMatchObject({
      label: "Strong",
      key: "strong",
    });
    expect(roomReachBand(concreteView, [ap], behindWall)).toMatchObject({
      label: "Weak",
      key: "weak",
    });
  });

  it("shows chip in spacious rooms, hides in small rooms, and avoids AP obstacles", () => {
    const px = 0.02; // 50 px per metre
    // 5m x 4m room -> 250px x 200px: fits comfortably at centre.
    const big: FloorRoom = { id: "r", name: "Living room", x: 0, y: 0, w: 5, h: 4 };
    const clear = reachChipLayout(big, "Strong", px, 42, []);
    expect(clear).not.toBeNull();
    expect(clear!.cx).toBeCloseTo(2.5);
    expect(clear!.cy).toBeCloseTo(2);

    // AP circle + pill directly on centre forces layout to shift away cleanly.
    const obstacle = { x: 1.8, y: 1.5, w: 1.4, h: 1.0 };
    const shifted = reachChipLayout(big, "Strong", px, 42, [obstacle]);
    expect(shifted).not.toBeNull();
    expect(Math.hypot(shifted!.cx - 2.5, shifted!.cy - 2)).toBeGreaterThan(0.5);

    // Small 1.2m x 1.2m room (60px x 60px) cannot fit chip below title.
    const tiny: FloorRoom = { id: "t", name: "Closet", x: 0, y: 0, w: 1.2, h: 1.2 };
    expect(reachChipLayout(tiny, "Strong", px, 42, [])).toBeNull();
  });
});

describe("ReachLayer and ReachLegend markup", () => {
  it("renders disjoint banded zones, weak hatch pattern, and underlying arcs", () => {
    const html = renderToStaticMarkup(
      createElement(ReachLayer, {
        view: view(),
        placements: [{ device_id: "ap1", x: 5, y: 5 }],
        rooms: [{ id: "r1", name: "Living room", x: 0, y: 0, w: 10, h: 10 }],
        P: (n: number) => n * 0.02,
        animate: false,
        bounds: { x: -1, y: -1, w: 14, h: 14 },
      }),
    );
    expect(html).toContain("fp-reach-weak-hatch");
    expect(html).toContain("fp-reach-zone-strong");
    expect(html).toContain("fp-reach-zone-usable");
    expect(html).toContain("fp-reach-zone-weak");
    expect(html).toContain("fp-reach-arc-usable");
    expect(html).not.toContain("NaN");
    // Zones are clipped by a mask: a clipPath XORs the overlapping rooms and blanks them.
    expect(html).toContain('<mask id="fp-reach-mask"');
    expect(html).toContain('mask="url(#fp-reach-mask)"');
  });

  it("renders plain band meanings and keeps dBm in tooltips only", () => {
    const html = renderToStaticMarkup(
      createElement(ReachLegend, {
        view: view(),
        onSetWalls: () => {},
        fitNote: "Using typical values.",
      }),
    );
    expect(html).toContain("great for video and games");
    expect(html).toContain("fine for browsing and calls");
    expect(html).toContain("may drop or be slow");
    expect(html).toContain("Estimate from your walls and doors, not a measurement.");
    expect(html).toContain("Using typical values.");
    expect(html).toContain("Click a door to open or close it.");
    expect(html).toContain('title="About -65 dBm or better"');
    expect(html).not.toContain("<small>about -65 dBm");
  });

  it("renders union path for joined L-shaped rooms in ReachLayer clip mask and CoverageLayer", () => {
    const joined: FloorRoom[] = [
      { id: "r1", name: "Living room", x: 0, y: 0, w: 6, h: 4, floor: "ground", group: "living" },
      { id: "r1b", name: "Living room", x: 0, y: 4, w: 3.5, h: 3, group: "living" },
    ];
    const reachHtml = renderToStaticMarkup(
      createElement(ReachLayer, {
        view: view(),
        placements: [{ device_id: "ap1", x: 3, y: 2 }],
        rooms: joined,
        firstFloor: "ground",
        P: (n: number) => n * 0.02,
        animate: false,
        bounds: { x: -1, y: -1, w: 10, h: 10 },
      }),
    );
    expect(reachHtml).toContain("M0 0 L6 0 L6 4 L3.5 4 L3.5 7 L0 7 Z");
    const covHtml = renderToStaticMarkup(
      createElement(CoverageLayer, {
        rooms: joined,
        firstFloor: "ground",
        view: {
          source: "model",
          hints: [],
          rooms: [
            {
              id: "r1",
              name: "Living room",
              verdict: "good",
              aps: [],
              samples: 5,
              stale: false,
            },
          ],
        },
        P: (n: number) => n * 0.02,
        onPick: () => {},
        onZoom: () => {},
      }),
    );
    expect(covHtml).toContain("M0 0 L6 0 L6 4 L3.5 4 L3.5 7 L0 7 Z");
    expect(covHtml).toContain("Living room: Good coverage");
  });
});

describe("withOtherFloorAPs", () => {
  it("adds only online access points from other floors", () => {
    const v = view();
    v.aps = [
      { ...v.aps[0], device_id: "up", other_floor: true, floor: "f2", x: 1, y: 2 },
      { ...v.aps[0], device_id: "off", other_floor: true, floor: "f2", x: 3, y: 4 },
    ];
    const got = withOtherFloorAPs(v, [], (id) => id !== "off");
    expect(got.map((a) => a.device_id)).toEqual(["up"]);
  });
});

describe("2D reach grid and AP-inside-room grading", () => {
  it("samples the 2D physics grid in reachAt and buildReachZones", () => {
    const p = [{ device_id: "ap1", x: 0, y: 0 }];
    const v = {
      ...view(),
      grid: {
        x0: 0,
        y0: 0,
        step: 2,
        cols: 3,
        rows: 3,
        dbm: [-50, -52, -68, -52, -55, -70, -68, -70, -80],
      },
    };
    const hit = reachAt(v, p, 1, 1);
    expect(hit).not.toBeNull();
    expect(hit!.label).toBe("Strong");
    expect(hit!.dbm).toBeCloseTo(-52.25, 2);
    const zones = buildReachZones(v, p, { x: 0, y: 0, w: 4, h: 4 });
    expect(zones.strongPath.length).toBeGreaterThan(0);
  });

  it("does not label a room Weak when an active AP is explicitly assigned to that room", () => {
    const room: FloorRoom = { id: "r-ap", name: "Office", x: 0, y: 0, w: 4, h: 4 };
    const v = {
      ...view(),
      grid: {
        x0: 0,
        y0: 0,
        step: 2,
        cols: 3,
        rows: 3,
        dbm: [-48, -52, -58, -52, -55, -60, -58, -60, -95],
      },
    };
    const band = roomReachBand(v, [{ device_id: "ap1", x: 0.2, y: 0.2, room_id: "r-ap" }], room);
    expect(band?.label).toBe("Strong");
  });
});
