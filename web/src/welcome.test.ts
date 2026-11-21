import { describe, expect, it } from "vitest";
import { shouldShowWelcome, welcomeDone, welcomeStep } from "./welcome";

describe("shouldShowWelcome", () => {
  it("shows once on a fresh database for an administrator", () => {
    expect(shouldShowWelcome({ role: "admin", deviceCount: 0, loading: false, stored: null })).toBe(
      true,
    );
  });
  it("never shows to read-only users, after a skip, or once a device exists", () => {
    expect(
      shouldShowWelcome({ role: "readonly", deviceCount: 0, loading: false, stored: null }),
    ).toBe(false);
    expect(
      shouldShowWelcome({ role: "operator", deviceCount: 0, loading: false, stored: null }),
    ).toBe(false);
    expect(shouldShowWelcome({ role: "admin", deviceCount: 1, loading: false, stored: null })).toBe(
      false,
    );
    expect(shouldShowWelcome({ role: "admin", deviceCount: 0, loading: true, stored: null })).toBe(
      false,
    );
    expect(
      shouldShowWelcome({ role: "admin", deviceCount: 0, loading: false, stored: "done" }),
    ).toBe(false);
  });
});

describe("welcome progress", () => {
  it("resumes on a stored step and clamps a bad value to the first step", () => {
    expect(welcomeStep(null)).toBe(1);
    expect(welcomeStep("3")).toBe(3);
    expect(welcomeStep("9")).toBe(1);
    expect(welcomeStep("nope")).toBe(1);
  });
  it("reads the done flag", () => {
    expect(welcomeDone("done")).toBe(true);
    expect(welcomeDone("2")).toBe(false);
    expect(welcomeDone(null)).toBe(false);
  });
});
