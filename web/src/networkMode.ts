import type {
  Device,
  NetworkMode,
  NetworkState,
  RouterCapabilityAction,
  RouterKind,
} from "./types";

// Client-side capability table mirroring cmd/openmanage/network_mode.go (AO0/AO1/AO5).
// The server enforces the same actions with 409 router_required; while apOnlyUnlocked
// is false on the server, network_mode is always "router" and router_kind is "unknown".

export type CapabilityRequirement = "router" | "dhcp";

export type RouterCapability = {
  action: RouterCapabilityAction;
  feature: string;
  requires: CapabilityRequirement;
  reason: string;
};

export const ROUTER_CAPABILITIES: readonly RouterCapability[] = [
  {
    action: "preview_vlan_apply",
    feature: "Separated networks (VLANs)",
    requires: "router",
    reason: "A VLAN needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
  },
  {
    action: "start_vlan_apply",
    feature: "Apply VLAN on router",
    requires: "router",
    reason: "A VLAN needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
  },
  {
    action: "preview_vlan_path_test",
    feature: "Tagged-path test",
    requires: "router",
    reason:
      "The tagged-path test needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
  },
  {
    action: "run_vlan_path_test",
    feature: "Run tagged-path test",
    requires: "router",
    reason:
      "The tagged-path test needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
  },
  {
    action: "preview_guest_wizard",
    feature: "Separate guest network",
    requires: "router",
    reason:
      "A separate guest network needs your main router to run OpenWrt. Use the shared guest network instead.",
  },
  {
    action: "preview_dhcp_reservation",
    feature: "DHCP reservations",
    requires: "dhcp",
    reason: "Reservations need a managed DHCP server. Your router's DHCP is handled elsewhere.",
  },
  {
    action: "apply_dhcp_reservation",
    feature: "Apply DHCP reservation",
    requires: "dhcp",
    reason: "Reservations need a managed DHCP server. Your router's DHCP is handled elsewhere.",
  },
  {
    action: "apply_device_offload",
    feature: "Faster routing",
    requires: "router",
    reason:
      "Faster routing needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
  },
];

export type ApOnlyReasonItem = {
  id: string;
  feature: string;
  requires: CapabilityRequirement;
  action?: RouterCapabilityAction;
  reason: string;
};

// Deduplicated summary rows for Expert reason lists (each text item distinct for layout checks).
export const AP_ONLY_REASON_ITEMS: readonly ApOnlyReasonItem[] = [
  {
    id: "vlan",
    feature: "Separated networks (VLANs)",
    requires: "router",
    action: "preview_vlan_apply",
    reason: "A VLAN needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
  },
  {
    id: "path_test",
    feature: "Tagged-path test",
    requires: "router",
    action: "preview_vlan_path_test",
    reason:
      "The tagged-path test needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
  },
  {
    id: "guest_wizard",
    feature: "Separate guest network",
    requires: "router",
    action: "preview_guest_wizard",
    reason:
      "A separate guest network needs your main router to run OpenWrt. Use the shared guest network instead.",
  },
  {
    id: "dhcp",
    feature: "DHCP reservations and pool rules",
    requires: "dhcp",
    action: "preview_dhcp_reservation",
    reason: "Reservations need a managed DHCP server. Your router's DHCP is handled elsewhere.",
  },
  {
    id: "offload",
    feature: "Faster routing (hardware offload)",
    requires: "router",
    action: "apply_device_offload",
    reason:
      "Faster routing needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
  },
  {
    id: "wan_firewall",
    feature: "WAN, DNS, firewall, and port forwards",
    requires: "router",
    reason: "Gateway settings stay in your main router's own web interface.",
  },
  {
    id: "usage_wan",
    feature: "Whole-home Internet (WAN) usage",
    requires: "router",
    reason:
      "Whole-home WAN totals need a managed router; per-AP and Wi-Fi device counters stay active.",
  },
];

export const AP_WORKS_SUMMARY =
  "Access point inventory, Wi-Fi networks, roaming, auto channels, Map, backups, firmware updates, and shared guest Wi-Fi all work.";

export function networkModeOf(state?: Pick<NetworkState, "network_mode"> | null): NetworkMode {
  return state?.network_mode === "ap_only" ? "ap_only" : "router";
}

export function isApOnlyMode(state?: Pick<NetworkState, "network_mode"> | null): boolean {
  return networkModeOf(state) === "ap_only";
}

export function routerKindOf(state?: Pick<NetworkState, "router_kind"> | null): RouterKind {
  const k = state?.router_kind;
  return k === "openwrt" || k === "other" ? k : "unknown";
}

export function hasManagedRouter(devices: Pick<Device, "role">[]): boolean {
  return devices.some((d) => d.role === "router");
}

export function hasManagedDhcp(
  devices: Pick<Device, "dhcp_host">[],
  state?: Pick<NetworkState, "network_mode"> | null,
): boolean {
  return !isApOnlyMode(state) && devices.some((d) => d.dhcp_host);
}

export function capabilityFor(action: RouterCapabilityAction): RouterCapability {
  return ROUTER_CAPABILITIES.find((c) => c.action === action) ?? ROUTER_CAPABILITIES[0];
}

// Mirrors cmd/openmanage/network_mode.go routerCapabilityAllowed cleanly.
export function capabilityAllowed(
  action: RouterCapabilityAction,
  mode: NetworkMode,
  dhcpCapable: boolean,
): boolean {
  const cap = capabilityFor(action);
  if (mode === "router") {
    return cap.requires !== "dhcp" || dhcpCapable;
  }
  return false;
}

export function capabilityState(
  action: RouterCapabilityAction,
  state?: Pick<NetworkState, "network_mode"> | null,
  devices: Pick<Device, "dhcp_host">[] = [],
): { allowed: boolean; mode: NetworkMode; capability: RouterCapability } {
  const mode = networkModeOf(state);
  const dhcp = hasManagedDhcp(devices, state);
  const capability = capabilityFor(action);
  return {
    allowed: capabilityAllowed(action, mode, dhcp),
    mode,
    capability,
  };
}

export function routerKindWords(kind: RouterKind): string {
  if (kind === "openwrt") return "Detected as OpenWrt (not enrolled yet)";
  if (kind === "other") return "Detected as another router (not OpenWrt)";
  return "Router type not checked yet";
}

export type ForeignRouterNodeInfo = {
  id: "foreign-router";
  name: string;
  shortName: string;
  sub: string;
  statusLabel: string;
  detail: string;
  kind: RouterKind;
};

export const FOREIGN_ROUTER_ID = "foreign-router";

// Returns the unmanaged foreign-router descriptor for AO5 screens when running in AP-only
// mode without a managed router device. Always null when locked / router mode.
export function foreignRouterNode(
  state?: Pick<NetworkState, "network_mode" | "router_kind"> | null,
  devices: Pick<Device, "role">[] = [],
): ForeignRouterNodeInfo | null {
  if (!isApOnlyMode(state) || hasManagedRouter(devices)) return null;
  const kind = routerKindOf(state);
  return {
    id: FOREIGN_ROUTER_ID,
    name: "Your router (not managed)",
    shortName: "Your router",
    sub: kind === "openwrt" ? "OpenWrt · not added yet" : "Not managed",
    statusLabel: "Not managed",
    detail:
      kind === "openwrt"
        ? "Main router · Not added to OpenManage yet. Add it as a router to manage it."
        : "Main router · Not managed by OpenManage. Read-only node with no login or writes.",
    kind,
  };
}
