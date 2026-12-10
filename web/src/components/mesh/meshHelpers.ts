import type { MeshNodeView, MeshView } from "../../types";

export const MESH_CHANNEL_OPTIONS: Record<"5g" | "2g", { value: string; label: string }[]> = {
  "5g": [
    { value: "36", label: "36 (non-DFS)" },
    { value: "40", label: "40 (non-DFS)" },
    { value: "44", label: "44 (non-DFS)" },
    { value: "48", label: "48 (non-DFS)" },
    { value: "149", label: "149 (non-DFS)" },
    { value: "153", label: "153 (non-DFS)" },
    { value: "157", label: "157 (non-DFS)" },
    { value: "161", label: "161 (non-DFS)" },
  ],
  "2g": [
    { value: "1", label: "1 (2.4 GHz)" },
    { value: "6", label: "6 (2.4 GHz)" },
    { value: "11", label: "11 (2.4 GHz)" },
  ],
};

export function validMeshID(id: string): boolean {
  return /^[A-Za-z0-9_-]{3,32}$/.test(id.trim());
}

export function canSubmitMeshApply(opts: {
  view: MeshView | null;
  selectedIDs: string[];
  meshID: string;
  cableConnected: boolean;
  ackDisconnect: boolean;
  // No-cable mode (MC1): the selected APs with no setup cable and the typed mesh ID.
  noCableIDs?: string[];
  typedMeshID?: string;
}): { ok: boolean; reason: string } {
  if (!opts.view) return { ok: false, reason: "Loading mesh readiness…" };
  if (!opts.view.ready) {
    return {
      ok: false,
      reason: opts.view.blockers[0] || "Fix mesh blockers before linking nodes.",
    };
  }
  if (opts.selectedIDs.length < 2) {
    return { ok: false, reason: "Select at least two access points." };
  }
  if (!validMeshID(opts.meshID)) {
    return {
      ok: false,
      reason: "Mesh ID must be 3 to 32 letters, numbers, hyphens, or underscores.",
    };
  }
  const noCable = (opts.noCableIDs ?? []).filter((id) => opts.selectedIDs.includes(id));
  if (opts.noCableIDs !== undefined) {
    if (noCable.length === 0) {
      return { ok: false, reason: "Tick the access points that have no cable." };
    }
    if (noCable.length >= opts.selectedIDs.length) {
      return {
        ok: false,
        reason:
          "Keep at least one access point cabled to the network. It is the way back for the others.",
      };
    }
    if ((opts.typedMeshID ?? "").trim() !== opts.meshID.trim()) {
      return { ok: false, reason: "Type the mesh link ID to confirm the warning." };
    }
  } else if (!opts.cableConnected) {
    return {
      ok: false,
      reason: "Keep Ethernet cables plugged in during apply so failed links roll back safely.",
    };
  }
  if (!opts.ackDisconnect) {
    return { ok: false, reason: "Acknowledge the brief client reconnect before applying." };
  }
  return { ok: true, reason: "" };
}

export function meshNodeSummary(n: MeshNodeView): string {
  const parts: string[] = [];
  if (n.signal_dbm !== undefined) parts.push(`${n.signal_dbm} dBm`);
  parts.push(n.stp ? "STP on" : "STP off");
  if (n.mesh_peers > 0) parts.push(`${n.mesh_peers} peer${n.mesh_peers === 1 ? "" : "s"}`);
  return parts.join(" · ");
}

/** One state per node for the pill: set up and linked, set up but no wireless peer, or not set up. */
export function meshNodeLinkState(n: Pick<MeshNodeView, "mesh_section" | "mesh_peers">): {
  label: string;
  tone: "ok" | "warn" | "mute";
} {
  if (!n.mesh_section) return { label: "Not linked", tone: "mute" };
  if (n.mesh_peers > 0) return { label: "Linked", tone: "ok" };
  return { label: "No wireless peer yet", tone: "warn" };
}

/** Plain help for nodes that have the mesh set up but see no peer. Empty when all is fine. */
export function meshNoPeerHelp(
  nodes: Pick<MeshNodeView, "name" | "mesh_section" | "mesh_peers">[],
): string {
  const bad = nodes.filter((n) => n.mesh_section && n.mesh_peers === 0).map((n) => n.name);
  if (bad.length === 0) return "";
  return `The Wi-Fi link is set up but ${bad.join(", ")} ${bad.length === 1 ? "sees" : "see"} no wireless peer yet. Keep the cables in. Check that the other access point is on and in range, then Refresh. If a link was just applied, the access point restores its old settings on its own within 5 minutes; to go back now, use Undo Wi-Fi link.`;
}
