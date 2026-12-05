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
    expect(html).toContain("switched off");
  });

  it("offers a one-click prompt to turn DFS on when the switch is off, in Simple and Expert", () => {
    for (const simple of [true, false]) {
      const html = view({ dfsAllowed: false, simple, onAllowDfs: () => {} });
      expect(html).toContain("Turn on DFS channels");
      expect(html).toContain("radio stays silent for about a minute");
    }
    expect(view({ dfsAllowed: true, onAllowDfs: () => {} })).not.toContain("Turn on DFS channels");
    expect(view({ dfsAllowed: false, dfsRegion: "UNSET", onAllowDfs: () => {} })).not.toContain(
      "Turn on DFS channels",
    );
  });

  it("shows the fix slot instead of the bare no-rules line when one is given", () => {
    const html = view({
      dfsAllowed: true,
      dfsRegion: "UNSET",
      rulesSlot: createElement("div", { className: "slot-here" }, "Share a solution on GitHub"),
    });
    expect(html).toContain("Share a solution on GitHub");
    expect(html).not.toContain("DFS-UNSET");
  });

  it("hides DFS channels in Simple when the country has no radar rules", () => {
    const html = view({ dfsAllowed: true, simple: true, dfsRegion: "UNSET", dfsNote: "" });
    expect(html).toContain("Channel 36");
    expect(html).not.toContain("Channel 100");
    expect(html).toContain("DFS is not available with your country setting.");
  });

  it("shows the DFS-UNSET fact and disables DFS channels in Expert", () => {
    const html = view({
      dfsAllowed: true,
      simple: false,
      dfsRegion: "UNSET",
      dfsNote:
        "This device's country (IN) has no radar rules in its regulatory database, so DFS channels cannot be used.",
    });
    expect(html).toContain('aria-label="Channel 100, radar check about 1 minute"');
    expect(html).toContain('disabled=""');
    expect(html).toContain("no radar rules");
    expect(html).toContain("DFS-UNSET");
    expect(html).not.toContain("Allow DFS channels");
  });

  it("says the rules could not be read, not a country problem, in Simple", () => {
    const html = view({
      dfsAllowed: true,
      simple: true,
      dfsRegion: "unknown",
      onRecheckDfs: () => {},
    });
    expect(html).toContain("could not read this device&#x27;s radar rules");
    expect(html).not.toContain("country setting");
    expect(html).toContain("Check again");
  });

  it("fails closed when the radar region could not be read", () => {
    const html = view({ dfsAllowed: true, simple: false, dfsRegion: "unknown" });
    expect(html).toContain('disabled=""');
    expect(html).toContain("could not read this device");
  });

  it("keeps DFS channels usable when the country has a radar region", () => {
    const html = view({ dfsAllowed: true, simple: false, dfsRegion: "ETSI" });
    expect(html).toContain('aria-label="Channel 100, radar check about 1 minute"');
    expect(html).not.toContain("no radar rules");
    expect(html).not.toContain("DFS is not available");
  });
});
