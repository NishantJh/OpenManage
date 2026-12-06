import { describe, expect, it } from "vitest";
import { sweepLabel, sweepMaker } from "./IpamApOnlyTools";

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

describe("sweepMaker", () => {
  it("names the maker, or says why there is none", () => {
    expect(sweepMaker({ ip: "192.168.1.6", vendor: "Apple" })).toBe("Apple");
    expect(sweepMaker({ ip: "192.168.1.12", private: true })).toBe("Private Wi-Fi address");
    expect(sweepMaker({ ip: "192.168.1.149" })).toBe("Unknown");
  });
});

import { fullMacAt, macText } from "./ipamMac";
import type { IpamAddress } from "../types";

describe("admin full MAC", () => {
  it("prefers full MACs and finds the one behind a hint", () => {
    expect(macText(["aa:bb:cc:00:00:01"], ["aa:bb:cc:••:••:••"])).toBe("aa:bb:cc:00:00:01");
    expect(macText(undefined, ["aa:bb:cc:••:••:••"])).toBe("aa:bb:cc:••:••:••");
    const rows = [{ ip: "192.168.1.5", macs: ["aa:bb:cc:00:00:01"] }] as IpamAddress[];
    expect(fullMacAt(rows, "192.168.1.5", "aa:bb:cc:••:••:••")).toBe("aa:bb:cc:00:00:01");
    expect(fullMacAt(rows, "192.168.1.9", "aa:bb:cc:••:••:••")).toBe("aa:bb:cc:••:••:••");
  });
});
