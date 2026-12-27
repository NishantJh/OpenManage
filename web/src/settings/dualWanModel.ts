import type { DeviceSettings, DeviceSettingsSection, PendingSectionOp } from "../types";

// Dual WAN (plan.md 29, docs/dev/design/dual-wan.md). Pure helpers: they read the stored device
// configuration and build the section changes for the basket. Nothing here talks to a device.

export type WanMode = "failover" | "balance";

export const TRACK_IPS = "1.1.1.1 9.9.9.9 8.8.8.8";
const NOT_INTERNET = new Set(["lan", "loopback", "globals", "guest"]);

function opt(s: DeviceSettingsSection, name: string): string {
  return s.options.find((o) => o.name === name)?.value ?? "";
}

function words(v: string): string[] {
  return v.split(/\s+/).filter(Boolean);
}

function sections(settings: DeviceSettings | null | undefined, pkg: string, type: string) {
  return (settings?.packages?.[pkg]?.sections ?? []).filter((s) => s.type === type);
}

// wanLines lists the networks that look like an internet connection: a network in a masquerading
// firewall zone, or one named wan-something, with a protocol that gets an address.
export function wanLines(settings: DeviceSettings | null | undefined): string[] {
  const masq = new Set<string>();
  for (const z of sections(settings, "firewall", "zone")) {
    if (opt(z, "masq") === "1") words(opt(z, "network")).forEach((n) => masq.add(n));
  }
  const out: string[] = [];
  for (const n of sections(settings, "network", "interface")) {
    const proto = opt(n, "proto");
    if (NOT_INTERNET.has(n.name) || !["dhcp", "pppoe", "static"].includes(proto)) continue;
    if (masq.has(n.name) || /^wan/i.test(n.name)) out.push(n.name);
  }
  return out;
}

export type LineOrderEntry = {
  name: string;
  rank: number;
  share: number;
  role: "Primary" | "Standby" | "Shared";
};

// lineOrder reads the mwan3 policy members in rank order. A failover policy gives the first
// line 100% and the rest 0%; a balanced policy splits the share by member weight.
export function lineOrder(settings: DeviceSettings | null | undefined): LineOrderEntry[] {
  const members = sections(settings, "mwan3", "member");
  const policies = sections(settings, "mwan3", "policy");
  const rules = sections(settings, "mwan3", "rule");
  const rule =
    rules.find((r) => r.name === "default_rule_v4") ?? rules.find((r) => opt(r, "use_policy"));
  const policyName = rule ? opt(rule, "use_policy") : "";
  const policy =
    policies.find((p) => p.name === policyName) ??
    policies.find((p) => p.name.startsWith("om_")) ??
    policies[0];
  const memberNames = policy ? words(opt(policy, "use_member")) : [];
  const ordered = memberNames
    .map((name, i) => {
      const m = members.find((x) => x.name === name);
      const iface = m ? opt(m, "interface") : name;
      const metric = Number(m ? opt(m, "metric") : "") || i + 1;
      const weight = Number(m ? opt(m, "weight") : "") || 1;
      return { name: iface, metric, weight, order: i };
    })
    .filter((x) => x.name);
  const list =
    ordered.length > 0
      ? ordered
      : wanLines(settings).map((name, i) => ({ name, metric: i + 1, weight: 1, order: i }));
  list.sort((a, b) => a.metric - b.metric || a.order - b.order);
  const totalWeight = list.reduce((sum, x) => sum + x.weight, 0) || 1;
  const balanced = list.length > 1 && list.every((x) => x.metric === list[0].metric);
  return list.map((x, i) => ({
    name: x.name,
    rank: i + 1,
    share: balanced ? Math.round((x.weight / totalWeight) * 100) : i === 0 ? 100 : 0,
    role: balanced ? "Shared" : i === 0 ? "Primary" : "Standby",
  }));
}

export type FreePort = { port: string; bridgeId: string; bridgeName: string; ports: string[] };

