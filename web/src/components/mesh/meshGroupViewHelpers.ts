import { apiFetch } from "../../api";
import type { FloorPlan } from "../../types";
import type { StatusTone } from "../ui";

export type MeshLinkHealth = {
  state?: string;
  status?: string;
  summary?: string;
  detail?: string;
  signal_dbm?: number;
  peers?: number;
};

export type MeshGroupMemberView = {
  device_id: string;
  device_name: string;
  backhaul: "wired" | "wifi";
  parent_device_id?: string;
  status: "pending" | "ready";
  link_health: MeshLinkHealth;
};

export type MeshGroupView = {
  id: string; // "stored:<id>" or "derived:<hash>"
  name: string;
  derived: boolean;
  members: MeshGroupMemberView[];
  link_health: MeshLinkHealth;
};

export type MeshGroupList = {
  groups: MeshGroupView[];
  can_start_new: boolean;
  default_name: string;
};

export type PendingMeshMember = {
  group: MeshGroupView;
  member: MeshGroupMemberView;
};

export function isMeshGroupList(v: unknown): v is MeshGroupList {
  if (!v || typeof v !== "object") return false;
  const obj = v as Partial<MeshGroupList>;
  return Array.isArray(obj.groups) && typeof obj.can_start_new === "boolean";
}

// Follow parent_device_id links within group.members (with a cycle guard) to compute
// wireless hop depth. Wired members always return 0 hops.
export function computeMemberHops(
  member: MeshGroupMemberView,
  members: MeshGroupMemberView[],
): number {
  if (member.backhaul === "wired") return 0;
  const byId = new Map(members.map((m) => [m.device_id, m]));
  const visited = new Set<string>([member.device_id]);
  let hops = 1;
  let current: MeshGroupMemberView | undefined = member;
  while (current?.parent_device_id) {
    const parentId = current.parent_device_id;
    if (visited.has(parentId)) break;
    const parent = byId.get(parentId);
    if (!parent || parent.backhaul !== "wifi") break;
    visited.add(parentId);
    hops += 1;
    current = parent;
  }
  return hops;
}

export function backhaulBadgeText(
  member: MeshGroupMemberView,
  members: MeshGroupMemberView[],
): string {
  if (member.backhaul === "wired") return "Cable";
  const hops = computeMemberHops(member, members);
  return `Wi-Fi · ${hops} ${hops === 1 ? "hop" : "hops"}`;
}

export function linkHealthState(health: MeshLinkHealth | undefined): string {
  return (health?.state ?? health?.status ?? "").toLowerCase();
}

export function linkHealthSummaryText(health: MeshLinkHealth | undefined): string {
  return (health?.summary ?? health?.detail ?? "").trim();
}

export function linkHealthPill(
  health: MeshLinkHealth | undefined,
  member?: MeshGroupMemberView,
): { tone: StatusTone; label: string } {
  const state = linkHealthState(health);
  if (state === "ok") return { tone: "ok", label: "Healthy" };
  if (state === "weak" || state === "warn") return { tone: "warn", label: "Weak signal" };
  if (state === "down" || state === "bad") return { tone: "bad", label: "Link down" };
  if (state === "unknown") return { tone: "mute", label: "Not checked yet" };
  if (member?.backhaul === "wired" && member.status === "ready") {
    return { tone: "ok", label: "Ready" };
  }
  return { tone: "mute", label: "Not checked yet" };
}

export function memberTechnicalDetail(member: MeshGroupMemberView): string {
  const parts: string[] = [];
  if (member.link_health?.signal_dbm !== undefined) {
    parts.push(`${member.link_health.signal_dbm} dBm`);
  }
  if (member.link_health?.peers !== undefined) {
    parts.push(`${member.link_health.peers} peer${member.link_health.peers === 1 ? "" : "s"}`);
  }
  if (member.backhaul === "wifi") {
    parts.push("802.11s WPA3 SAE");
  }
  return parts.join(" · ");
}

export function pendingMeshMembers(list: MeshGroupList | null): PendingMeshMember[] {
  if (!list) return [];
  const out: PendingMeshMember[] = [];
  for (const group of list.groups) {
    for (const member of group.members) {
      if (member.status === "pending") {
        out.push({ group, member });
      }
    }
  }
  return out;
}

export function roomNamesFromFloorPlan(plan: FloorPlan | null | undefined): Record<string, string> {
  if (!plan || !Array.isArray(plan.rooms) || !Array.isArray(plan.placements)) return {};
  const firstFloor = plan.floors?.[0]?.id ?? "";
  const map: Record<string, string> = {};
  for (const p of plan.placements) {
    const pFloor = p.floor || firstFloor;
    const room = plan.rooms.find(
      (r) =>
        (r.floor || firstFloor) === pFloor &&
        p.x >= r.x &&
        p.x <= r.x + r.w &&
        p.y >= r.y &&
        p.y <= r.y + r.h,
    );
    if (room?.name) map[p.device_id] = room.name;
  }
  return map;
}

export function removeMemberFromGroups(
  groups: MeshGroupView[],
  groupId: string,
  deviceId: string,
): MeshGroupView[] {
  return groups
    .map((g) =>
      g.id === groupId ? { ...g, members: g.members.filter((m) => m.device_id !== deviceId) } : g,
    )
    .filter((g) => g.members.length > 0);
}

export async function fetchMeshGroups(signal?: AbortSignal): Promise<MeshGroupList | null> {
  try {
    const r = await apiFetch("/api/network/mesh-groups", "GET", undefined, { signal });
    if (!r.ok) return null;
    const data: unknown = await r.json();
    return isMeshGroupList(data) ? data : null;
  } catch {
    return null;
  }
}

export async function leaveMeshMember(
  groupId: string,
  deviceId: string,
): Promise<{ ok: true } | { ok: false; unavailable: boolean; error: string }> {
  try {
    const r = await apiFetch(
      `/api/network/mesh-groups/${encodeURIComponent(groupId)}/members/${encodeURIComponent(deviceId)}`,
      "DELETE",
    );
    if (r.ok) return { ok: true };
    if (r.status === 404 || r.status === 405) {
      return {
        ok: false,
        unavailable: true,
        error: "Removing a member is not available on this server yet.",
      };
    }
    let msg = "Could not remove this device from the mesh group list.";
    try {
      const text = await r.text();
      if (text) {
        const parsed = JSON.parse(text) as { error?: string };
        if (typeof parsed.error === "string" && parsed.error.trim()) msg = parsed.error;
      }
    } catch {
      /* keep fallback error message */
    }
    return { ok: false, unavailable: false, error: msg };
  } catch (e) {
    return {
      ok: false,
      unavailable: false,
      error:
        e instanceof Error ? e.message : "Could not remove this device from the mesh group list.",
    };
  }
}
