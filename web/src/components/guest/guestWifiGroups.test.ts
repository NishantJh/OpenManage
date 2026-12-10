import { describe, expect, it } from "vitest";
import { devicesByRadio } from "./guestWifiGroups";
import type { GuestWifiGroupDevice } from "../../types";

const device = (id: string, name: string, section: string): GuestWifiGroupDevice => ({
  device_id: id,
  device_name: name,
  section,
  qr_supported: true,
});

describe("devicesByRadio", () => {
  it("counts devices, not radios, and lists the radios under each device", () => {
    const grouped = devicesByRadio([
      device("r1", "Lab router", "wifi-iface-1"),
      device("r1", "Lab router", "wifi-iface-2"),
      device("ap1", "Attic AP", "wifi-iface-3"),
    ]);
    expect(grouped.size).toBe(2);
    expect(grouped.get("r1")).toEqual({ name: "Lab router", radios: 2 });
    expect(grouped.get("ap1")).toEqual({ name: "Attic AP", radios: 1 });
  });

  it("keeps one device with one radio", () => {
    const grouped = devicesByRadio([device("r1", "Lab router", "wifi-iface-1")]);
    expect(grouped.size).toBe(1);
    expect(grouped.get("r1")).toEqual({ name: "Lab router", radios: 1 });
  });
});