// freePorts lists ports of the LAN bridge that could be turned into an internet port. Whether a
// cable is plugged in is not known here: the card says so and asks first.
export function freePorts(settings: DeviceSettings | null | undefined): FreePort[] {
  const out: FreePort[] = [];
  for (const d of sections(settings, "network", "device")) {
    if (opt(d, "type") !== "bridge" || opt(d, "name") !== "br-lan") continue;
    const ports = words(opt(d, "ports"));
    if (ports.length < 2) continue; // never take the last port of the bridge
    for (const p of ports)
      out.push({ port: p, bridgeId: d.name, bridgeName: opt(d, "name"), ports });
  }
  return out;
}

export function mwan3Present(settings: DeviceSettings | null | undefined): boolean {
  return Boolean(settings?.packages?.mwan3);
}

const STOCK_IFACES = new Set(["wan", "wan6", "wanb", "wanb6"]);
const STOCK_UNUSED_IFACES = new Set(["wan6", "wanb", "wanb6"]);
const STOCK_POLICIES = new Set(["wan_only", "wanb_only", "balanced", "wan_wanb", "wanb_wan"]);
const STOCK_TRACK_IPS = new Set([
  "8.8.4.4",
  "8.8.8.8",
  "208.67.222.222",
  "208.67.220.220",
  "2606:4700:4700::1111",
  "2606:4700:4700::1001",
  "2001:4860:4860::8844",
  "2001:4860:4860::8888",
  "2620:0:ccd::2",
  "2620:0:ccc::2",
]);

// handEdited says the device's mwan3 file is not the stock one and not ours: it has a connection
// beyond the stock names, or a stock-named connection whose track_ip or reliability was customised.
export function handEdited(settings: DeviceSettings | null | undefined): boolean {
  return sections(settings, "mwan3", "interface").some((s) => {
    if (opt(s, "om_managed") === "1") return false;
    if (!STOCK_IFACES.has(s.name)) return true;
    const trackers = words(opt(s, "track_ip"));
    if (trackers.some((ip) => !STOCK_TRACK_IPS.has(ip))) return true;
    const rel = opt(s, "reliability").trim();
    if (rel !== "" && rel !== "2") return true;
    return false;
  });
}

// isUnusedMwan3StockSection reports whether a mwan3 section is an unused OpenWrt stock leftover
// (wan6, wanb, wanb6, stock policies, stock members for missing interfaces, default_rule_v6) that
// would clutter Expert lists when not used by this device.
export function isUnusedMwan3StockSection(
  settings: DeviceSettings | null | undefined,
  type: string,
  sec: DeviceSettingsSection,
): boolean {
  if (opt(sec, "om_managed") === "1" || sec.name.startsWith("om_")) return false;
  const activeLines = new Set(wanLines(settings));
  if (type === "interface") {
    return STOCK_UNUSED_IFACES.has(sec.name) && !activeLines.has(sec.name);
  }
  if (type === "member") {
    const iface = opt(sec, "interface");
    return (
      /^(wan6?|wanb6?)_m\d+_w\d+$/.test(sec.name) &&
      (STOCK_UNUSED_IFACES.has(iface) || !activeLines.has(iface))
    );
  }
  if (type === "policy") {
    if (!STOCK_POLICIES.has(sec.name) || handEdited(settings)) return false;
    const usedByRule = sections(settings, "mwan3", "rule").some(
      (r) => opt(r, "use_policy") === sec.name,
    );
    return !usedByRule;
  }
  if (type === "rule") {
    return sec.name === "default_rule_v6" && !activeLines.has("wan6") && !activeLines.has("wanb6");
  }
  return false;
}

// changedValues keeps only the values that differ from the live section (lists compare by their
// entries). An edit with nothing left is dropped: the server refuses a change that changes nothing.
function changedValues(live: DeviceSettingsSection | undefined, want: Record<string, string>) {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(want)) {
    const cur = live ? opt(live, k) : "";
    if (words(cur).join(" ") !== words(v).join(" ")) out[k] = v;
  }
  return out;
}

let seq = 0;
function opId(kind: string, what: string): string {
  seq += 1;
  return `${kind}:mwan3.${what}:${Date.now()}:${seq}`;
}

