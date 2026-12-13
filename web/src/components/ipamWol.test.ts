import { describe, expect, it } from "vitest";
import type { IpamAddress } from "../types";
import { isOfflineWakeable } from "./ipamWol";

function row(overrides: Partial<IpamAddress> = {}): IpamAddress {
  return {
    ip: "192.168.1.50",
    hostname: "workstation",
    mac_hint: "aa:bb:…:ff",
    sources: ["reservation"],
    seen_on: [],
    last_seen: null,
    subnet: "192.168.1.0/24",
    in_pool: false,
    fixed_ip: false,
    ...overrides,
  };
}

describe("isOfflineWakeable", () => {
  const now = Date.parse("2026-12-13T12:00:00Z");

  it("returns true for offline reserved or leased rows with a MAC", () => {
    expect(isOfflineWakeable(row({ last_seen: null }), now)).toBe(true);
    expect(
      isOfflineWakeable(row({ sources: ["lease"], last_seen: "2026-12-13T11:30:00Z" }), now),
    ).toBe(true);
  });

  it("returns false for recently online rows or rows without lease/reservation MAC", () => {
    expect(isOfflineWakeable(row({ last_seen: "2026-12-13T11:55:00Z" }), now)).toBe(false);
    expect(isOfflineWakeable(row({ sources: ["arp"], last_seen: null }), now)).toBe(false);
    expect(isOfflineWakeable(row({ mac_hint: "", macs: [] }), now)).toBe(false);
  });
});
