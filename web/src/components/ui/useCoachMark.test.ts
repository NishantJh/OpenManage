import { describe, expect, it } from "vitest";
import { coachKey, rectsOverlap, shouldShowCoach } from "./useCoachMark";

describe("coach marks", () => {
  it("shows once per page and browser, and never in Expert mode", () => {
    expect(shouldShowCoach({ stored: null, enabled: true })).toBe(true);
    expect(shouldShowCoach({ stored: "1", enabled: true })).toBe(false);
    expect(shouldShowCoach({ stored: null, enabled: false })).toBe(false);
    expect(coachKey("devices")).toBe("om_coach_devices");
    expect(coachKey("home")).not.toBe(coachKey("usage"));
  });

  it("hides only when the control and the tip share pixels", () => {
    const tip = { left: 20, right: 360, top: 700, bottom: 760 };
    expect(rectsOverlap(tip, { left: 40, right: 200, top: 720, bottom: 750 })).toBe(true);
    expect(rectsOverlap(tip, { left: 40, right: 200, top: 600, bottom: 700 })).toBe(false);
    expect(rectsOverlap(tip, { left: 360, right: 420, top: 700, bottom: 760 })).toBe(false);
  });
});
