import { describe, expect, it } from "vitest";
import type { ConnectionLink, NetworkDevice, UsageInterface } from "./types";
import { buildInfra, describeLinkEvent, formatSpeed, speedTier, wanIfaces } from "./infraModel";

const dev = (over: Partial<NetworkDevice> = {}): NetworkDevice => ({
  device_id: "r1",
  device_name: "OpenWrt",
  address: "192.168.1.1",
  role: "router",
  status: "ready",
  switch: "dsa",
  uplink_kind: "auto",
  uplink_name: "",
  uplink_port: "",
  uplink_local_port: "",
  ports: [],
  vlans: [],
  networks: [],
  ...over,
});
const port = (name: string, up: boolean, speed?: number) => ({
  name,
  kind: "ethernet",
  present: true,
  up,
  speed_mbps: speed,
});
const link = (over: Partial<ConnectionLink>): ConnectionLink => ({
  child_kind: "device",
  child_id: "a1",
  child_port: "lan1",
  parent_kind: "device",
  parent_id: "r1",
  parent_port: "lan2",
  medium: "cable",
  state: "confirmed",
  confidence: 100,
  source: "wiring",
  ...over,
});
const wifiTile = (device_id: string, label: string, n: number): UsageInterface => ({
  device_id,
  device_name: "x",
  name: "phy0-ap0",
  kind: "wifi",
  rx_bytes: 0,
  tx_bytes: 0,
  port_count: 0,
  uplink_kind: "auto",
  uplink_name: "",
  uplink_port: "",
  uplink_local_port: "",
  label,
  series: [],
  clients: Array.from({ length: n }, (_, i) => ({ name: "c" + i, mac_hint: "m" + i })),
});

describe("speed words", () => {
  it("formats and tiers speeds", () => {
    expect(formatSpeed(2500)).toBe("2.5 GbE");
    expect(formatSpeed(1000)).toBe("1 GbE");
    expect(formatSpeed(10000)).toBe("10 GbE");
    expect(formatSpeed(100)).toBe("100 Mbit/s");
    expect(formatSpeed(0)).toBe("");
    expect(speedTier(false, 1000)).toBe("off");
    expect(speedTier(true, 100)).toBe("slow");
    expect(speedTier(true, 1000)).toBe("gig");
    expect(speedTier(true, 2500)).toBe("fast");
  });
});

describe("wan detection", () => {
  it("finds every WAN and skips the IPv6 twin and LAN", () => {
    const w = wanIfaces([
      { name: "lan", proto: "static", device: "br-lan", disabled: false },
      { name: "wan", proto: "pppoe", device: "wan", disabled: false },
      { name: "wan6", proto: "dhcpv6", device: "wan", disabled: false },
      { name: "wan2", proto: "dhcp", device: "lan4", disabled: false },
    ]);
    expect(w.map((n) => n.name)).toEqual(["wan", "wan2"]);
  });
});

describe("buildInfra", () => {
  const router = dev({
    ports: [
      port("lan1", true, 2500),
      port("lan2", true, 100),
      port("lan3", false),
      port("lan4", false),
    ],
    networks: [
      { name: "wan", proto: "dhcp", device: "wan", disabled: false },
      { name: "wan2", proto: "dhcp", device: "lan4", disabled: false },
      { name: "wg0", proto: "wireguard", disabled: false },
    ],
  });
  const ap = dev({
    device_id: "a1",
    device_name: "Hall AP",
    role: "access_point",
    address: "192.168.1.5",
    ports: [port("lan1", true, 1000)],
  });
  const m = buildInfra({
    devices: [router, ap],
    switches: [],
    links: [link({})],
    usage: [wifiTile("r1", "Home · 5 GHz", 3), wifiTile("r1", "Home · 2.4 GHz", 1)],
    clients: [],
  });

  it("makes branches for ports, radios and tunnels", () => {
    const titles = m.root.children.map((c) => c.title);
    expect(titles).toEqual(expect.arrayContaining(["lan1", "lan2", "2.4 GHz", "5 GHz", "wg0"]));
    expect(m.hasVpn).toBe(true);
    expect(m.hasSsid).toBe(true);
  });
  it("hangs a device under the port its link names and warns on a slow cable", () => {
    const lan2 = m.root.children.find((c) => c.id === "port:lan2")!;
    expect(lan2.children.map((c) => c.title)).toEqual(["Hall AP"]);
    expect(lan2.children[0].warn).toBe("device can do 1 GbE");
    expect(lan2.lines).toContain("1 device");
  });
  it("lists two WANs; the one on a down port is not connected", () => {
    expect(m.wans.map((w) => w.connected)).toEqual([true, false]);
    expect(m.tiles.filter((t) => t.wan).length).toBeGreaterThan(0);
  });
  it("works with no router (AP-only)", () => {
    const only = buildInfra({
      devices: [ap],
      switches: [],
      links: [link({ parent_kind: "internet", parent_id: "" })],
      usage: [],
      clients: [],
      foreignName: "Your router",
    });
    expect(only.root.title).toBe("Your router");
    expect(only.root.children.map((c) => c.title)).toEqual(["Hall AP"]);
  });
});

