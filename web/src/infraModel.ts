import type {
  ConnectionLink,
  LinkEvent,
  NetworkDevice,
  NetworkIface,
  NetworkPort,
  NetworkSwitch,
  UsageInterface,
  WifiClient,
} from "./types";
import { connectionLook, type LinkLook } from "./topologyGraph";

// Pure model and layout for the Infrastructure view of Topology (plan.md section Topology).
// It reads only what the store already serves: ports, networks, saved links, usage tiles and
// Wi-Fi clients. Nothing here knows a port name, a WAN count or a switch type in advance.

export type InfraKind = "router" | "ap" | "switch" | "port" | "radio" | "vpn" | "unknown";
export type SpeedTier = "off" | "slow" | "gig" | "fast";

export type InfraNode = {
  id: string;
  kind: InfraKind;
  title: string;
  lines: string[];
  warn?: string;
  // Device row to open when the node is clicked.
  deviceId?: string;
  tier?: SpeedTier;
  // Wi-Fi names on a radio, shown when the SSID label is on.
  ssid?: string;
  // Stored channel of a radio, shown when the Channel label is on.
  channel?: string;
  look?: LinkLook;
  children: InfraNode[];
  search: string;
};

export type InfraWan = {
  id: string;
  title: string;
  label: string;
  connected: boolean;
};

export type InfraPortTile = {
  id: string;
  name: string;
  tier: SpeedTier;
  speed: string;
  wan: boolean;
};

export type InfraModel = {
  wans: InfraWan[];
  root: InfraNode;
  tiles: InfraPortTile[];
  online: number;
  hasVpn: boolean;
  hasSsid: boolean;
  hasChannel: boolean;
};

export type InfraInput = {
  devices: NetworkDevice[];
  switches: NetworkSwitch[];
  links: ConnectionLink[];
  usage: UsageInterface[];
  clients: WifiClient[];
  // Stored radio channels per device id: band label ("5 GHz") and channel ("36" or "Auto").
  channels?: Record<string, { band: string; channel: string }[]>;
  // Name for the root when no device has the router role (AP-only networks).
  foreignName?: string;
};

export function formatSpeed(mbps: number | undefined) {
  if (!mbps || mbps <= 0) return "";
  if (mbps >= 1000) {
    const g = mbps / 1000;
    return `${Number.isInteger(g) ? g : g.toFixed(1).replace(/\.0$/, "")} GbE`;
  }
  return `${mbps} Mbit/s`;
}

export function speedTier(up: boolean, mbps: number | undefined): SpeedTier {
  if (!up) return "off";
  if (!mbps || mbps < 1000) return "slow";
  return mbps === 1000 ? "gig" : "fast";
}

const wanProtos = new Set(["pppoe", "ppp", "wwan", "qmi", "mbim", "ncm", "3g", "hnet"]);

// A WAN interface is one with an Internet-style protocol, or one that OpenWrt names wan*. The
// IPv6 twin (wan6, same device) is not a second Internet link.
export function wanIfaces(nets: NetworkIface[]) {
  const wan = nets.filter((n) => {
    const name = n.name.toLowerCase();
    if (n.proto === "none" || name === "loopback") return false;
    return wanProtos.has(n.proto) || /^wan\d*$/.test(name) || /^wwan\d*$/.test(name);
  });
  const devices = new Set<string>();
  return wan.filter((n) => {
    const key = n.device || n.name;
    if (devices.has(key)) return false;
    devices.add(key);
    return true;
  });
}

export function bandOf(text: string) {
  const m = /(\d(?:\.\d)?)\s*GHz/i.exec(text);
  return m ? `${m[1]} GHz` : "";
}

const samePort = (a: string, b: string) =>
  !!a && !!b && a.trim().toLowerCase() === b.trim().toLowerCase();

function maxSpeed(ports: NetworkPort[]) {
  return ports.reduce((m, p) => (p.up && p.speed_mbps && p.speed_mbps > m ? p.speed_mbps : m), 0);
}

