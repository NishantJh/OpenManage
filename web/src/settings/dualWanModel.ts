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

// handEdited says the device's mwan3 file is not the stock one and not ours: it has a policy
// or member that OpenManage did not write and a connection beyond the stock names.
export function handEdited(settings: DeviceSettings | null | undefined): boolean {
  const stock = new Set(["wan", "wan6", "wanb", "wanb6"]);
  const userIface = sections(settings, "mwan3", "interface").some(
    (s) => !stock.has(s.name) && opt(s, "om_managed") !== "1",
  );
  return userIface;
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
  return ops;
}

// planLabel is the plain sentence the card shows for a pair.
export function planLabel(mode: WanMode, primary: string, backup: string): string {
  return mode === "failover"
    ? `“${primary}” is used. If it stops working, “${backup}” takes over.`
    : `Traffic is shared between “${primary}” and “${backup}”.`;
}
