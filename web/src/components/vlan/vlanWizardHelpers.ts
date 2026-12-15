import type { Device, NetworkPlan, VlanAPApplyRun, VlanApplyRun, VlanSSIDRun } from "../../types";

export const WIZARD_STEPS = [
  "Pick type",
  "Review plan",
  "Switch steps",
  "Apply router",
  "Apply APs",
  "Wi-Fi & ports",
  "Summary",
] as const;

export type VlanWizardForm = {
  preset: string;
  name: string;
  vlanID: string;
  subnet: string;
  internet: boolean;
  lanReach: boolean;
  lanReaches: boolean;
  homeAssistantIP: string;
  nvrIP: string;
  nvrPorts: string;
  extraPinholes?: string;
  accessPorts: string[];
  acknowledgeDisconnect: boolean;
  routerOnly?: boolean;
};

export function hasBlockingFinding(plan: NetworkPlan | null): boolean {
  if (!plan) return false;
  return plan.findings.some((f) => f.severity === "blocker");
}

const RESERVED_VLAN_NAMES = new Set(["lan", "wan", "loopback"]);

// sanitizeVlanInterfaceName converts a human-typed network name (e.g. "Guest-Wifi") into a valid
// OpenWrt UCI interface identifier (1-12 lowercase letters, digits, or underscores, starting with
// a letter, not lan/wan/loopback). Returns "" when nothing valid can be formed so the server
// picks its default.
export function sanitizeVlanInterfaceName(raw: string): string {
  let s = raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_]+/g, "_")
    .replace(/^[^a-z]+/, "")
    .replace(/_+$/, "")
    .slice(0, 12)
    .replace(/_+$/, "");
  if (!s || RESERVED_VLAN_NAMES.has(s)) return "";
  return s;
}

export function buildPlanPayload(form: VlanWizardForm): Record<string, unknown> {
  const body: Record<string, unknown> = { preset: form.preset };
  const cleanName = sanitizeVlanInterfaceName(form.name);
  if (cleanName) body.name = cleanName;
  if (form.vlanID.trim()) body.vlan_id = Number(form.vlanID.trim());
  if (form.subnet.trim()) body.subnet = form.subnet.trim();
  if (form.homeAssistantIP.trim()) body.home_assistant_ip = form.homeAssistantIP.trim();
  if (form.nvrIP.trim()) body.nvr_ip = form.nvrIP.trim();
  if (form.nvrPorts.trim()) body.nvr_ports = form.nvrPorts.trim();
  if (form.preset !== "guest" && form.extraPinholes?.trim())
    body.extra_pinholes = form.extraPinholes.trim();
  if (form.preset !== "guest") {
    body.internet = form.internet;
    body.lan_reach = form.lanReach;
    body.lan_reaches = form.lanReaches;
  }
  if (form.accessPorts.length > 0) {
    body.access_ports = form.accessPorts;
    body.acknowledge_disconnect = form.acknowledgeDisconnect;
  }
  if (form.routerOnly) {
    body.router_only = true;
  }
  return body;
}

export type SsidTargetInput = {
  targetKind: "ap" | "router";
  apApplyID: string;
  routerApplyID: string;
  mode: "new" | "move";
  existingSection: string;
  existingSsid?: string;
  ssid: string;
  passphrase: string;
  acknowledgeReconnect: boolean;
};

export function buildSsidPreviewPayload(
  input: SsidTargetInput,
): { ok: true; body: Record<string, unknown> } | { ok: false; error: string } {
  const body: Record<string, unknown> = {
    mode: input.mode,
  };
  if (input.targetKind === "ap") {
    const id = Number(input.apApplyID);
    if (!id) return { ok: false, error: "Choose an applied access point run first." };
    body.ap_apply_id = id;
  } else {
    const id = Number(input.routerApplyID);
    if (!id) return { ok: false, error: "Apply the VLAN on the router first." };
    body.router_apply_id = id;
  }
  if (input.mode === "move") {
    const sec = input.existingSection.trim();
    const moveSsid = (input.existingSsid ?? "").trim();
    if (!sec && !moveSsid) {
      return { ok: false, error: "Choose an existing Wi-Fi name or section to move." };
    }
    if (!input.acknowledgeReconnect) {
      return {
        ok: false,
        error: "Tick the reconnect confirmation before moving an existing Wi-Fi name.",
      };
    }
    if (sec) {
      body.existing_section = sec;
    } else {
      body.ssid = moveSsid;
    }
    body.acknowledge_reconnect = true;
    return { ok: true, body };
  }
  if (!input.ssid.trim()) {
    return { ok: false, error: "Enter a Wi-Fi name (SSID)." };
  }
  body.ssid = input.ssid.trim();
  if (input.passphrase) body.passphrase = input.passphrase;
  return { ok: true, body };
}

export function canAdvanceWizardStep(
  step: number,
  ctx: {
    plan: NetworkPlan | null;
    routerApply: VlanApplyRun | null;
    apDevices: Device[];
    apApplies: VlanAPApplyRun[];
    ssidApplies: VlanSSIDRun[];
  },
): boolean {
  switch (step) {
    case 1:
      return ctx.plan !== null;
    case 2:
      return ctx.plan !== null && !hasBlockingFinding(ctx.plan);
    case 3:
      return ctx.plan !== null;
    case 4:
      return ctx.routerApply?.status === "applied";
    case 5:
      return (
        ctx.apDevices.length === 0 ||
        (ctx.plan?.devices.filter((d) => d.role === "access_point").length ?? 0) === 0 ||
        ctx.apApplies.some((a) => a.status === "applied")
      );
    case 6:
      return true;
    default:
      return false;
  }
}

export function presetPlainDescription(preset: string): string {
  switch (preset) {
    case "guest":
      return "Visitors get Internet only. They cannot reach your home devices or each other over Wi-Fi.";
    case "iot":
      return "Smart-home gear gets Internet plus optional access to Home Assistant.";
    case "cameras":
      return "Cameras have no Internet. Only your home network and NVR can reach them.";
    default:
      return "Choose your own Internet and home-network rules.";
  }
}