type Radio = { band: string; ssids: string[]; clients: number; ifaces: number };

// Radios of one device. Usage tiles are the primary source (one tile per radio interface with
// its connected clients). When usage is off, connected Wi-Fi clients still reveal the band.
function radiosOf(deviceId: string, usage: UsageInterface[], clients: WifiClient[]): Radio[] {
  const byBand = new Map<string, Radio>();
  const add = (band: string, ssid: string, n: number) => {
    const key = band || "Wi-Fi";
    const r = byBand.get(key) ?? { band: key, ssids: [], clients: 0, ifaces: 0 };
    r.clients += n;
    r.ifaces += 1;
    if (ssid && !r.ssids.includes(ssid)) r.ssids.push(ssid);
    byBand.set(key, r);
  };
  const tiles = usage.filter((u) => u.device_id === deviceId && u.kind === "wifi");
  if (tiles.length) {
    for (const t of tiles) {
      const label = t.label || t.name;
      add(
        bandOf(label),
        label.split("·")[0].trim() === label ? "" : label.split("·")[0].trim(),
        t.clients.length,
      );
    }
  } else {
    const seen = new Map<string, WifiClient[]>();
    for (const c of clients) {
      if (c.device_id !== deviceId || !c.connected || c.hidden) continue;
      const key = c.interface_label || c.interface || "Wi-Fi";
      seen.set(key, [...(seen.get(key) ?? []), c]);
    }
    for (const [label, list] of seen) {
      const parts = label.split("·").map((s) => s.trim());
      add(bandOf(label), parts.length > 1 ? parts[0] : "", list.length);
    }
  }
  return [...byBand.values()].sort((a, b) => parseFloat(a.band) - parseFloat(b.band));
}

const plural = (n: number, one: string, many = one + "s") => `${n} ${n === 1 ? one : many}`;

function radioNode(deviceId: string, r: Radio, key: string, channel?: string): InfraNode {
  return {
    id: `${key}:radio:${r.band}`,
    kind: "radio",
    title: r.band,
    lines: [plural(r.clients, "device")],
    children: [],
    deviceId,
    ssid: r.ssids.join(", "),
    channel,
    search: `${r.band} ${r.ssids.join(" ")} wi-fi`.toLowerCase(),
  };
}

