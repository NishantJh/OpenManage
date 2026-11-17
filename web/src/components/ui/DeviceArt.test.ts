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
});