describe("describeLinkEvent", () => {
  it("words down, up and speed change", () => {
    const e = { device_id: "r1", device_name: "R", at: "", prev_up: true, up: true };
    expect(describeLinkEvent({ ...e, port: "lan1", up: false })).toBe("lan1 down");
    expect(describeLinkEvent({ ...e, port: "lan2", prev_up: false, speed_mbps: 100 })).toBe(
      "lan2 up 100 Mbit/s",
    );
    expect(describeLinkEvent({ ...e, port: "lan3", speed_mbps: 1000 })).toBe("lan3 now 1 GbE");
  });
});

describe("wan ports and tunnels from the store", () => {
  it("uses wan_ports for WAN speed and adds Tailscale", () => {
    const r = dev({
      ports: [port("lan1", true, 1000)],
      wan_ports: [port("wan", true, 2500)],
      vpn_ifaces: [
        { name: "tailscale0", kind: "tailscale", up: true },
        { name: "wg0", kind: "wireguard", up: false },
      ],
      networks: [
        { name: "wan", proto: "dhcp", device: "wan", disabled: false },
        { name: "wg0", proto: "wireguard", disabled: false },
      ],
    });
    const m = buildInfra({ devices: [r], switches: [], links: [], usage: [], clients: [] });
    expect(m.wans[0].label).toBe("wan · DHCP · 2.5 GbE");
    expect(m.tiles.find((t) => t.wan)?.speed).toBe("2.5 GbE");
    expect(m.root.children.filter((c) => c.kind === "vpn").map((c) => c.title)).toEqual([
      "wg0",
      "Tailscale",
    ]);
  });
});

describe("channel label", () => {
  it("attaches the stored channel to the radio of the same band", () => {
    const r = dev({});
    const m = buildInfra({
      devices: [r],
      switches: [],
      links: [],
      usage: [wifiTile("r1", "Home · 5 GHz", 2), wifiTile("r1", "Home · 2.4 GHz", 1)],
      clients: [],
      channels: {
        r1: [
          { band: "5 GHz", channel: "36" },
          { band: "2.4 GHz", channel: "Auto" },
        ],
      },
    });
    const radios = m.root.children.filter((c) => c.kind === "radio");
    expect(radios.map((c) => c.channel)).toEqual(["Auto", "36"]);
    expect(m.hasChannel).toBe(true);
  });
});

describe("radios and loose links", () => {
  it("shows a stored radio that has no client yet", () => {
    const m = buildInfra({
      devices: [dev({ ports: [port("lan1", true, 1000)] })],
      switches: [],
      links: [],
      usage: [],
      clients: [],
      channels: {
        r1: [
          { band: "5 GHz", channel: "36" },
          { band: "2.4 GHz", channel: "Auto" },
        ],
      },
    });
    const radios = m.root.children.filter((n) => n.kind === "radio");
    expect(radios.map((r) => r.title)).toEqual(["2.4 GHz", "5 GHz"]);
    expect(radios[1].channel).toBe("36");
    expect(m.hasChannel).toBe(true);
  });
  it("keeps a wired device with no known port on the router", () => {
    const m = buildInfra({
      devices: [
        dev({ ports: [port("lan1", true, 1000)] }),
        dev({ device_id: "a1", role: "access_point", device_name: "AP" }),
      ],
      switches: [],
      links: [link({ parent_port: "" })],
      usage: [],
      clients: [],
    });
    expect(m.root.children.map((n) => n.id)).toContain("device:a1");
  });
});
