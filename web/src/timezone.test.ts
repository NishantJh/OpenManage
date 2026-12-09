import { describe, expect, it } from "vitest";
import { normalizeTimezone, zoneForValue, zoneIdForInput } from "./timezone";

describe("normalizeTimezone", () => {
  it("rejects empty input", () => {
    expect(normalizeTimezone("  ").error).toBeTruthy();
  });
  it("maps a city zone to POSIX, ignoring case", () => {
    expect(normalizeTimezone("asia/kolkata")).toEqual({ value: "IST-5:30" });
  });
  it("flags an unknown city zone", () => {
    expect(normalizeTimezone("Mars/Base").error).toBeTruthy();
  });
  it("flips the sign of a UTC offset", () => {
    expect(normalizeTimezone("UTC+5:30")).toEqual({ value: "UTC-5:30" });
    expect(normalizeTimezone("-08:00")).toEqual({ value: "UTC+8:00" });
    expect(normalizeTimezone("GMT+2")).toEqual({ value: "UTC-2:00" });
  });
  it("passes a POSIX string through and rejects junk", () => {
    expect(normalizeTimezone("CET-1CEST,M3.5.0,M10.5.0")).toEqual({
      value: "CET-1CEST,M3.5.0,M10.5.0",
    });
    expect(normalizeTimezone("CET-1CEST,M3.5.0,M10.5.0/3")).toEqual({
      value: "CET-1CEST,M3.5.0,M10.5.0/3",
    });
    expect(normalizeTimezone("AEST-10AEDT,M10.1.0,M4.1.0/3").error).toBeUndefined();
    expect(normalizeTimezone("bad zone!").error).toBeTruthy();
  });
});

describe("zoneForValue", () => {
  it("finds a zone by POSIX value", () => {
    expect(zoneForValue(" IST-5:30 ")?.id).toBe("Asia/Kolkata");
    expect(zoneForValue("nope")).toBeNull();
  });
});

describe("zoneIdForInput", () => {
  it("names the city only for a common city zone", () => {
    expect(zoneIdForInput("asia/kolkata")).toBe("Asia/Kolkata");
    expect(zoneIdForInput("IST-5:30")).toBe("");
  });
});
