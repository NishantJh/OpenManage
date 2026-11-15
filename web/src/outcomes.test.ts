import { describe, expect, it } from "vitest";
import { radioRestartOutcome, roamingOutcome } from "./outcomes";

describe("radioRestartOutcome", () => {
  it("names one access point", () => {
    expect(radioRestartOutcome(["Hall"]).notice).toBe(
      "Phones and laptops on Hall drop Wi-Fi for about 20 seconds, then reconnect.",
    );
  });
  it("joins names, dedupes and adds 'each'", () => {
    const n = radioRestartOutcome(["A", " B ", "A", "C"], 30).notice;
    expect(n).toContain("A, B and C");
    expect(n).toContain("about 30 seconds each,");
  });
  it("falls back when there are no names", () => {
    expect(radioRestartOutcome([" "]).notice).toContain("the access points in this change");
  });
});

describe("roamingOutcome", () => {
  it("handles singular, plural and unknown counts", () => {
    expect(roamingOutcome("Home", 1).notice).toContain("while the access point restart");
    expect(roamingOutcome("Home", 3).notice).toContain("while 3 access points restart");
    expect(roamingOutcome("Home", 0).notice).toContain("while the access points restart");
  });
  it("defaults a blank network name", () => {
    expect(roamingOutcome("  ", 2).notice).toContain("on this network");
  });
});
