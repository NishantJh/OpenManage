import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { FloorRoom } from "../../types";
import WallsTab from "./WallsTab";

const rooms: FloorRoom[] = [
  { id: "r1", name: "Living room", x: 0, y: 0, w: 6, h: 4, walls: { w: "brick" } },
  { id: "r2", name: "Kitchen", x: 6, y: 0, w: 4, h: 4 },
];

describe("WallsTab", () => {
  it("hides All walls and New rooms start as for readonly viewers", () => {
    const html = renderToStaticMarkup(
      createElement(WallsTab, {
        rooms,
        floorName: "Ground",
        roomId: "r1",
        defaultWall: "drywall",
        canEdit: false,
        onPick: () => {},
        patchRoom: () => {},
        onApplyAll: () => {},
        onDefaultWall: () => {},
        onAddRoom: () => {},
      }),
    );
    expect(html).not.toContain("All walls");
    expect(html).not.toContain("Apply to this floor");
    expect(html).not.toContain("New rooms start as");
    expect(html).toContain("Living room");
  });

  it("shows All walls and New rooms start as when editing is allowed", () => {
    const html = renderToStaticMarkup(
      createElement(WallsTab, {
        rooms,
        floorName: "Ground",
        roomId: "r1",
        defaultWall: "concrete",
        canEdit: true,
        onPick: () => {},
        patchRoom: () => {},
        onApplyAll: () => {},
        onDefaultWall: () => {},
        onAddRoom: () => {},
      }),
    );
    expect(html).toContain("All walls");
    expect(html).toContain("Apply to this floor");
    expect(html).toContain("New rooms start as");
    expect(html).toContain("Changes 1 wall in 1 room on Ground.");
    expect(html).toContain("East: shared with Kitchen");
    expect(html).not.toContain("Sides differ, fixed on next edit");
  });

  it("shows stronger material and differing-sides hint when touching walls disagree", () => {
    const mismatch: FloorRoom[] = [
      { id: "r1", name: "Bedroom 1", x: 0, y: 0, w: 4, h: 4, walls: { e: "open" } },
      { id: "r2", name: "Bathroom 1", x: 4, y: 0, w: 3, h: 4, walls: { w: "brick" } },
    ];
    const html = renderToStaticMarkup(
      createElement(WallsTab, {
        rooms: mismatch,
        floorName: "Ground",
        roomId: "r1",
        defaultWall: "drywall",
        canEdit: true,
        onPick: () => {},
        patchRoom: () => {},
        onApplyAll: () => {},
        onDefaultWall: () => {},
        onAddRoom: () => {},
      }),
    );
    expect(html).toContain("East: shared with Bathroom 1");
    expect(html).toContain("Sides differ, fixed on next edit");
    expect(html).toContain("fp-wall-swatch fp-wall-brick");
  });

  it("shows open joined label instead of a wall selector on joined internal edges", () => {
    const joined: FloorRoom[] = [
      { id: "r1", name: "Living room", x: 0, y: 0, w: 6, h: 4, group: "living" },
      { id: "r1b", name: "Living room", x: 0, y: 4, w: 3.5, h: 3, group: "living" },
    ];
    const html = renderToStaticMarkup(
      createElement(WallsTab, {
        rooms: joined,
        floorName: "Ground",
        roomId: "r1b",
        defaultWall: "drywall",
        canEdit: true,
        onPick: () => {},
        patchRoom: () => {},
        onApplyAll: () => {},
        onDefaultWall: () => {},
        onAddRoom: () => {},
      }),
    );
    expect(html).toContain("Living room (part 2)");
    expect(html).toContain("Open (joined)");
  });
});
