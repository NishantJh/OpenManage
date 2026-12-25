import type {
  ConfigBatchItem,
  ConfigChangeBatchRecord,
  DeviceSettings,
  PendingSectionOp,
  SettingField,
} from "../types";
import type { SubStepState } from "../components/ui";

export function deviceFromPath(): string {
  const match = window.location.pathname.match(/^\/settings\/([^/]+)\/?$/);
  if (!match) return "";
  try {
    return decodeURIComponent(match[1]);
  } catch {
    return match[1];
  }
}

export function pageFromQuery(): string {
  return new URLSearchParams(window.location.search).get("page") ?? "";
}

export const friendly: Record<string, string> = {
  psk2: "WPA2",
  psk: "WPA",
  sae: "WPA3",
  "sae-mixed": "WPA2/WPA3 mixed",
  owe: "Open encrypted (OWE)",
  HT20: "20 MHz",
  HT40: "40 MHz",
  VHT20: "20 MHz",
  VHT40: "40 MHz",
  VHT80: "80 MHz",
  VHT160: "160 MHz",
  HE20: "20 MHz",
  HE40: "40 MHz",
  HE80: "80 MHz",
  HE160: "160 MHz",
  static: "Fixed address",
  dhcp: "Automatic (DHCP)",
  pppoe: "PPPoE (internet login)",
  auto: "Automatic",
};

export const nice = (v: string) => friendly[v] ?? v;

// niceValue is the plain value for one option. "none" means "open, no password" only for
// Wi-Fi encryption; on other options (SQM link layer) it is simply "None".
// Options whose 0/1 is a switch. Anything else keeps its number (metric, keep-alive).
const switchOptions = new Set([
  "enabled",
  "enable_upnp",
  "enable_natpmp",
  "log_output",
  "secure_mode",
  "use_stun",
  "route_allowed_ips",
  "masq",
  "mtu_fix",
  "drop_invalid",
  "syn_flood",
  "synflood_protect",
  "peerdns",
  "defaultroute",
  "force",
  "ipv6",
  "delegate",
  "default",
]);

export function niceValue(option: string, value: string): string {
  if (option === "disabled" && (value === "0" || value === "1"))
    return value === "1" ? "Yes" : "No";
  if (switchOptions.has(option) && (value === "0" || value === "1"))
    return value === "1" ? "On" : "Off";
  if (value === "none") return option === "encryption" ? "Open (no password)" : "None";
  return nice(value);
}

// changeValue reads the option from a batch change's setting key, so the same value can read
// differently on different options.
export function changeValue(change: Pick<ConfigBatchItem, "setting">, value: string): string {
  const option = change.setting.split(".").pop() ?? "";
  return niceValue(option, value);
}

// Network labels from the API start with the raw UCI section ("lan protocol"); show "LAN: Protocol".
export const sectionNames: Record<string, string> = {
  lan: "LAN",
  wan: "Internet (WAN)",
  wan6: "Internet (WAN, IPv6)",
  guest: "Guest",
  loopback: "Loopback",
};

export function niceLabel(l: string): string {
  const m = /^([a-z][a-z0-9_]*) (.+)$/.exec(l);
  if (!m) return l;
  const rest = m[2];
  return (
    (sectionNames[m[1]] ?? m[1].charAt(0).toUpperCase() + m[1].slice(1)) +
    ": " +
    rest.charAt(0).toUpperCase() +
    rest.slice(1)
  );
}

// changeLabel is the plain line for one change in the history table. A Wi-Fi on/off change
// reads as a sentence, not "Wi-Fi 1 → 0"; other changes keep their plain label.
export function changeLabel(
  change: Pick<ConfigBatchItem, "setting" | "label" | "old_value" | "new_value">,
): string {
  if (change.setting.endsWith(".disabled")) {
    if (change.new_value === "0" && change.old_value !== "0") return "Wi-Fi turned on";
    if (change.new_value === "1" && change.old_value !== "1") return "Wi-Fi turned off";
    return "Wi-Fi changed";
  }
  return niceLabel(change.label);
}

