import { describe, expect, it } from "vitest";
import type { ConnectionLink, NetworkDevice, NetworkSwitch } from "../../types";
import { buildPortInfo, portInfoFor, withIdlePorts } from "./portLinks";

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
    expect(portInfoFor(m, "LAN1")).toEqual({ up: true, speedMbps: 1000, behind: [], lan: true });
    expect(portInfoFor(m, "lan2")?.up).toBe(false);
  });
  it("names a switch saved behind the port", () => {
    const m = buildPortInfo("r1", [dev([{ name: "lan1", up: true }])], [link({})], sw);
    expect(portInfoFor(m, "lan1")?.behind).toEqual(["Switch · Hall switch"]);
  });
  it("resolves WAN port speed for WAN tiles", async () => {
    const { portInfoForRow } = await import("./PortGrid");
    const d = {
      ...dev([{ name: "lan1", up: true, speed_mbps: 1000 }]),
      wan_ports: [{ name: "wan", kind: "ethernet", present: true, up: true, speed_mbps: 100 }],
    } as unknown as NetworkDevice;
    const m = buildPortInfo("r1", [d], [], []);
    const pi = portInfoForRow({ name: "pppoe-wan", kind: "wan" } as never, m, "wan");
    expect(pi?.up).toBe(true);
    expect(pi?.speedMbps).toBe(100);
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

describe("withIdlePorts", () => {
  it("adds a no-traffic row for an Ethernet port the usage read lacks", () => {
    const info = buildPortInfo(
      "r1",
      [dev([{ name: "lan1", up: true }, { name: "lan2" }, { name: "cpu", kind: "conduit" }])],
      [],
      [],
    );
    const base = { name: "lan1", kind: "port", device_id: "r1", rx_bytes: 5, tx_bytes: 5 } as never;
    const out = withIdlePorts([base], info);
    expect(out.map((r) => r.name)).toEqual(["lan1", "lan2"]);
    expect(out[1].rx_bytes).toBe(0);
  });
  it("leaves rows alone when there are none", () => {
    expect(withIdlePorts([], new Map())).toEqual([]);
  });
});
