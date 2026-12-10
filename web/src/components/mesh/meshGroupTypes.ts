import type { Device, FloorPlan } from "../../types";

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
  // Devices the server counts as mesh nodes: access points, and routers with Wi-Fi radios.
  node_ids?: string[];
};

export type MeshGroupStepKey = "ap_setup" | "roaming_profile" | "link_by_wifi";

export type MeshGroupStep = {
  step: MeshGroupStepKey;
  label: string;
  preview_route: string;
  detail: string;
};

export type MeshGroupPlanRequest = {
  device_id: string;
  mode: "join" | "new";
  group_id?: string;
  partner_device_id?: string;
  backhaul: "wired" | "wifi";
  name?: string;
};

export type MeshGroupPlan = {
  device_id: string;
  mode: "join" | "new";
  group_id?: string;
  group_name: string;
  backhaul: "wired" | "wifi";
  partner_device_id?: string;
  steps: MeshGroupStep[];
  blockers: string[];
  warnings: string[];
  ready: boolean;
};

export type MeshGroupCommitResponse = {
  group_id: number;
  group_name: string;
  members: MeshGroupMemberView[];
  steps: MeshGroupStep[];
  pending: boolean;
};

export type PartnerAPOption = {
  id: string;
  name: string;
  address: string;
  roomName?: string;
};

const RAW_TERM_RE = /\b(802\.11[a-z]*|sae|channel)\b/i;

export function isMeshGroupList(v: unknown): v is MeshGroupList {
  if (!v || typeof v !== "object") return false;
  const obj = v as Partial<MeshGroupList>;
  return Array.isArray(obj.groups) && typeof obj.can_start_new === "boolean";
}

export function isMeshStepVisible(list: MeshGroupList | null): boolean {
  return Boolean(list && (list.can_start_new || list.groups.length > 0));
}

export function findPendingMeshMember(
  list: MeshGroupList | null,
  deviceId: string,
): { group: MeshGroupView; member: MeshGroupMemberView } | null {
  if (!list || !deviceId) return null;
  for (const group of list.groups) {
    const member = group.members.find((m) => m.device_id === deviceId && m.status === "pending");
    if (member) return { group, member };
  }
  return null;
}

export function stepsForBackhaul(backhaul: "wired" | "wifi"): MeshGroupStep[] {
  const base: MeshGroupStep[] = [
    {
      step: "ap_setup",
      label: "Set up this access point",
      preview_route: "POST /api/devices/{id}/setup-plan",
      detail: "Copy the network, address and Wi-Fi settings from the other access points.",
    },
    {
      step: "roaming_profile",
      label: "Turn on fast roaming",
      preview_route: "POST /api/wifi/roaming-profile/preview",
      detail:
        "One shared Wi-Fi profile with 802.11r, 802.11k and 802.11v where the device supports it.",
    },
  ];
  if (backhaul === "wifi") {
    base.push({
      step: "link_by_wifi",
      label: "Link by Wi-Fi",
      preview_route: "POST /api/network/mesh/preview",
      detail: "Add the 802.11s link with WPA3 SAE, then unplug the cable after the link is tested.",
    });
  }
  return base;
}

export function resumeCommitFromPending(
  list: MeshGroupList | null,
  deviceId: string,
): MeshGroupCommitResponse | null {
  const hit = findPendingMeshMember(list, deviceId);
  if (!hit) return null;
  const numericId = hit.group.id.startsWith("stored:")
    ? Number.parseInt(hit.group.id.slice("stored:".length), 10) || 0
    : 0;
  return {
    group_id: numericId,
    group_name: hit.group.name,
    members: hit.group.members,
    steps: stepsForBackhaul(hit.member.backhaul),
    pending: true,
  };
}

export function plainStepSentence(step: MeshGroupStep): string {
  switch (step.step) {
    case "ap_setup":
      return "Copy your network, address, and Wi-Fi settings from the other access points.";
    case "roaming_profile":
      return "Turn on fast roaming so phones move smoothly between access points.";
    case "link_by_wifi":
      return "Link this access point by Wi-Fi, then unplug the cable after the link is tested.";
    default:
      return step.label;
  }
}

export function splitPlanWarnings(warnings: string[]): { visible: string[]; technical: string[] } {
  const visible: string[] = [];
  const technical: string[] = [];
  for (const w of warnings) {
    if (RAW_TERM_RE.test(w)) {
      technical.push(w);
      if (/channel spread/i.test(w)) {
        visible.push(
          "Access points in a Wi-Fi mesh share one frequency, so spreading them apart is undone.",
        );
      }
    } else {
      visible.push(w);
    }
  }
  return { visible, technical };
}

export function hasWpadBlocker(blockers: string[]): boolean {
  return blockers.some((b) => /wpad/i.test(b));
}

export function formatGroupSummary(group: MeshGroupView): string {
  const count = group.members.length;
  const apLabel = count === 1 ? "1 access point" : `${count} access points`;
  const kinds = new Set(group.members.map((m) => m.backhaul));
  const backhaulLabel = kinds.size > 1 ? "Mixed" : kinds.has("wifi") ? "Wi-Fi" : "Wired";
  return `${apLabel} · ${backhaulLabel}`;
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

export function availablePartnerAPs(
  devices: Device[],
  excludeDeviceId: string,
  roomNames: Record<string, string> = {},
  nodeIds?: string[],
): PartnerAPOption[] {
  // Same eligibility as the server: listed node ids win; without them fall back to access points.
  return devices
    .filter(
      (d) =>
        d.id !== excludeDeviceId && (nodeIds ? nodeIds.includes(d.id) : d.role === "access_point"),
    )
    .map((d) => ({
      id: d.id,
      name: d.name,
      address: d.address,
      roomName: roomNames[d.id],
    }));
}

export function buildMeshPlanRequest(opts: {
  deviceId: string;
  selection: string;
  backhaul: "wired" | "wifi";
  partnerId: string;
  groupName: string;
  defaultName: string;
}): MeshGroupPlanRequest {
  if (opts.selection === "new") {
    return {
      device_id: opts.deviceId,
      mode: "new",
      partner_device_id: opts.partnerId || undefined,
      backhaul: opts.backhaul,
      name: opts.groupName.trim() || opts.defaultName || "Home Wi-Fi",
    };
  }
  return {
    device_id: opts.deviceId,
    mode: "join",
    group_id: opts.selection,
    backhaul: opts.backhaul,
  };
}
