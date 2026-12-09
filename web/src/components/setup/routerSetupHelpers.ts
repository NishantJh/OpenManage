import type {
  Device,
  DeviceBackup,
  DeviceCapabilities,
  DeviceSettings,
  IpamView,
  RouterSetupAnswers,
  RouterSetupProbe,
  SetupRunRecord,
  TriageRun,
} from "../../types";
import { COMMON_ZONES } from "../../timezone";
import { deviceRadios } from "../deviceRadios";
import type { SetupItem } from "../SetupPreview";
import type { FirstContactPlan } from "../PrepareDevice";

export const ROUTER_SETUP_STEPS = [
  "Prepare",
  "Probe result",
  "Internet type",
  "LAN and Wi-Fi",
  "Preview",
  "Apply",
  "Result",
];

export type ProbeCheckRow = {
  key: string;
  label: string;
  ok: boolean;
  advisory?: boolean;
  detail: string;
};

export type WanCheckState =
  | { phase: "idle" }
  | { phase: "running"; run: TriageRun | null }
  | { phase: "done"; run: TriageRun }
  | { phase: "error"; message: string };

export type RouterResultKind = "checking" | "all_good" | "internet_not_up" | "failed";

export function browserTimezoneGuess(): { zoneName: string; timezone: string } {
  try {
    const iana = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const match = COMMON_ZONES.find((z) => z.id === iana);
    if (match) return { zoneName: match.id, timezone: match.posix };
  } catch {
    /* fallback below */
  }
  return { zoneName: "UTC", timezone: "UTC0" };
}

export function findRouterCandidate(devices: Device[]): Device | null {
  const routers = devices.filter((d) => d.role === "router");
  return routers.find((d) => !d.has_key) ?? routers[0] ?? null;
}

export function ipamRouterSummary(
  ipam: IpamView | null,
  plan: FirstContactPlan | null,
  device: Device | null,
): { address: string; subnet: string; pool: string } {
  const s = ipam?.subnets?.find((x) => x.router_address);
  const address = s?.router_address || plan?.address || device?.address || "192.168.1.1";
  const subnet = s?.cidr || plan?.subnet || "192.168.1.0/24";
  const pool =
    s?.pool_start && s?.pool_end
      ? `${s.pool_start} – ${s.pool_end}`
      : plan?.netmask
        ? `Mask ${plan.netmask}`
        : "";
  return { address, subnet, pool };
}

export function optionValue(
  settings: DeviceSettings | null,
  pkg: string,
  section: string,
  option: string,
): string {
  const sec = settings?.packages?.[pkg]?.sections?.find((s) => s.name === section);
  return sec?.options?.find((o) => o.name === option)?.value ?? "";
}

export function existingRouterSsids(settings: DeviceSettings | null): string[] {
  const sections = settings?.packages?.wireless?.sections ?? [];
  const out: string[] = [];
  for (const s of sections) {
    if (s.type !== "wifi-iface") continue;
    const opts = new Map(s.options.map((o) => [o.name, o.value ?? ""]));
    const mode = opts.get("mode") ?? "";
    const ssid = (opts.get("ssid") ?? "").trim();
    if ((mode === "" || mode === "ap") && ssid && opts.get("disabled") !== "1") {
      if (!out.includes(ssid)) out.push(ssid);
    }
  }
  return out;
}

export function deviceHasRadios(
  settings: DeviceSettings | null,
  caps: DeviceCapabilities | null,
  device: Device | null,
): boolean {
  if (device?.wifi_absent) return false;
  if (settings?.packages?.wireless) return deviceRadios(settings).length > 0;
  if (caps) return caps.bands.length > 0;
  return deviceRadios(settings).length > 0;
}

