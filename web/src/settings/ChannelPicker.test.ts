import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { ChannelPickerView } from "./ChannelPicker";

function view(overrides: Partial<Parameters<typeof ChannelPickerView>[0]> = {}) {
  return renderToStaticMarkup(
    createElement(ChannelPickerView, {
      band: "5g",
      value: "36",
      disabled: false,
      simple: false,
      dfsUnlocked: true,
      dfsAllowed: true,
      onChange: () => {},
      ...overrides,
    }),
  );
}

describe("ChannelPicker", () => {
  it("renders nothing while the DFS gate is closed", () => {
    expect(view({ dfsUnlocked: false })).toBe("");
  });

  it("renders nothing for a band without a radar check", () => {
    expect(view({ band: "2g" })).toBe("");
    expect(view({ band: "6g" })).toBe("");
  });

  it("offers DFS channels with the radar badge when the switch is on", () => {
    const html = view();
    expect(html).toContain("Common channels");
    expect(html).toContain('aria-label="Channel 100, radar check about 1 minute"');
    expect(html).toContain(">radar<");
    expect(html).not.toContain(">120<");
    expect(html).toContain("Channel 36");
  });

  it("hides DFS channels in Simple when the switch is off", () => {
    const html = view({ dfsAllowed: false, simple: true });
    expect(html).toContain("Channel 36");
    expect(html).not.toContain("Channel 100");
    expect(html).not.toContain("DFS channels are disabled");
  });

  it("shows DFS channels disabled with the reason in Expert when the switch is off", () => {
    const html = view({ dfsAllowed: false, simple: false });
    expect(html).toContain('aria-label="Channel 100, radar check about 1 minute"');
    expect(html).toContain('disabled=""');
    expect(html).toContain("DFS channels are disabled");
    expect(html).toContain("Allow DFS channels");
  });
});
