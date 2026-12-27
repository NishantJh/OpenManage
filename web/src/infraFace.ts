import type { InfraModel, InfraNode, InfraPortTile, InfraWan, SpeedTier } from "./infraModel";

// Layout for the Tree view of Infrastructure: the router is a faceplate on the left with one plug
// per port, radio and tunnel. What hangs behind a plug is drawn to the right, left to right.
// Pure, so tests can check positions without a browser.

export type Plug = {
  id: string;
  kind: "wan" | "port" | "radio" | "vpn";
  name: string;
  sub: string;
  tier: SpeedTier;
  badge: number;
  // The branch node behind this plug (ports, radios, tunnels). WAN plugs have none.
  node?: InfraNode;
};

export const FACE_X = 250;
export const FACE_W = 240;
export const FACE_HEAD = 64;
export const PLUG_H = 58;
export const PLUG_GAP = 8;
export const NODE_W = 196;
export const NODE_H = 58;
export const COL_GAP = 44;
export const ROW = 74;
export const SKY_W = 214;
const PAD = 16;

const plugRank = { wan: 0, port: 1, radio: 2, vpn: 3 };

// plugsOf lists the faceplate rows: Internet ports first, then cabled ports, radios and tunnels,
// each in store order. The tile list carries WAN ports; branch nodes carry everything else.
export function plugsOf(model: InfraModel, opt: { showVpn: boolean; hiddenPorts?: Set<string> }) {
  const out: Plug[] = [];
  for (const t of model.tiles as InfraPortTile[]) {
    if (!t.wan) continue;
    out.push({
      id: t.id,
      kind: "wan",
      name: t.name.replace(" (WAN)", ""),
      sub: t.speed || "Internet",
      tier: t.tier,
      badge: 0,
    });
  }
  for (const n of model.root.children) {
    if (n.kind !== "port" && n.kind !== "radio" && n.kind !== "vpn") continue;
    if (n.kind === "vpn" && !opt.showVpn) continue;
    if (opt.hiddenPorts?.has(n.id)) continue;
    out.push({
      id: n.id,
      kind: n.kind,
      name: n.title,
      sub: n.sub ?? n.lines[0] ?? "",
      tier: n.tier ?? (n.kind === "radio" ? "gig" : "gig"),
      badge: n.badge ?? 0,
      node: n,
    });
  }
  const wanIndex = (p: Plug) => {
    const i = model.wans.findIndex((w) => w.label.startsWith(p.name + " ") || w.label === p.name);
    return i < 0 ? 99 : i;
  };
  return out.sort(
    (a, b) =>
      plugRank[a.kind] - plugRank[b.kind] || (a.kind === "wan" ? wanIndex(a) - wanIndex(b) : 0),
  );
}

// Connections that name no port of the router (a device saved without a port).
export function looseNodes(model: InfraModel) {
  return model.root.children.filter(
    (n) => n.kind !== "port" && n.kind !== "radio" && n.kind !== "vpn",
  );
}

export type FaceNode = { node: InfraNode; x: number; y: number; depth: number; hidden: number };
export type FaceEdge = {
  id: string;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  dashed: boolean;
  unsure: boolean;
};
export type FaceLayout = {
  plugs: (Plug & { y: number })[];
  nodes: FaceNode[];
  edges: FaceEdge[];
  wans: (InfraWan & { y: number })[];
  wanEdges: { id: string; x1: number; y1: number; x2: number; y2: number; connected: boolean }[];
  faceH: number;
  width: number;
  height: number;
};