export function buildProbeChecks(
  probe: RouterSetupProbe,
  device: Device,
  settings: DeviceSettings | null,
): ProbeCheckRow[] {
  const dhcpIgnore = optionValue(settings, "dhcp", "lan", "ignore");
  const dhcpKnown = Boolean(settings?.packages?.dhcp);
  const dhcpOff = dhcpIgnore === "1";
  const rows: ProbeCheckRow[] = [
    {
      key: "address",
      label: `Device found at planned address (${device.address})`,
      ok: probe.first_contact,
      detail: probe.first_contact
        ? probe.mode === "adopt"
          ? "Reachable at its current address for replacement."
          : "Reachable at the planned address."
        : probe.first_contact_detail || `The device did not answer at ${device.address}.`,
    },
    {
      key: "dhcp",
      label: "DHCP off",
      ok: dhcpOff,
      advisory: dhcpKnown && !dhcpOff && probe.mode === "adopt",
      detail: !dhcpKnown
        ? "Stored DHCP state is missing. Read this device first."
        : dhcpOff
          ? "DHCP server is off on LAN while preparing."
          : probe.mode === "adopt"
            ? "DHCP is active on this router and will use the planned pool. Keep it separate from another router."
            : "DHCP is still on. Turn DHCP off or isolate the device before plugging it into an active network.",
    },
    {
      key: "ssh",
      label: "SSH on",
      ok: probe.first_contact,
      detail: probe.first_contact
        ? "SSH port 22 answered without writing to the device."
        : "SSH port 22 is unreachable. Check power, cable, and address.",
    },
    {
      key: "wan",
      label: "Internet port (WAN) detected",
      ok: probe.wan_type !== "",
      detail:
        probe.wan_type !== ""
          ? `Detected WAN mode: ${wanTypeLabel(probe.wan_type)}.`
          : "No WAN interface is configured in the stored settings.",
    },
  ];
  if (probe.mode === "adopt") {
    rows.push({
      key: "backup",
      label: "Verified backup present",
      ok: probe.backup_verified,
      detail: probe.backup_verified
        ? "A verified backup is stored before replacing this router."
        : "Replacing a router in use is blocked until a verified backup exists.",
    });
  }
  return rows;
}

export function wanTypeLabel(wan: string): string {
  switch (wan) {
    case "pppoe":
      return "PPPoE";
    case "static":
      return "Fixed";
    default:
      return "Automatic";
  }
}

export function buildRouterPlanAnswers(input: {
  wanType: "dhcp" | "pppoe" | "static";
  wanUsername: string;
  address: string;
  lanNetmask: string;
  dhcpStart: string;
  dhcpLimit: string;
  name: string;
  country: string;
  ssid: string;
  hasRadios: boolean;
  adoptHasWifi: boolean;
  timezone: string;
  zoneName: string;
  cpuCores?: number;
  sqmChosen: boolean;
}): RouterSetupAnswers {
  const answers: RouterSetupAnswers = {
    wan_type: input.wanType,
    address: input.address.trim(),
    lan_netmask: input.lanNetmask.trim(),
    dhcp_start: input.dhcpStart.trim(),
    dhcp_limit: input.dhcpLimit.trim(),
    name: input.name.trim(),
    timezone: input.timezone,
    zone_name: input.zoneName,
    sqm_chosen: input.sqmChosen,
  };
  if (input.cpuCores && input.cpuCores > 0) answers.cpu_cores = input.cpuCores;
  if (input.wanType === "pppoe") answers.wan_username = input.wanUsername.trim();
  if (input.hasRadios && !input.adoptHasWifi) {
    if (input.country.trim()) answers.country = input.country.trim().toUpperCase();
    if (input.ssid.trim()) answers.ssid = input.ssid.trim();
  }
  return answers;
}

export function summarizePlanGroup(group: string, items: SetupItem[]): string {
  const lower = group.toLowerCase();
  if (lower.includes("internet")) {
    const sealed = items.some((i) => i.sealed);
    return sealed
      ? "Configures your internet connection and applies the login password through the sealed path."
      : "Sets how the router gets its internet connection.";
  }
  if (lower.includes("home network")) {
    return "Sets the router's home address, subnet size, and the addresses handed out to devices.";
  }
  if (lower.includes("speed")) {
    return "Adjusts packet handling across processor cores and fast routing to match your choices.";
  }
  if (lower.includes("radio")) {
    return "Sets legal country rules, switches the radio on, and chooses quiet non-radar channels.";
  }
  if (lower.includes("wi-fi network")) {
    return "Turns on your WPA2 Wi-Fi network and protects it with a password shown once at apply time.";
  }
  if (lower.includes("system")) {
    return "Sets the router's name and time zone so logs and schedules match your clock.";
  }
  return `Updates ${items.length} setting${items.length === 1 ? "" : "s"} in ${group}.`;
}

