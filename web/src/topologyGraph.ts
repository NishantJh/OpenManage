import { FOREIGN_ROUTER_ID, type ForeignRouterNodeInfo } from "./networkMode";
import type { ConnectionLink, NetworkSwitch } from "./types";

// Pure helpers for the topology drawing (C4, docs/connections.md section 3). The graph renders
// what the connections store says; it never guesses a parent of its own when a link exists.
// Four words, never a percentage: You set this, Seen, Best guess, Not sure.

export type LinkLook = "confirmed" | "seen" | "guess" | "unsure";

export const linkLookWord: Record<LinkLook, string> = {
  confirmed: "You set this",
  seen: "Seen",
  guess: "Best guess",
  unsure: "Not sure",
};

// Seen needs both ends to agree, which the resolver scores at 60 or more; below that the line is
// a one-sided Best guess. A conflict or an unknown row is Not sure and asks a question.
export function connectionLook(link: Pick<ConnectionLink, "state" | "confidence">): LinkLook {
  if (link.state === "confirmed") return "confirmed";
  if (link.state === "inferred") return link.confidence >= 60 ? "seen" : "guess";
  return "unsure";
}

export function switchNodeID(name: string) {
  return "sw-" + name.trim().toLowerCase();
}

// The line label names the port at both ends, which is the whole point of the store. A side we
// do not know stays a question mark instead of pretending the cable is on a named port.
export function connectionLabel(link: ConnectionLink) {
  if (link.child_port || link.parent_port)
    return `${link.child_port || "?"} → ${link.parent_port || "?"}`;
  return link.medium === "cable" ? "LAN" : "Wi-Fi backhaul";
}

export type ConnectionEdge = {
  parent: string;
  look: LinkLook;
  label: string;
  medium: ConnectionLink["medium"];
  link: ConnectionLink;
};

// buildConnectionEdges maps each drawn node to the link that puts it under a parent. Switch
// links are keyed by inventory row id, translated here to the name-based box the graph draws.
// A link whose parent is not drawn (an unenrolled device) is left out, so the caller can fall
// back to the older wiring rule instead of drawing a line into nothing.
export function buildConnectionEdges(
  links: ConnectionLink[],
  deviceIDs: Set<string>,
  switches: NetworkSwitch[],
) {
  const switchNode = new Map(switches.map((s) => [s.id, switchNodeID(s.name)]));
  const nodeOf = (kind: string, id: string) => {
    if (kind === "internet") return "internet";
    if (kind === "device") return deviceIDs.has(id) ? id : undefined;
    if (kind === "switch") return switchNode.get(id);
    return undefined;
  };
  const edges = new Map<string, ConnectionEdge>();
  for (const link of links) {
    if (link.child_kind !== "device" && link.child_kind !== "switch") continue;
    const child = nodeOf(link.child_kind, link.child_id);
    const parent = nodeOf(link.parent_kind, link.parent_id);
    if (!child || !parent || child === parent) continue;
    // The child is only drawn once per key. A later duplicate (there should be none: the store
    // is unique per child) must not replace the first.
    if (edges.has(child)) continue;
    edges.set(child, {
      parent,
      look: connectionLook(link),
      label: connectionLabel(link),
      medium: link.medium,
      link,
    });
  }
  return edges;
}

// resolveDepths places every node on the row that matches its real chain length, so a switch
// behind a switch draws below it instead of beside it. A node with no reachable parent keeps
// the depth the caller seeded, or falls back to just under the root. The pass bound stops a
// bad row (a cycle the store should reject) from looping.
export function resolveDepths(
  parents: Map<string, string>,
  ids: string[],
  root: string,
  fallback = 2,
): Map<string, number> {
  const depth = new Map<string, number>([[root, 0]]);
  for (let pass = 0; pass <= ids.length; pass++) {
    let moved = false;
    for (const id of ids) {
      if (id === root) continue;
      const parent = parents.get(id);
      if (!parent || parent === id) continue;
      const parentDepth = depth.get(parent);
      if (parentDepth === undefined) continue;
      if (depth.get(id) !== parentDepth + 1) {
        depth.set(id, parentDepth + 1);
        moved = true;
      }
    }
    if (!moved) break;
  }
  for (const id of ids) if (!depth.has(id)) depth.set(id, fallback);
  return depth;
}

// Root parent below Internet on the topology graph: managed router when present,
// unmanaged foreign router node in AO5 AP-only mode, or direct Internet fallback.
export function topologyRootParent(
  routerDeviceId: string | undefined,
  foreignRouter: Pick<ForeignRouterNodeInfo, "id"> | null,
): string {
  return routerDeviceId ?? (foreignRouter ? FOREIGN_ROUTER_ID : "internet");
}
