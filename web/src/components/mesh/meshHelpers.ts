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
  if (!opts.cableConnected) {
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
