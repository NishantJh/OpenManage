import { describe, expect, it } from "vitest";
import type { NetworkDevice } from "./types";
import { buildInfra } from "./infraModel";
import { layoutFace, looseNodes, plugsOf } from "./infraFace";

const port = (name: string, up: boolean, speed?: number) => ({
  name,
  kind: "ethernet",
  present: true,
  up,
  speed_mbps: speed,
});
const router: NetworkDevice = {
  device_id: "r1",
  device_name: "R",
  address: "10.0.0.1",
  role: "router",
  status: "ready",
  switch: "dsa",
  uplink_kind: "auto",
  uplink_name: "",
  uplink_port: "",
  uplink_local_port: "",
  ports: [port("lan1", true, 1000), port("lan2", false)],
  wan_ports: [port("wan", true, 2500)],
  vpn_ifaces: [{ name: "wg0", kind: "wireguard", up: true }],
  vlans: [],
  networks: [{ name: "wan", proto: "dhcp", device: "wan", disabled: false }],
};
const ap: NetworkDevice = {
  ...router,
  device_id: "a1",
  device_name: "AP",
  role: "access_point",
  ports: [],
};
const model = buildInfra({
  devices: [router, ap],
  switches: [],
  links: [
    {
      child_kind: "device",
      child_id: "a1",
      child_port: "",
      parent_kind: "device",
      parent_id: "r1",
      parent_port: "lan1",
      medium: "cable",
      state: "confirmed",
      confidence: 100,
      source: "wiring",
    },
  ],
  usage: [],
  clients: [],
});
const opt = {
  collapsed: new Set<string>(),
  hiddenPorts: new Set<string>(),
  showWan: true,
  showVpn: true,
};

describe("faceplate layout", () => {
  it("orders plugs Internet, cabled ports, tunnels", () => {
    expect(plugsOf(model, opt).map((p) => p.name)).toEqual(["wan", "lan1", "lan2", "wg0"]);
    expect(plugsOf(model, { showVpn: false }).map((p) => p.name)).toEqual(["wan", "lan1", "lan2"]);
  });
  it("places a device behind its port, to the right of the faceplate", () => {
    const l = layoutFace(model, opt);
    const apNode = l.nodes.find((n) => n.node.title === "AP")!;
    expect(apNode.x).toBeGreaterThan(260 + 250);
    expect(l.edges.some((e) => e.id === "port:lan1>device:a1")).toBe(true);
    expect(l.wans.length).toBe(1);
    expect(l.height).toBeGreaterThan(l.faceH);
  });
  it("collapsing a port hides what is behind it", () => {
    const l = layoutFace(model, { ...opt, collapsed: new Set(["port:lan1"]) });
    expect(l.nodes.some((n) => n.node.title === "AP")).toBe(false);
  });
  it("hides the Internet pills on request", () => {
    expect(layoutFace(model, { ...opt, showWan: false }).wans).toEqual([]);
    expect(looseNodes(model)).toEqual([]);
  });
});

describe("faceplate layout with wrapped cards", () => {
  // Cards are as tall as their text; a tall one must not cover the card or link under it.
  it("keeps cards in one column apart", () => {
    const aps = ["a1", "a2", "a3"].map((id) => ({ ...ap, device_id: id, device_name: id }));
    const link = (child: string, parent: string, port: string) => ({
      child_kind: "device" as const,
      child_id: child,
      child_port: "",
      parent_kind: "device" as const,
      parent_id: parent,
      parent_port: port,
      medium: "cable" as const,
      state: "confirmed" as const,
      confidence: 100,
      source: "wiring" as const,
    });
    const tree = buildInfra({
      devices: [router, ...aps],
      switches: [],
      links: [link("a1", "r1", "lan1"), link("a2", "a1", ""), link("a3", "r1", "lan2")],
      usage: [],
      clients: [],
    });
    const heights = new Map([
      ["device:a1", 150],
      ["device:a2", 150],
      ["device:a3", 150],
    ]);
    const lay = layoutFace(tree, { ...opt, heights });
    expect(lay.nodes.length).toBe(3);
    for (const a of lay.nodes)
      for (const b of lay.nodes)
        if (a !== b && a.x === b.x && b.y > a.y) expect(b.y - a.y).toBeGreaterThanOrEqual(150);
    expect(lay.height).toBeGreaterThanOrEqual(Math.max(...lay.nodes.map((n) => n.y - 29 + 150)));
  });
});
