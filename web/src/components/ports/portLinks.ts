import type { ConnectionLink, NetworkDevice, NetworkSwitch, UsageInterface } from "../../types";

// What the stored topology knows about one port, beyond the usage counters: whether the cable
// has link and at what speed (read from /sys/class/net), and which switches or devices the saved
// connections put behind it. The device page reads this from the store, never from the device.
// lan is true for a physical Ethernet port of the bridge (not WAN, radio or CPU conduit).
export type PortInfo = { up: boolean; speedMbps?: number; behind: string[]; lan?: boolean };
export type PortInfoMap = Map<string, PortInfo>;

const key = (name: string) => name.trim().toLowerCase();

export function buildPortInfo(
  deviceId: string,
  topology: NetworkDevice[],
  links: ConnectionLink[],
  switches: NetworkSwitch[],
  devices: NetworkDevice[] = topology,
): PortInfoMap {
  const out: PortInfoMap = new Map();
  const mine = topology.find((d) => d.device_id === deviceId);
  if (!mine) return out;
  const wan = new Set((mine.wan_ports ?? []).map((p) => key(p.name)));
  for (const p of [...mine.ports, ...(mine.wan_ports ?? [])]) {
    if (!p.present && !p.up) continue;
    out.set(key(p.name), {
      up: p.up,
      speedMbps: p.up ? p.speed_mbps : undefined,
      behind: [],
      lan: p.kind === "ethernet" && !wan.has(key(p.name)),
    });
  }
  const switchName = new Map(switches.map((s) => [s.id, s.name]));
  const deviceName = new Map(devices.map((d) => [d.device_id, d.device_name]));
  for (const l of links) {
    if (l.child_kind === "client" || l.parent_kind !== "device" || l.parent_id !== deviceId)
      continue;
    if (!l.parent_port) continue;
    const rawName =
      l.child_kind === "switch" ? switchName.get(l.child_id) : deviceName.get(l.child_id);
    if (!rawName) continue;
    const name = l.child_kind === "switch" ? "Switch · " + rawName : rawName;
    const info = out.get(key(l.parent_port)) ?? { up: true, behind: [] };
    // A saved connection on a port means a cable is there, even if the link read is older.
    info.behind = [...info.behind, name];
    out.set(key(l.parent_port), info);
  }
  return out;
}

export const portInfoFor = (map: PortInfoMap | undefined, name: string) => map?.get(key(name));

// An idle port has no usage row (no traffic is stored for it), so the stored link read adds a
// zero-traffic row for each Ethernet port the usage read lacks. That is how an unplugged port
// shows "No link" instead of disappearing. Returns the rows unchanged when there are none or no
// usage row exists to copy the device facts from.
export function withIdlePorts(rows: UsageInterface[], info: PortInfoMap): UsageInterface[] {
  const base = rows[0];
  if (!base) return rows;
  const have = new Set(rows.map((r) => key(r.name)));
  const extra: UsageInterface[] = [];
  for (const [name, p] of info) {
    if (!p.lan || have.has(name)) continue;
    extra.push({
      ...base,
      name,
      kind: "port",
      rx_bytes: 0,
      tx_bytes: 0,
      label: "",
      series: [],
      clients: [],
    });
  }
  return extra.length ? [...rows, ...extra] : rows;
}
