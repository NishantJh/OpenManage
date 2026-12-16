import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { SqmNightRun } from "../../types";
import {
  NightResult,
  nightStatusLabel,
  parseBusyLimit,
  parsePlanSpeed,
  quietNote,
} from "./SqmNightPanel";

const run: SqmNightRun = {
  id: 1,
  trigger: "manual",
  status: "suggested",
  started_at: "2026-12-12T03:00:00Z",
  finished_at: "2026-12-12T03:10:00Z",
  prior_down_kbps: 50000,
  prior_up_kbps: 10000,
  base_down_mbps: 200,
  base_up_mbps: 40,
  base_bloat_ms: 140,
  chosen_down_kbps: 180000,
  chosen_up_kbps: 36000,
  candidates: [
    {
      fraction: 0.95,
      down_kbps: 190000,
      up_kbps: 38000,
      down_mbps: 190,
      idle_ms: 10,
      loaded_ms: 70,
      bloat_ms: 60,
    },
    {
      fraction: 0.9,
      down_kbps: 180000,
      up_kbps: 36000,
      down_mbps: 180,
      idle_ms: 10,
      loaded_ms: 16,
      bloat_ms: 6,
    },
  ],
  note: "",
};

describe("night tune result", () => {
  it("shows the real line speed, each tried rate and the best one", () => {
    const html = renderToStaticMarkup(createElement(NightResult, { run }));
    expect(html).toContain("200 / 40 Mbit/s");
    expect(html).toContain("+60 ms lag under load");
    expect(html).toContain("180 Mbit/s down");
    expect(html).toContain("best");
  });
  it("names every status in plain words", () => {
    expect(nightStatusLabel("restore_failed")).toMatch(/not restored/);
    expect(nightStatusLabel("failed")).toMatch(/restored/);
    expect(nightStatusLabel("skipped")).toBe("Skipped, nothing changed");
    expect(nightStatusLabel("kept")).toBe("Best limits kept");
  });
});

describe("quiet hours and busy limit", () => {
  it("parses the busy limit", () => {
    expect(parseBusyLimit("")).toBe(0);
    expect(parseBusyLimit("0.5")).toBe(500);
    expect(parseBusyLimit("12")).toBe(12000);
    expect(parseBusyLimit("0.05")).toBeNull();
    expect(parseBusyLimit("5000")).toBeNull();
    expect(parseBusyLimit("abc")).toBeNull();
  });
  it("parses the ISP plan speed", () => {
    expect(parsePlanSpeed("")).toBe(0);
    expect(parsePlanSpeed("200")).toBe(200000);
    expect(parsePlanSpeed("0.5")).toBeNull();
    expect(parsePlanSpeed("200000")).toBeNull();
    expect(parsePlanSpeed("x")).toBeNull();
  });
  it("explains learned and unlearned quiet hours", () => {
    expect(quietNote({ ok: true, hour: 23, days: 9 }, 3)).toContain("23:00 to 02:00");
    expect(quietNote({ ok: false, hour: 0, days: 1 }, 3)).toContain("03:00");
  });
});