// buildInfra turns the store reads into one tree rooted at the router (or the unmanaged router
// of an AP-only network). Branches are the router's ports, radios and VPN tunnels; a device or
// switch hangs under the port its saved link names.
export function buildInfra(input: InfraInput): InfraModel {
  const { devices, switches, links, usage, clients } = input;
  const router = devices.find((d) => d.role === "router");
  const deviceByID = new Map(devices.map((d) => [d.device_id, d]));
  const switchByID = new Map(switches.map((s) => [s.id, s]));

  const wanList = router ? wanIfaces(router.networks) : [];
  const wanPorts = router?.wan_ports ?? [];
  const wanDevices = new Set(wanList.map((n) => n.device ?? ""));
  const isWanPort = (p: NetworkPort) =>
    wanDevices.has(p.name) || wanList.some((n) => samePort(n.name, p.name));

  // Saved links grouped by parent node so each node can find its children.
  const kids = new Map<string, ConnectionLink[]>();
  for (const l of links) {
    if (l.child_kind === "client") continue;
    const parentKey = l.parent_kind === "internet" ? "internet" : `${l.parent_kind}:${l.parent_id}`;
    kids.set(parentKey, [...(kids.get(parentKey) ?? []), l]);
  }

  const visited = new Set<string>();
  const warnFor = (portSpeed: number | undefined, child: NetworkDevice | undefined) => {
    if (!portSpeed || !child) return undefined;
    const cap = maxSpeed(child.ports);
    return cap > portSpeed ? `device can do ${formatSpeed(cap)}` : undefined;
  };

  function wifiBranches(d: NetworkDevice, key: string) {
    const stored = input.channels?.[d.device_id] ?? [];
    return radiosOf(d.device_id, usage, clients).map((r) =>
      radioNode(d.device_id, r, key, stored.find((c) => c.band === r.band)?.channel),
    );
  }

  function childNodes(parentKey: string, portName: string | null, portSpeed: number | undefined) {
    const out: InfraNode[] = [];
    for (const l of kids.get(parentKey) ?? []) {
      if (portName !== null && !samePort(l.parent_port, portName)) continue;
      const node = nodeForLink(l, portSpeed);
      if (node) out.push(node);
    }
    return out;
  }

  function nodeForLink(l: ConnectionLink, portSpeed: number | undefined): InfraNode | null {
    const look = connectionLook(l);
    if (l.child_kind === "switch") {
      const s = switchByID.get(l.child_id);
      if (!s) return null;
      const key = `switch:${s.id}`;
      if (visited.has(key)) return null;
      visited.add(key);
      const sub = childNodes(key, null, undefined);
      const count = countDevices(sub);
      return {
        id: key,
        kind: "switch",
        title: s.name,
        lines: [plural(count, "device")],
        look,
        children: sub,
        search: `${s.name} switch ${s.address}`.toLowerCase(),
      };
    }
    const d = deviceByID.get(l.child_id);
    if (!d || (router && d.device_id === router.device_id)) return null;
    const key = `device:${d.device_id}`;
    if (visited.has(key)) return null;
    visited.add(key);
    const radios = wifiBranches(d, key);
    const below = childNodes(key, null, undefined);
    return {
      id: key,
      kind: d.role === "router" ? "router" : "ap",
      title: d.device_name,
      lines: [
        d.address,
        plural(
          radios.reduce((n, r) => n + clientCount(r), 0),
          "client",
        ),
      ].filter(Boolean),
      warn: warnFor(portSpeed, d),
      deviceId: d.device_id,
      look,
      children: [...below, ...radios],
      search: `${d.device_name} ${d.address}`.toLowerCase(),
    };
  }

  const clientCount = (n: InfraNode) => parseInt(n.lines[0], 10) || 0;
  const countDevices = (nodes: InfraNode[]): number =>
    nodes.reduce(
      (n, c) => n + (c.kind === "ap" || c.kind === "router" ? 1 : 0) + countDevices(c.children),
      0,
    );

  const routerKey = router ? `device:${router.device_id}` : "internet";
  if (router) visited.add(routerKey);

  const branches: InfraNode[] = [];
  const tiles: InfraPortTile[] = [];
  const usagePorts = new Map(
    usage
      .filter((u) => router && u.device_id === router.device_id && u.kind === "port")
      .map((u) => [u.name, u]),
  );

  if (router) {
    for (const p of router.ports) {
      if (p.kind === "wifi" || p.kind === "wireless") continue;
      const wan = isWanPort(p);
      const speed = formatSpeed(p.up ? p.speed_mbps : 0);
      const tier = speedTier(p.up, p.speed_mbps);
      tiles.push({
        id: `port:${p.name}`,
        name: (p.label || p.name) + (wan ? " (WAN)" : ""),
        tier,
        speed: speed || (p.up ? "up" : "off"),
        wan,
      });
      if (wan) continue;
      const attached = childNodes(routerKey, p.name, p.speed_mbps);
      const wired = usagePorts.get(p.name)?.clients.length ?? 0;
      const total = wired + countDevices(attached);
      const lines = [p.up ? speed || "link up" : "no cable", plural(total, "device")];
      branches.push({
        id: `port:${p.name}`,
        kind: "port",
        title: p.label || p.name,
        lines: p.up ? lines : [lines[0]],
        tier,
        children: attached,
        search: `${p.name} ${p.label ?? ""} port ${speed}`.toLowerCase(),
      });
    }
    // WAN ports are not bridge members: the store lists them apart (wan_ports) with their link
    // state and speed. A WAN interface whose port is still unknown gets a tile so the grid
    // matches the wiring.
    for (const p of router.wan_ports ?? []) {
      if (tiles.some((t) => samePort(t.id.replace("port:", ""), p.name))) continue;
      tiles.push({
        id: `port:${p.name}`,
        name: (p.label || p.name) + " (WAN)",
        tier: speedTier(p.up, p.speed_mbps),
        speed: formatSpeed(p.up ? p.speed_mbps : 0) || (p.up ? "up" : "off"),
        wan: true,
      });
    }
    for (const w of wanList) {
      if (tiles.some((t) => t.wan && samePort(t.id.replace("port:", ""), w.device ?? w.name)))
        continue;
      if (!wanPorts.some((p) => samePort(p.name, w.device ?? "")))
        tiles.push({
          id: `wan:${w.name}`,
          name: (w.device || w.name) + " (WAN)",
          tier: "slow",
          speed: "",
          wan: true,
        });
    }
    for (const r of wifiBranches(router, routerKey)) branches.push(r);
  }
  // Links that name no port of the router hang straight off it, so nothing saved is dropped.
  for (const n of childNodes(routerKey, null, undefined)) branches.push(n);
  if (!router) {
    for (const n of childNodes("internet", null, undefined)) branches.push(n);
  }

  let hasVpn = false;
  if (router) {
    const kindWord = {
      wireguard: "WireGuard",
      tailscale: "Tailscale",
      openvpn: "OpenVPN",
      zerotier: "ZeroTier",
    };
    const seenVpn = new Set<string>();
    const addVpn = (name: string, kind: keyof typeof kindWord) => {
      if (seenVpn.has(name)) return;
      seenVpn.add(name);
      hasVpn = true;
      branches.push({
        id: `vpn:${name}`,
        kind: "vpn",
        title: kind === "tailscale" ? "Tailscale" : name,
        lines: [kindWord[kind]],
        children: [],
        search: `${name} ${kindWord[kind]} vpn`.toLowerCase(),
      });
    };
    for (const n of router.networks)
      if (n.proto === "wireguard" && !n.disabled) addVpn(n.name, "wireguard");
    for (const v of router.vpn_ifaces ?? []) addVpn(v.name, v.kind);
  }

  const wans: InfraWan[] = router
    ? wanList.map((w) => {
        const port = [...router.ports, ...wanPorts].find((p) => samePort(p.name, w.device ?? ""));
        const up = port ? port.up : !w.disabled;
        const speed = port ? formatSpeed(port.speed_mbps) : "";
        return {
          id: `wan:${w.name}`,
          title: "Internet",
          label: [w.device || w.name, w.proto ? w.proto.toUpperCase() : "", speed]
            .filter(Boolean)
            .join(" · "),
          connected: up && !w.disabled,
        };
      })
    : [];

  const online =
    clients.filter((c) => c.connected && !c.hidden).length +
    [...usagePorts.values()].reduce((n, u) => n + u.clients.length, 0);

  const root: InfraNode = {
    id: routerKey,
    kind: router ? "router" : "unknown",
    title: router?.device_name ?? input.foreignName ?? "Your router",
    lines: router ? [router.address] : ["Not managed"],
    deviceId: router?.device_id,
    children: branches,
    search:
      `${router?.device_name ?? input.foreignName ?? ""} ${router?.address ?? ""}`.toLowerCase(),
  };
  const hasSsid = flatten(root).some((n) => n.kind === "radio" && !!n.ssid);
  const hasChannel = flatten(root).some((n) => n.kind === "radio" && !!n.channel);
  return { wans, root, tiles, online, hasVpn, hasSsid, hasChannel };
}

