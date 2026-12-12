import { describe, expect, it } from "vitest";
import type { ConnectionLink, NetworkDevice, NetworkSwitch } from "../../types";
import { buildPortInfo, portInfoFor } from "./portLinks";

const dev = (ports: Partial<NetworkDevice["ports"][number]>[]) =>
  ({
    device_id: "r1",
    device_name: "Router",
    ports: ports.map((p) => ({ kind: "ethernet", present: true, up: false, ...p })),
  }) as unknown as NetworkDevice;
const link = (o: Partial<ConnectionLink>) =>
  ({
    child_kind: "switch",
    child_id: "s1",
    child_port: "",
    parent_kind: "device",
    parent_id: "r1",
    parent_port: "lan1",
    medium: "cable",
    state: "confirmed",
    ...o,
  }) as ConnectionLink;
const sw = [{ id: "s1", name: "Hall switch" }] as NetworkSwitch[];

describe("buildPortInfo", () => {
  it("reads link state per port", () => {
    const m = buildPortInfo(
      "r1",
      [dev([{ name: "lan1", up: true, speed_mbps: 1000 }, { name: "lan2" }])],
      [],
      [],
    );
    expect(portInfoFor(m, "LAN1")).toEqual({ up: true, speedMbps: 1000, behind: [] });
    expect(portInfoFor(m, "lan2")?.up).toBe(false);
  });
  it("names a switch saved behind the port", () => {
    const m = buildPortInfo("r1", [dev([{ name: "lan1", up: true }])], [link({})], sw);
    expect(portInfoFor(m, "lan1")?.behind).toEqual(["Hall switch"]);
  });
  it("ignores clients and other devices' links", () => {
    const m = buildPortInfo(
      "r1",
      [dev([{ name: "lan1" }])],
      [link({ child_kind: "client" }), link({ parent_id: "other" })],
      sw,
    );
    expect(portInfoFor(m, "lan1")?.behind).toEqual([]);
  });
  it("is empty for an unknown device", () => {
    expect(buildPortInfo("zz", [dev([{ name: "lan1" }])], [], []).size).toBe(0);
  });
});