// changeValues is the old → new line for the history table. A Wi-Fi on/off change already says
// what happened, so it shows no raw values; the review drawer keeps the raw values.
export function changeValues(
  change: Pick<ConfigBatchItem, "setting" | "old_value" | "new_value">,
): { old: string; next: string } | null {
  if (change.setting.endsWith(".disabled")) return null;
  return {
    old: changeValue(change, change.old_value || "(not set)"),
    next: changeValue(change, change.new_value || "(empty)"),
  };
}

// changeKey groups the per-radio copies of one Wi-Fi change. The radio section is the only
// part that differs, so the key uses the option and values, not the full setting.
export function changeKey(change: ConfigBatchItem): string {
  if (change.op) {
    return [
      change.op,
      change.config ?? "",
      change.section ?? "",
      change.section_type ?? "",
      change.setting,
    ].join("|");
  }
  const option = change.setting.split(".").pop() ?? change.setting;
  return [change.config ?? "", option, change.label, change.old_value, change.new_value].join("|");
}

// uniqueChanges keeps one row for the per-radio copies of the same change.
export function uniqueChanges(changes: ConfigBatchItem[]): ConfigBatchItem[] {
  const seen = new Set<string>();
  return changes.filter((change) => {
    const key = changeKey(change);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

export function boolOptionLabels(option: string): { value: string; label: string }[] {
  switch (option) {
    case "disabled":
      return [
        { value: "1", label: "Off" },
        { value: "0", label: "On" },
      ];
    case "ignore":
      return [
        { value: "1", label: "Off (do not serve)" },
        { value: "0", label: "On" },
      ];
    case "hidden":
      return [
        { value: "0", label: "Visible (broadcast name)" },
        { value: "1", label: "Hidden" },
      ];
    default:
      return [
        { value: "0", label: "Off" },
        { value: "1", label: "On" },
      ];
  }
}

export function formatFieldValue(
  field: Pick<SettingField, "kind" | "option">,
  value: string,
): string {
  if (!value) return "(not set)";
  if (field.kind === "bool") {
    const match = boolOptionLabels(field.option).find((o) => o.value === value);
    if (match) return match.label;
  }
  return niceValue(field.option, value);
}

// A catalog field names its section by position (@dropbear[0]), but a device may name that
// section (dropbear.main on OpenWrt 25.12). UCI counts every section of the type, named ones
// included, so @type[n] is the n-th section of that type in package order.
export function sectionForField(
  settings: DeviceSettings | null,
  field: Pick<SettingField, "config" | "section">,
) {
  const sections = settings?.packages[field.config]?.sections ?? [];
  const exact = sections.find((s) => s.name === field.section);
  if (exact) return exact;
  const m = /^@([A-Za-z0-9_-]+)\[(\d+)\]$/.exec(field.section);
  if (!m) return undefined;
  return sections.filter((s) => s.type === m[1])[Number(m[2])];
}

export function fieldValue(settings: DeviceSettings | null, field: SettingField): string {
  const section = sectionForField(settings, field);
  if (!section) return "Not on this device";
  const option = section.options.find((o) => o.name === field.option);
  if (field.secret || option?.secret) return "Hidden · secret value";
  if (!option) return "Not set";
  if (option.value === "") return "(empty)";
  return formatFieldValue(field, option.value ?? "");
}

export function rawFieldValue(settings: DeviceSettings, field: SettingField): string | null {
  const section = sectionForField(settings, field);
  if (!section) return null;
  const option = section.options.find((o) => o.name === field.option);
  if (option?.secret || field.secret) return null;
  return option?.value ?? "";
}

export const batchStatusTone: Record<
  ConfigChangeBatchRecord["status"],
  "ok" | "warn" | "bad" | "mute"
> = {
  previewed: "mute",
  applying: "warn",
  applied: "ok",
  rolled_back: "warn",
  failed: "bad",
  expired: "mute",
};

export const batchStatusText: Record<ConfigChangeBatchRecord["status"], string> = {
  previewed: "Previewed",
  applying: "Applying",
  applied: "Applied",
  rolled_back: "Rolled back",
  failed: "Failed",
  expired: "Expired",
};

export function isStaleConfigError(err: unknown): boolean {
  const status =
    typeof err === "object" && err !== null ? (err as { status?: number }).status : undefined;
  const msg = (err instanceof Error ? err.message : String(err ?? "")).toLowerCase();
  if (
    msg.includes("another configuration change") ||
    msg.includes("already been") ||
    msg.includes("is running")
  ) {
    return false;
  }
  // A 409 with its own reason ("a selected setting is not available on this device") is not a
  // stale page: show that reason. Only a bare 409 or a stale-page message asks for a reload.
  if (status === 409 && (msg === "" || msg === "conflict")) return true;
  return (
    msg.includes("changed since this page was loaded") ||
    msg.includes("changed on the device") ||
    msg.includes("refresh and review") ||
    msg.includes("stale")
  );
}

export type ApplyPhase = "idle" | "applying" | "applied" | "rolled_back" | "failed";

// reviewTitle is the drawer title. An undo counts the changes it will revert; a zero count is
// hidden instead of reading "Review 0 changes".
export function reviewTitle({
  applyPhase,
  preview,
  totalCount,
}: {
  applyPhase: ApplyPhase;
  preview: ConfigChangeBatchRecord | null;
  totalCount: number;
}): string {
  if (applyPhase === "applying") return "Applying changes";
  if (applyPhase === "applied") return "Changes kept";
  if (applyPhase === "rolled_back") return "Changes rolled back";
  if (preview?.undo_of) {
    const count = preview.changes.length;
    return count > 1 ? `Undo ${count} changes` : "Undo last change";
  }
  if (preview) return "Settings preview";
  if (totalCount > 0) return `Review ${totalCount} change${totalCount === 1 ? "" : "s"}`;
  return "Review changes";
}

export function applyProgressSteps(
  phase: Exclude<ApplyPhase, "idle">,
): { label: string; state: SubStepState }[] {
  const labels = ["Backup", "Sent", "Waiting", "Reachable", "Kept"] as const;
  if (phase === "applied") {
    return labels.map((label) => ({ label, state: "done" as SubStepState }));
  }
  if (phase === "applying") {
    return [
      { label: "Backup", state: "done" },
      { label: "Sent", state: "done" },
      { label: "Waiting", state: "current" },
      { label: "Reachable", state: "todo" },
      { label: "Kept", state: "todo" },
    ];
  }
  if (phase === "rolled_back") {
    return [
      { label: "Backup", state: "done" },
      { label: "Sent", state: "done" },
      { label: "Waiting", state: "done" },
      { label: "Reachable", state: "current" },
      { label: "Kept", state: "todo" },
    ];
  }
  return [
    { label: "Backup", state: "current" },
    { label: "Sent", state: "todo" },
    { label: "Waiting", state: "todo" },
    { label: "Reachable", state: "todo" },
    { label: "Kept", state: "todo" },
  ];
}

// Plain nouns for a UCI section type, so a review never shows "cfg03dc81" or "network.interface".
const sectionNouns: Record<string, string> = {
  zone: "firewall zone",
  forwarding: "zone forwarding",
  redirect: "port forward",
  rule: "firewall rule",
  interface: "network",
  device: "network device",
  route: "route",
  route6: "IPv6 route",
  host: "host",
  host_entry: "host name",
  domain: "host name",
  dnsmasq: "DNS and DHCP server",
  dhcp: "DHCP pool",
  "wifi-iface": "Wi-Fi network",
  "wifi-device": "radio",
  mount: "mount point",
  upnpd: "UPnP",
  service: "dynamic DNS entry",
  ipset: "IP set",
  wireguard_wg0: "WireGuard peer",
};

const mwan3SectionNouns: Record<string, string> = {
  interface: "internet connection",
  member: "line entry",
  policy: "way to use the lines",
  rule: "rule",
};

export function sectionNoun(sectionType: string | undefined, config?: string): string {
  if (!sectionType) return "setting";
  if (config === "mwan3" && mwan3SectionNouns[sectionType]) {
    return mwan3SectionNouns[sectionType];
  }
  if (sectionType.startsWith("wireguard_")) return "WireGuard peer";
  return sectionNouns[sectionType] ?? sectionType.replace(/[_-]/g, " ");
}

// The name a person gave a section, never its generated id.
export function sectionDisplayName(
  c: Pick<ConfigBatchItem, "config" | "section" | "values" | "old_values" | "section_type">,
): string {
  const src = { ...(c.values ?? {}), ...(c.old_values ?? {}) };
  const name =
    src.name ??
    src.ssid ??
    src.hostname ??
    src.label ??
    src.description ??
    (c.config === "mwan3" ? (c.section ?? "") : "");
  return /^cfg[0-9a-f]{6}$/i.test(name) ? "" : name;
}

// sectionTitle: "Edit firewall zone “wan”". A verb and a plain noun, no raw id or UCI type.
export function sectionTitle(
  c: Pick<
    ConfigBatchItem,
    "op" | "config" | "section" | "values" | "old_values" | "section_type" | "created_section"
  >,
  past = false,
): string {
  const verbs: Record<string, [string, string]> = {
    add_section: ["Add", "Added"],
    edit_section: ["Edit", "Edited"],
    delete_section: ["Delete", "Removed"],
    reorder: ["Reorder", "Reordered"],
  };
  const [now, done] = verbs[c.op ?? ""] ?? ["Change", "Changed"];
  const baseNoun = sectionNoun(c.section_type, c.config);
  const noun = c.op === "reorder" ? baseNoun + "s" : baseNoun;
  const name = c.op === "reorder" ? "" : sectionDisplayName(c);
  return `${past ? done : now} ${noun}${name ? ` “${name}”` : ""}`;
}

function optionName(key: string): string {
  const text = key.replace(/_/g, " ");
  return text.charAt(0).toUpperCase() + text.slice(1);
}

const NUMERIC_OPTION_KEYS = new Set([
  "metric",
  "weight",
  "reliability",
  "count",
  "timeout",
  "interval",
  "down",
  "up",
  "size",
  "max_ttl",
  "mtu",
  "port",
  "src_port",
  "dest_port",
  "vlan",
  "priority",
  "limit",
  "channel",
  "txpower",
]);

function plainOptionValue(key: string, value: string | undefined): string {
  if (value === undefined || value === "") return "(not set)";
  if (!NUMERIC_OPTION_KEYS.has(key)) {
    const flag = key === "disabled" ? ["No", "Yes"] : ["Off", "On"];
    if (value === "0") return flag[0];
    if (value === "1") return flag[1];
  }
  return nice(value.replace(/\n/g, " ").replace(/,/g, " ").replace(/\s+/g, " ").trim());
}

// sectionOpCausesReconnect mirrors the server's clientsReconnect check so the reconnect
// acknowledge tick is shown before the first Preview click instead of after a 400.
export function sectionOpCausesReconnect(
  op: Pick<PendingSectionOp, "op" | "config" | "section" | "section_type" | "values">,
): boolean {
  if (op.config === "network") {
    if (op.section_type === "device") {
      if (op.op === "add_section" && !(op.values?.ports ?? "").trim()) return false;
      return true;
    }
    if (op.section_type === "interface") {
      const sec = (op.section ?? "").toLowerCase();
      if (sec.startsWith("wan")) return false;
      if (op.op === "delete_section" || op.op === "add_section") return true;
      const keys = Object.keys(op.values ?? {});
      return keys.some((k) =>
        ["ipaddr", "netmask", "device", "disabled", "proto", "mtu"].includes(k),
      );
    }
  }
  if (op.config === "wireless" && op.section_type === "wifi-iface") {
    return true;
  }
  return false;
}

// changedOptions lists only the options an edit changes, as "Name: old → new". Untouched
// options, defaults the dialog resends and a comma versus space list are not shown.
export function changedOptions(c: Pick<ConfigBatchItem, "op" | "values" | "old_values">): string[] {
  const hide = (k: string) => k === "name" && c.op !== "add_section";
  if (c.op === "edit_section") {
    const oldV = c.old_values ?? {};
    const newV = c.values ?? {};
    const out: string[] = [];
    for (const k of Object.keys(newV).sort()) {
      if (hide(k)) continue;
      const before = plainOptionValue(k, oldV[k]);
      const after = plainOptionValue(k, newV[k]);
      if (before !== after) out.push(`${optionName(k)}: ${before} → ${after}`);
    }
    return out;
  }
  if (c.op === "add_section" || c.op === "delete_section") {
    const v = c.values ?? {};
    return Object.keys(v)
      .sort()
      .filter((k) => !hide(k) && v[k] !== "")
      .map((k) => `${optionName(k)}: ${plainOptionValue(k, v[k])}`);
  }
  return [];
}
