import { describe, expect, it } from "vitest";
import { artKind } from "./DeviceArt";

describe("artKind", () => {
  it("picks by role", () => {
    expect(artKind("router")).toBe("router");
    expect(artKind("switch")).toBe("switch");
    expect(artKind(undefined, "Horaco switch")).toBe("switch");
    expect(artKind("ap", "Archer AX23")).toBe("ap-desk");
    expect(artKind("ap", "TP-Link EAP610")).toBe("ap-disc");
    expect(artKind(undefined, "")).toBe("unknown");
  });

  it("keeps desk boxes off the ceiling disc", () => {
    for (const m of [
      "JioRouter AX6000",
      "Jio AX6000 JIDU6801",
      "Netgear RAX120",
      "",
      "AX6000 u6000",
    ]) {
      expect(artKind("ap", m)).toBe("ap-desk");
    }
    expect(artKind("access_point", "JioRouter AX6000")).toBe("ap-desk");
  });

  it("picks the disc only for clear ceiling models", () => {
    for (const m of [
      "EAP245",
      "TP-Link EAP610 v2",
      "UniFi U6-Lite",
      "U6 Pro",
      "UniFi nanoHD",
      "UAP-AC-Pro",
      "Ceiling AP",
      "Wi-Fi disc",
    ]) {
      expect(artKind("ap", m)).toBe("ap-disc");
    }
  });
});