export type DualWanPlan = {
  primary: string;
  backup: string;
  mode: WanMode;
  // Set when the backup line is a LAN bridge port that must first become its own network.
  newPort?: FreePort;
  newProto?: "dhcp" | "pppoe";
  // PPPoE account name. The password is a secret: it is set after apply, in Device secrets.
  newUsername?: string;
  settings: DeviceSettings;
};

const IFACE_VALUES: Record<string, string> = {
  enabled: "1",
  family: "ipv4",
  track_ip: TRACK_IPS,
  reliability: "2",
  count: "1",
  timeout: "2",
  interval: "5",
  down: "3",
  up: "3",
};

// buildDualWanOps returns the basket changes for a failover or balanced pair. Existing sections
// are edited (only the values that differ), missing ones added, so running it twice, or switching
// from backup to both, never makes duplicates or an edit that changes nothing.
export function buildDualWanOps(p: DualWanPlan): PendingSectionOp[] {
  const ops: PendingSectionOp[] = [];
  const s = p.settings;
  const find = (pkg: string, type: string, name: string) =>
    sections(s, pkg, type).find((x) => x.name === name);
  // put adds a section, or edits the live one with only the values that differ.
  const put = (
    config: string,
    type: string,
    name: string,
    values: Record<string, string>,
    summary: string,
  ) => {
    const live = find(config, type, name);
    if (!live) {
      ops.push({
        id: opId("add", `${config}.${type}.${name}`),
        op: "add_section",
        config,
        section: name,
        section_type: type,
        values,
        summary,
      });
      return;
    }
    const diff = changedValues(live, values);
    if (Object.keys(diff).length === 0) return;
    ops.push({
      id: opId("edit", `${config}.${type}.${name}`),
      op: "edit_section",
      config,
      section: name,
      section_type: type,
      values: diff,
      summary,
    });
  };

  // Two default routes at the same metric make netifd drop one, and mwan3 then marks a line
  // offline. Each internet line gets its own route priority (docs/dev/design/dual-wan.md).
  const primaryNet = find("network", "interface", p.primary);
  const primaryMetric = Number(primaryNet ? opt(primaryNet, "metric") : "") || 10;
  const backupNet = find("network", "interface", p.backup);
  const backupHave = Number(backupNet ? opt(backupNet, "metric") : "") || 0;
  const backupMetric =
    backupHave > 0 && backupHave !== primaryMetric ? backupHave : primaryMetric + 10;

  if (p.newPort) {
    const left = p.newPort.ports.filter((x) => x !== p.newPort!.port).join(" ");
    put(
      "network",
      "device",
      p.newPort.bridgeId,
      { ports: left },
      `Take port ${p.newPort.port} out of the home network`,
    );
    put(
      "network",
      "interface",
      p.backup,
      {
        proto: p.newProto ?? "dhcp",
        device: p.newPort.port,
        metric: String(backupMetric),
        ...(p.newProto === "pppoe" && p.newUsername ? { username: p.newUsername } : {}),
      },
      `Add internet connection “${p.backup}” on port ${p.newPort.port}`,
    );
    const zone = sections(s, "firewall", "zone").find(
      (z) => opt(z, "masq") === "1" || words(opt(z, "network")).includes(p.primary),
    );
    if (zone) {
      put(
        "firewall",
        "zone",
        zone.name,
        { network: [...words(opt(zone, "network")), p.backup].join(" ") },
        `Put “${p.backup}” in the internet firewall zone`,
      );
    }
  } else if (backupNet) {
    put(
      "network",
      "interface",
      p.backup,
      { metric: String(backupMetric) },
      `Give “${p.backup}” its own route priority`,
    );
  }
  if (primaryNet) {
    put(
      "network",
      "interface",
      p.primary,
      { metric: String(primaryMetric) },
      `Give “${p.primary}” its own route priority`,
    );
  }

  for (const name of [p.primary, p.backup]) {
    put(
      "mwan3",
      "interface",
      name,
      { ...IFACE_VALUES, om_managed: "1" },
      `Watch internet connection “${name}”`,
    );
  }
  const m = (name: string, iface: string, metric: number) => ({ name, iface, metric });
  const members =
    p.mode === "failover"
      ? [m(`om_${p.primary}_m1_w1`, p.primary, 1), m(`om_${p.backup}_m2_w1`, p.backup, 2)]
      : [m(`om_${p.primary}_m1_w1`, p.primary, 1), m(`om_${p.backup}_m1_w1`, p.backup, 1)];
  for (const x of members) {
    put(
      "mwan3",
      "member",
      x.name,
      { interface: x.iface, metric: String(x.metric), weight: "1" },
      `Rank “${x.iface}” ${x.metric === 1 ? "first" : "as backup"}`,
    );
  }
  const policy = p.mode === "failover" ? "om_failover" : "om_balanced";
  put(
    "mwan3",
    "policy",
    policy,
    { use_member: members.map((x) => x.name).join(" "), last_resort: "unreachable" },
    p.mode === "failover" ? "Use the backup only when the first line is down" : "Use both lines",
  );
  const stockRules: [string, Record<string, string>][] = [
    ["default_rule_v4", { dest_ip: "0.0.0.0/0", family: "ipv4" }],
    ["https", { sticky: "1", dest_port: "443", proto: "tcp" }],
  ];
  for (const [name, extra] of stockRules) {
    const exists = Boolean(find("mwan3", "rule", name));
    put(
      "mwan3",
      "rule",
      name,
      exists ? { use_policy: policy } : { ...extra, use_policy: policy },
      `Send ${name === "https" ? "web (HTTPS) traffic" : "all other traffic"} by this plan`,
    );
  }
  // On first write of a stock mwan3 file, remove unused stock leftovers (wan6, wanb, wanb6,
  // stock policies, default_rule_v6) so no unreachable entries remain (docs/dev/design/dual-wan.md).
  const hasOmPolicy = sections(s, "mwan3", "policy").some((x) => x.name.startsWith("om_"));
  if (!hasOmPolicy && !handEdited(s)) {
    const keep = new Set([p.primary, p.backup]);
    const del = (type: string, name: string, summary: string) => {
      ops.push({
        id: opId("del", `mwan3.${type}.${name}`),
        op: "delete_section",
        config: "mwan3",
        section: name,
        section_type: type,
        summary,
      });
    };
    for (const sec of sections(s, "mwan3", "interface")) {
      if (
        !keep.has(sec.name) &&
        STOCK_UNUSED_IFACES.has(sec.name) &&
        opt(sec, "om_managed") !== "1"
      ) {
        del("interface", sec.name, `Remove unused stock connection “${sec.name}”`);
      }
    }
    for (const sec of sections(s, "mwan3", "policy")) {
      if (STOCK_POLICIES.has(sec.name)) {
        del("policy", sec.name, `Remove unused stock policy “${sec.name}”`);
      }
    }
    for (const sec of sections(s, "mwan3", "rule")) {
      if (sec.name === "default_rule_v6" && !keep.has("wan6") && !keep.has("wanb6")) {
        del("rule", sec.name, "Remove unused stock IPv6 rule");
      }
    }
  }
  return ops;
}

// planLabel is the plain sentence the card shows for a pair.
export function planLabel(mode: WanMode, primary: string, backup: string): string {
  return mode === "failover"
    ? `“${primary}” is used. If it stops working, “${backup}” takes over.`
    : `Traffic is shared between “${primary}” and “${backup}”.`;
}

// The one plain name for each internet line, by its place in the order. The OpenWrt network
// name is shown inside Fine-tune only.
export function lineNames(order: LineOrderEntry[], lines: string[]): Map<string, string> {
  const balanced = order.length > 1 && order.every((x) => x.role === "Shared");
  const out = new Map<string, string>();
  [...order.map((x) => x.name), ...lines].forEach((name) => {
    if (out.has(name)) return;
    const n = out.size + 1;
    out.set(
      name,
      balanced ? `Line ${n}` : n === 1 ? "Main line" : n === 2 ? "Backup line" : `Line ${n}`,
    );
  });
  return out;
}
