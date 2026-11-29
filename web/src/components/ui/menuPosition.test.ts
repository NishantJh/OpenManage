import { describe, expect, it } from "vitest";
import { chooseMenuPlacement, intersectBounds } from "./menuPosition";

const desktop = { left: 12, top: 12, right: 1428, bottom: 888 };
const phone = { left: 12, top: 12, right: 378, bottom: 832 };

describe("intersectBounds", () => {
  it("intersects two bounding rects cleanly", () => {
    expect(intersectBounds(desktop, { left: 280, top: 80, right: 1050, bottom: 950 })).toEqual({
      left: 280,
      top: 80,
      right: 1050,
      bottom: 888,
    });
  });
});

describe("chooseMenuPlacement", () => {
  it("keeps start alignment when trigger is on the left and panel fits", () => {
    expect(
      chooseMenuPlacement({
        trigger: { left: 28, right: 188, top: 180, bottom: 214 },
        panel: { width: 260, height: 220 },
        bounds: desktop,
        preferredAlign: "start",
      }),
    ).toEqual({ align: "start", side: "bottom", shiftX: 0 });
  });

  it("flips end-aligned menu to start when on the left edge of a container or viewport", () => {
    expect(
      chooseMenuPlacement({
        trigger: { left: 296, right: 456, top: 180, bottom: 214 },
        panel: { width: 260, height: 220 },
        bounds: intersectBounds(desktop, { left: 280, top: 100, right: 1050, bottom: 888 }),
        preferredAlign: "end",
      }),
    ).toEqual({ align: "start", side: "bottom", shiftX: 0 });
  });

  it("flips start-aligned menu to end when on the right edge", () => {
    expect(
      chooseMenuPlacement({
        trigger: { left: 1260, right: 1420, top: 180, bottom: 214 },
        panel: { width: 260, height: 220 },
        bounds: desktop,
        preferredAlign: "start",
      }),
    ).toEqual({ align: "end", side: "bottom", shiftX: 0 });
  });

  it("preserves preferred alignment in the middle of the row", () => {
    const mid = { left: 500, right: 660, top: 180, bottom: 214 };
    expect(
      chooseMenuPlacement({
        trigger: mid,
        panel: { width: 260, height: 220 },
        bounds: desktop,
        preferredAlign: "start",
      }),
    ).toEqual({ align: "start", side: "bottom", shiftX: 0 });
    expect(
      chooseMenuPlacement({
        trigger: mid,
        panel: { width: 260, height: 220 },
        bounds: desktop,
        preferredAlign: "end",
      }),
    ).toEqual({ align: "end", side: "bottom", shiftX: 0 });
  });

  it("shifts horizontally to stay inside narrow 390 px viewport when trigger is centered", () => {
    expect(
      chooseMenuPlacement({
        trigger: { left: 150, right: 240, top: 180, bottom: 214 },
        panel: { width: 300, height: 200 },
        bounds: phone,
        preferredAlign: "start",
      }),
    ).toEqual({ align: "start", side: "bottom", shiftX: -72 });
  });

  it("flips to top when opening downward would clip the bottom edge", () => {
    expect(
      chooseMenuPlacement({
        trigger: { left: 28, right: 188, top: 700, bottom: 734 },
        panel: { width: 260, height: 200 },
        bounds: desktop,
        preferredAlign: "start",
      }),
    ).toEqual({ align: "start", side: "top", shiftX: 0 });
  });
});