export function flatten(node: InfraNode): InfraNode[] {
  return [node, ...node.children.flatMap(flatten)];
}

// ---- layout ----

export type Placed = { node: InfraNode; x: number; y: number; depth: number; hidden: number };
export type PlacedEdge = {
  from: string;
  to: string;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  look?: LinkLook;
  id: string;
};
export type PlacedWan = InfraWan & { x: number; y: number };
export type Layout = {
  nodes: Placed[];
  edges: PlacedEdge[];
  wans: PlacedWan[];
  wanEdges: {
    id: string;
    x1: number;
    y1: number;
    x2: number;
    y2: number;
    connected: boolean;
    label: string;
  }[];
  width: number;
  height: number;
  root: Placed;
};

export const COL_W = 252;
export const ROW_H = 84;
export const NODE_W = 188;
export const CARD_H = 58;
const MARGIN = 40;

export type LayoutOptions = {
  collapsed: Set<string>;
  hiddenPorts: Set<string>;
  showWan: boolean;
  showVpn: boolean;
};

// layoutInfra places the root, its branches and their children left to right. Each leaf takes
// one row; a parent sits in the middle of its children. A collapsed node keeps its place and
// reports how many nodes are tucked under it.
export function layoutInfra(model: InfraModel, opt: LayoutOptions): Layout {
  const nodes: Placed[] = [];
  const edges: PlacedEdge[] = [];
  const colX = (depth: number) =>
    MARGIN + NODE_W / 2 + (opt.showWan ? COL_W * 1.15 : 0) + depth * COL_W;
  let row = 0;

  const visible = (n: InfraNode) =>
    !(n.kind === "port" && opt.hiddenPorts.has(n.id)) && !(n.kind === "vpn" && !opt.showVpn);

  function place(n: InfraNode, depth: number): Placed {
    const kids = opt.collapsed.has(n.id) ? [] : n.children.filter(visible);
    const placedKids = kids.map((k) => place(k, depth + 1));
    let y: number;
    if (placedKids.length) y = (placedKids[0].y + placedKids[placedKids.length - 1].y) / 2;
    else y = MARGIN + row++ * ROW_H;
    const p: Placed = {
      node: n,
      x: colX(depth),
      y,
      depth,
      hidden: opt.collapsed.has(n.id) ? n.children.filter(visible).length : 0,
    };
    nodes.push(p);
    for (const k of placedKids) {
      edges.push({
        id: `${n.id}>${k.node.id}`,
        from: n.id,
        to: k.node.id,
        x1: p.x + NODE_W / 2,
        y1: p.y,
        x2: k.x - NODE_W / 2,
        y2: k.y,
        look: k.node.look,
      });
    }
    return p;
  }
  const root = place(model.root, 0);
  const wans: PlacedWan[] = [];
  const wanEdges: Layout["wanEdges"] = [];
  if (opt.showWan) {
    model.wans.forEach((w, i) => {
      const y =
        root.y +
        i * ROW_H * 0.9 -
        ((model.wans.length - 1) * ROW_H * 0.9) / 2 +
        (model.wans.length > 1 ? ROW_H * 0.45 : 0);
      const pw: PlacedWan = { ...w, x: MARGIN + NODE_W / 2, y: Math.max(MARGIN, y) };
      wans.push(pw);
      wanEdges.push({
        id: w.id,
        x1: pw.x + NODE_W / 2,
        y1: pw.y,
        x2: root.x - NODE_W / 2,
        y2: root.y,
        connected: w.connected,
        label: w.label,
      });
    });
  }
  const maxY = Math.max(root.y, ...nodes.map((n) => n.y), ...wans.map((w) => w.y));
  const maxX = Math.max(...nodes.map((n) => n.x)) + NODE_W / 2 + MARGIN;
  return { nodes, edges, wans, wanEdges, width: maxX, height: maxY + ROW_H, root };
}

// ---- link-change log ----

export function describeLinkEvent(e: LinkEvent) {
  const port = e.port;
  if (!e.up) return `${port} down`;
  if (!e.prev_up) return `${port} up ${formatSpeed(e.speed_mbps)}`.trim();
  return `${port} now ${formatSpeed(e.speed_mbps)}`.trim();
}
