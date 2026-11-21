import { describe, expect, it } from "vitest";
import { coachKey, shouldShowCoach } from "./useCoachMark";

describe("coach marks", () => {
  it("shows once per page and browser, and never in Expert mode", () => {
    expect(shouldShowCoach({ stored: null, enabled: true })).toBe(true);
    expect(shouldShowCoach({ stored: "1", enabled: true })).toBe(false);
    expect(shouldShowCoach({ stored: null, enabled: false })).toBe(false);
    expect(coachKey("devices")).toBe("om_coach_devices");
    expect(coachKey("home")).not.toBe(coachKey("usage"));
  });
});
