import { describe, expect, it } from "vitest";
import type { DeviceChange } from "../types";
import { groupRows, plainSummary } from "./ChangesCard";

function change(overrides: Partial<DeviceChange>): DeviceChange {
  return {
    id: 1,
    device_id: "d1",
    device_name: "Router",
    summary: "",
    source: "poll",
    outside: false,
    reviewed: true,
    at: "2026-12-06T10:00:00Z",
    ...overrides,
  };
}

describe("ChangesCard", () => {
  it("hides a UCI path from Simple mode", () => {
    expect(
      plainSummary("Setting upload changed for setting sqm.queue.eth1 on Router (value not shown)"),
    ).toBe("Smart queue settings changed");
    expect(
      plainSummary("Setting password changed for Wi-Fi network Home on Router (value not shown)"),
    ).toBe("A setting changed");
    expect(plainSummary("Channel 36 → 44 on Router 5 GHz radio")).toBe(
      "Channel 36 → 44 on Router 5 GHz radio",
    );
  });

  it("groups the per-key copies of one SQM change in Simple mode", () => {
    const rows = [
      change({
        id: 1,
        summary: "Setting upload changed for setting sqm.queue.eth1 on Router (value not shown)",
      }),
      change({
        id: 2,
        summary: "Setting download changed for setting sqm.queue.eth1 on Router (value not shown)",
      }),
      change({ id: 3, summary: "Channel 36 → 44 on Router 5 GHz radio" }),
    ];
    expect(groupRows(rows, true).map((c) => c.id)).toEqual([1, 3]);
    expect(groupRows(rows, false).map((c) => c.id)).toEqual([1, 2, 3]);
  });
});