export function canApplyRouterSetup(input: {
  plan: { mode: "fresh" | "adopt"; items: SetupItem[]; needs: string[]; blocked: string[] } | null;
  probe: RouterSetupProbe | null;
  off: Record<string, boolean>;
  ackDisruption: boolean;
  confirmName: string;
  deviceName: string;
}): {
  allowed: boolean;
  reasons: string[];
  activeCount: number;
  droppedWifiSections: string[];
} {
  const reasons: string[] = [];
  if (!input.plan) {
    return {
      allowed: false,
      reasons: ["Plan is not loaded yet."],
      activeCount: 0,
      droppedWifiSections: [],
    };
  }
  const active = input.plan.items.filter((it) => !input.off[it.key]);
  const droppedWifiSections = input.plan.items
    .filter((it) => it.key.startsWith("wireless.") && it.key.endsWith(".key") && input.off[it.key])
    .map((it) => it.group);
  for (const b of input.plan.blocked) reasons.push(b);
  if (input.plan.needs.length > 0) {
    reasons.push("Still needed: " + input.plan.needs.join(", "));
  }
  const isReplace = input.plan.mode === "adopt" || input.probe?.mode === "adopt";
  const backupVerified = input.probe?.backup_verified === true;
  if (isReplace && !backupVerified) {
    reasons.push("Replacing an existing router requires a verified backup first.");
  }
  if (input.confirmName !== input.deviceName) {
    reasons.push(`Type ${input.deviceName} exactly to confirm.`);
  }
  if (!input.ackDisruption) {
    reasons.push("Tick the restart confirmation before applying.");
  }
  if (active.length === 0 && isReplace) {
    reasons.push("No changes are ticked.");
  }
  return {
    allowed: reasons.length === 0,
    reasons,
    activeCount: active.length,
    droppedWifiSections,
  };
}

export function resumeRouterSetupStep(runs: SetupRunRecord[]): {
  step: number;
  run: SetupRunRecord | null;
} {
  if (!runs || runs.length === 0) return { step: 1, run: null };
  const latest = runs[0];
  if (latest.status === "applying") return { step: 6, run: latest };
  if (latest.status === "done" || latest.status === "partial" || latest.status === "failed") {
    return { step: 7, run: latest };
  }
  return { step: 1, run: null };
}

/** True unless the run stopped at a step that is not the internet step. */
export function setupFailedAtInternet(run: SetupRunRecord | null): boolean {
  const failed = run?.stages?.find((st) => st.status === "failed");
  return !failed || failed.name === "Internet and home network";
}

export function routerSetupResultState(
  run: SetupRunRecord | null,
  wanCheck: WanCheckState,
): RouterResultKind {
  if (!run || run.status === "failed") return "failed";
  if (wanCheck.phase === "idle" || wanCheck.phase === "running") return "checking";
  if (wanCheck.phase === "error") return "internet_not_up";
  if (run.status === "done" && wanCheck.run.verdict?.code === "internet_ok") return "all_good";
  return "internet_not_up";
}

export function findRestorableBackup(
  backups: DeviceBackup[],
  run?: SetupRunRecord | null,
): DeviceBackup | null {
  const restorable = backups.filter((b) => !b.cannot_restore);
  if (restorable.length === 0) return null;
  if (run?.created_at) {
    const runAt = Date.parse(run.created_at);
    const before = restorable.find((b) => Date.parse(b.captured_at) <= runAt + 10_000);
    if (before) return before;
  }
  return restorable[0];
}

export function secretStageActive(
  run: SetupRunRecord | null,
  stageName: string,
  secretValue: string,
): boolean {
  if (!secretValue || !run || run.status === "applying" || run.status === "failed") return false;
  const stage = run.stages?.find((s) => s.name === stageName);
  if (!stage) return true;
  return stage.status !== "failed" && stage.status !== "skipped";
}
