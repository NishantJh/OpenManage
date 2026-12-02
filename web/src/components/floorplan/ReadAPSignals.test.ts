import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import ReadAPSignals, { readResultText } from "./ReadAPSignals";

const render = (placed: number, canEdit = true) =>
  renderToStaticMarkup(
    createElement(ReadAPSignals, { placed, nameOf: () => "Hall AP", canEdit, onDone: () => {} }),
  );

describe("readResultText", () => {
  it("says it in plain words", () => {
    expect(readResultText({ device_id: "a", status: "ok", heard: 1 })).toBe(
      "Heard 1 other access point.",
    );
    expect(readResultText({ device_id: "a", status: "ok", heard: 3 })).toBe(
      "Heard 3 other access points.",
    );
    expect(readResultText({ device_id: "a", status: "busy", heard: 0 })).toMatch(/Skipped/);
    expect(readResultText({ device_id: "a", status: "failed", heard: 0 })).toMatch(/Could not/);
  });
});

describe("ReadAPSignals", () => {
  it("offers the opt-in scan and never starts it ticked", () => {
    const html = render(3);
    expect(html).toContain("Read AP signals");
    expect(html).toContain("Nobody is disconnected");
    expect(html).not.toContain("checked");
    expect(html).not.toContain("disabled");
  });
  it("is off with fewer than two access points or without edit rights", () => {
    expect(render(1)).toContain("Place at least two access points");
    expect(render(1)).toContain("disabled");
    expect(render(3, false)).toContain("disabled");
  });
});
