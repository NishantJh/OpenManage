import { describe, expect, it } from "vitest";
import { sweepLabel } from "./IpamApOnlyTools";

describe("sweepLabel", () => {
  it("shows the imported name and masked MAC", () => {
    expect(sweepLabel({ ip: "192.168.2.182", name: "iPhone", mac_hint: "66:70:ba:••:••:••" })).toBe(
      "192.168.2.182 (iPhone, 66:70:ba:••:••:••)",
    );
  });

  it("falls back to the MAC or the address", () => {
    expect(sweepLabel({ ip: "192.168.2.10", mac_hint: "aa:bb:cc:••:••:••" })).toBe(
      "192.168.2.10 (aa:bb:cc:••:••:••)",
    );
    expect(sweepLabel({ ip: "192.168.2.11" })).toBe("192.168.2.11");
  });
});
