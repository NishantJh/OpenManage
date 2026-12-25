import { describe, expect, it } from "vitest";
import {
  actorLabel,
  firmwareCardStatus,
  installStatusLabel,
  normalizeDensity,
  normalizeMotion,
  normalizeTheme,
  roleLabel,
  rolloutStatusLabel,
  upgradeStatusLabel,
  wifiLabel,
} from "./labels";

describe("wifiLabel", () => {
  it("turns the separator into parentheses", () => {
    expect(wifiLabel("HomeWiFi · 5 GHz")).toBe("HomeWiFi (5 GHz)");
  });
  it("leaves a label without a separator unchanged", () => {
    expect(wifiLabel("HomeWiFi")).toBe("HomeWiFi");
  });
  it("splits on the last separator so an SSID may contain one", () => {
    expect(wifiLabel("Café · guest · 2.4 GHz")).toBe("Café · guest (2.4 GHz)");
  });
  it("leaves an empty string unchanged", () => {
    expect(wifiLabel("")).toBe("");
  });
  it("a separator at the very end yields an empty band (today's result)", () => {
    expect(wifiLabel("x · ")).toBe("x ()");
  });
});

describe("roleLabel", () => {
  it("maps every role to plain English", () => {
    expect(roleLabel("admin")).toBe("Administrator");
    expect(roleLabel("operator")).toBe("Operator");
    expect(roleLabel("readonly")).toBe("Read-only");
  });
  it("falls back safely for unexpected strings", () => {
    expect(roleLabel("")).toBe("Read-only");
    expect(roleLabel("custom")).toBe("custom");
  });
});

describe("appearance normalizers", () => {
  it("defaults safely on unknown values", () => {
    expect(normalizeTheme(null)).toBe("light");
    expect(normalizeTheme("dark")).toBe("dark");
    expect(normalizeDensity("compact")).toBe("compact");
    expect(normalizeDensity("weird")).toBe("comfortable");
    expect(normalizeMotion("reduce")).toBe("reduce");
    expect(normalizeMotion("anything")).toBe("standard");
  });
});

describe("updates and rollout labels", () => {
  it("classifies firmware cards cleanly", () => {
    expect(firmwareCardStatus("OpenWrt 25.12.6", true)).toEqual({
      label: "Update ready",
      tone: "warn",
    });
    expect(firmwareCardStatus("", false)).toEqual({ label: "Not checked", tone: "mute" });
    expect(firmwareCardStatus("OpenWrt 25.12-SNAPSHOT r32295", false).label).toBe("Snapshot");
    expect(firmwareCardStatus("OpenWrt 23.05.4", false)).toEqual({ label: "Old", tone: "warn" });
    expect(firmwareCardStatus("OpenWrt 24.10.0", false)).toEqual({ label: "Latest", tone: "ok" });
    // The build server is off: nothing was compared, so it must not claim "Latest".
    expect(firmwareCardStatus("OpenWrt 24.10.0", false, false)).toEqual({
      label: "Not checked",
      tone: "mute",
    });
  });
  it("translates rollout, upgrade, and install statuses into plain words", () => {
    expect(rolloutStatusLabel("awaiting_canary")).toBe("Waiting for first device");
    expect(rolloutStatusLabel("done_with_warnings")).toBe("Done, needs a look");
    expect(upgradeStatusLabel("verifying")).toBe("Checking device");
    expect(installStatusLabel("running", "verifying_result")).toBe("verifying result");
    expect(installStatusLabel("failed")).toBe("Failed");
  });
  it("formats actor labels without raw actor IDs", () => {
    expect(actorLabel("alice")).toBe("Saved by alice");
    expect(actorLabel("")).toBe("Saved automatically");
    expect(actorLabel(undefined)).toBe("Saved automatically");
  });
});