export function layoutFace(
  model: InfraModel,
  opt: {
    collapsed: Set<string>;
    hiddenPorts: Set<string>;
    showWan: boolean;
    showVpn: boolean;
    // Drawn card heights. A card with wrapped text takes a taller row, so it cannot cover the
    // card (and the links) below it.
    heights?: ReadonlyMap<string, number>;
  },
): FaceLayout {
  const plugs = plugsOf(model, opt);
  const plugY = (i: number) => PAD + FACE_HEAD + i * (PLUG_H + PLUG_GAP) + PLUG_H / 2;
  const faceH = FACE_HEAD + plugs.length * PLUG_H + Math.max(0, plugs.length - 1) * PLUG_GAP + 12;
  const childX = FACE_X + FACE_W + COL_GAP * 1.4;
  const nodes: FaceNode[] = [];
  const edges: FaceEdge[] = [];
  let cursor = PAD;

  // Height each placed subtree takes, so the next one starts below its lowest card.
  const block = new Map<string, number>();

  function place(n: InfraNode, depth: number, top: number): FaceNode {
    const open = !opt.collapsed.has(n.id);
    const kids: FaceNode[] = [];
    let cy = top;
    if (open)
      for (const c of n.children) {
        kids.push(place(c, depth + 1, cy));
        cy += block.get(c.id)!;
      }
    const y = kids.length ? (kids[0].y + kids[kids.length - 1].y) / 2 : top + ROW / 2;
    const p: FaceNode = {
      node: n,
      x: childX + depth * (NODE_W + COL_GAP),
      y,
      depth,
      hidden: open ? 0 : n.children.length,
    };
    nodes.push(p);
    // A parent sits midway between its children, so its own card can reach below them.
    const card = Math.max(NODE_H, opt.heights?.get(n.id) ?? 0);
    block.set(n.id, Math.max(ROW, cy - top, y - top - NODE_H / 2 + card + 8));
    for (const k of kids)
      edges.push({
        id: `${n.id}>${k.node.id}`,
        x1: p.x + NODE_W,
        y1: p.y,
        x2: k.x,
        y2: k.y,
        dashed: k.node.look === "guess" || k.node.look === "unsure",
        unsure: k.node.look === "unsure",
      });
    return p;
  }

  const placedPlugs = plugs.map((pl, i) => {
    const y = plugY(i);
    const roots: FaceNode[] = [];
    // Radios and tunnels have no children; a port's children start where the last block ended.
    if (pl.node && !opt.collapsed.has(pl.node.id))
      for (const c of pl.node.children) {
        const placed = place(c, 0, cursor);
        roots.push(placed);
        cursor += block.get(c.id)!;
      }
    else cursor += ROW * 0.6;
    for (const r of roots)
      edges.push({
        id: `${pl.id}>${r.node.id}`,
        x1: FACE_X + FACE_W + 6,
        y1: y,
        x2: r.x,
        y2: r.y,
        dashed: r.node.look === "guess" || r.node.look === "unsure",
        unsure: r.node.look === "unsure",
      });
    return { ...pl, y };
  });
  // Loose connections hang off the faceplate header.
  for (const n of looseNodes(model)) {
    const placed = place(n, 0, cursor);
    cursor += block.get(n.id)!;
    edges.push({
      id: `head>${n.id}`,
      x1: FACE_X + FACE_W + 6,
      y1: PAD + 28,
      x2: placed.x,
      y2: placed.y,
      dashed: n.look === "guess" || n.look === "unsure",
      unsure: n.look === "unsure",
    });
  }

  const wanPlugs = placedPlugs.filter((p) => p.kind === "wan");
  const wanPlugOf = (w: InfraWan, i: number) =>
    wanPlugs.find((p) => w.label.startsWith(p.name + " ") || w.label === p.name) ?? wanPlugs[i];
  const wans = opt.showWan
    ? model.wans.map((w, i) => ({
        ...w,
        y: wanPlugOf(w, i)?.y ?? placedPlugs[0]?.y ?? PAD + 40,
      }))
    : [];
  // Two Internet links with a single WAN plug stack under it so neither covers the other.
  wans.forEach((w, i) => {
    if (i > 0 && w.y <= wans[i - 1].y) w.y = wans[i - 1].y + ROW;
  });
  const wanEdges = wans.map((w, i) => ({
    id: w.id,
    x1: PAD + SKY_W,
    y1: w.y,
    x2: FACE_X,
    y2: wanPlugOf(w, i)?.y ?? w.y,
    connected: w.connected,
  }));
  const maxX = Math.max(childX, ...nodes.map((n) => n.x + NODE_W)) + PAD;
  const height = Math.max(PAD + faceH + PAD, cursor + PAD, ...wans.map((w) => w.y + 40));
  return {
    plugs: placedPlugs,
    nodes,
    edges,
    wans,
    wanEdges,
    faceH,
    width: maxX,
    height,
  };
}
