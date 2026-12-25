import { describe, expect, it } from "vitest";
import type { AttentionItem, Device } from "../../types";
import {
  chipCounts,
  filterByChip,
  firmwarePill,
  firmwareVersion,
  needsYouIds,
  newestFirmwareBranch,
  parseDevicesView,
  updateReadyIds,
} from "./deviceFilters";

function device(id: string, extra: Partial<Device> = {}): Device {
  return {
    id,
    name: id,
    address: "192.168.1." + id,
    model: "TP-Link Archer AX23",
    firmware: "OpenWrt 24.10.4",
    status: "online",
    last_seen_at: "",
    enrollable: false,
    config_drift: false,
    role: "access_point",
    dhcp_host: false,
    has_key: true,
    wifi_absent: false,
    ...extra,
  };
}

function attention(source: string, ids: (string | undefined)[]): AttentionItem {
  return {
    source,
    devices: ids.map((id) => ({ id, name: id ?? "" })),
  } as AttentionItem;
}

const fleet = [
  device("d1", { role: "router" }),
  device("d2", { status: "offline" }),
  device("d3", { config_drift: true }),
  device("d4", { status: "degraded" }),
];

describe("device chips", () => {
  it("counts All, Online, Needs you and Update ready over the whole fleet", () => {
    expect(chipCounts(fleet, new Set(["d2"]), needsYouIds(fleet, []))).toEqual({
      all: 4,
      online: 2,
      needs: 3,
      update: 1,
    });
  });

  it("counts a device once when it is both offline and changed", () => {
    const both = [device("d1", { status: "offline", config_drift: true })];
    expect(chipCounts(both, new Set(), needsYouIds(both, [])).needs).toBe(1);
  });

  it("filters each chip and keeps the fleet order", () => {
    const ready = new Set(["d1"]);
    const needs = needsYouIds(fleet, []);
    expect(filterByChip(fleet, "all", ready, needs).map((d) => d.id)).toEqual([
      "d1",
      "d2",
      "d3",
      "d4",
    ]);
    expect(filterByChip(fleet, "online", ready, needs).map((d) => d.id)).toEqual(["d1", "d3"]);
    expect(filterByChip(fleet, "needs", ready, needs).map((d) => d.id)).toEqual(["d2", "d3", "d4"]);
    expect(filterByChip(fleet, "update", ready, needs).map((d) => d.id)).toEqual(["d1"]);
  });

  it("adds the devices the attention feed names, but not setup hints", () => {
    const calm = [device("d1", {}), device("d2", {}), device("d3", {})];
    const ids = needsYouIds(calm, [
      attention("security", ["d2", "gone"]),
      attention("setup", ["d3"]),
    ]);
    expect([...ids]).toEqual(["d2"]);
  });

  it("reads update-ready devices from the attention firmware items only", () => {
    const ids = updateReadyIds([
      attention("firmware", ["d2", "d3", "d2"]),
      attention("devices", ["d4"]),
      attention("setup", []),
    ]);
    expect([...ids]).toEqual(["d2", "d3"]);
  });
});

describe("devices view default", () => {
  it("uses Cards on a phone and Table on a wide screen", () => {
    expect(parseDevicesView("", true)).toBe("cards");
    expect(parseDevicesView("", false)).toBe("table");
  });

  it("keeps an explicit ?view= on every width", () => {
    expect(parseDevicesView("?view=cards&stress", false)).toBe("cards");
    expect(parseDevicesView("view=table", true)).toBe("table");
  });

  it("ignores an unknown ?view= and falls back to the width", () => {
    expect(parseDevicesView("?view=gallery", true)).toBe("cards");
    expect(parseDevicesView("?view=gallery", false)).toBe("table");
  });
});

describe("firmware pill", () => {
  const newest = newestFirmwareBranch([
    device("a", { firmware: "OpenWrt 24.10.4" }),
    device("b", { firmware: "OpenWrt 23.05.5" }),
  ]);

  it("picks the newest release branch", () => {
    expect(newest).toEqual([24, 10]);
  });

  it("shows the bare version on a card", () => {
    expect(firmwareVersion("OpenWrt 24.10.4")).toBe("24.10.4");
    expect(firmwareVersion("24.10.4")).toBe("24.10.4");
  });

  it("shows Update ready first", () => {
    expect(firmwarePill(device("a", { firmware: "23.05.5" }), new Set(["a"]), newest)).toEqual({
      label: "Update ready",
      tone: "info",
    });
  });

  it("marks an older branch Old and the newest branch Latest", () => {
    expect(firmwarePill(device("a", { firmware: "OpenWrt 23.05.5" }), new Set(), newest)).toEqual({
      label: "Old",
      tone: "warn",
    });
    expect(firmwarePill(device("b", { firmware: "OpenWrt 24.10.2" }), new Set(), newest)).toEqual({
      label: "Latest",
      tone: "ok",
    });
  });

  it("says Not checked when the store has no firmware", () => {
    expect(firmwarePill(device("a", { firmware: "" }), new Set(), newest)).toEqual({
      label: "Not checked",
      tone: "mute",
    });
  });

  it("never says Latest when the release list was not read", () => {
    const d = device("a", { firmware: "OpenWrt 24.10.4" });
    expect(firmwarePill(d, new Set(), newest).label).toBe("Latest");
    expect(firmwarePill(d, new Set(), newest, false).label).toBe("Not checked");
    expect(firmwarePill(d, new Set(["a"]), newest, false).label).toBe("Update ready");
  });

  it("handles a fleet without any firmware", () => {
    expect(newestFirmwareBranch([device("a", { firmware: "" })])).toBeNull();
    expect(firmwarePill(device("a", { firmware: "" }), new Set(), null).label).toBe("Not checked");
  });
});
