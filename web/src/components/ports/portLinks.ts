import type { ConnectionLink, NetworkDevice, NetworkSwitch } from "../../types";

// What the stored topology knows about one port, beyond the usage counters: whether the cable
// has link and at what speed (read from /sys/class/net), and which switches or devices the saved
// connections put behind it. The device page reads this from the store, never from the device.
export type PortInfo = { up: boolean; speedMbps?: number; behind: string[] };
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
  for (const p of [...mine.ports, ...(mine.wan_ports ?? [])]) {
    if (!p.present && !p.up) continue;
    out.set(key(p.name), { up: p.up, speedMbps: p.up ? p.speed_mbps : undefined, behind: [] });
  }
  const switchName = new Map(switches.map((s) => [s.id, s.name]));
  const deviceName = new Map(devices.map((d) => [d.device_id, d.device_name]));
  for (const l of links) {
    if (l.child_kind === "client" || l.parent_kind !== "device" || l.parent_id !== deviceId)
      continue;
    if (!l.parent_port) continue;
    const name =
      l.child_kind === "switch" ? switchName.get(l.child_id) : deviceName.get(l.child_id);
    if (!name) continue;
    const info = out.get(key(l.parent_port)) ?? { up: true, behind: [] };
    // A saved connection on a port means a cable is there, even if the link read is older.
    info.behind = [...info.behind, name];
    out.set(key(l.parent_port), info);
  }
  return out;
}

export const portInfoFor = (map: PortInfoMap | undefined, name: string) => map?.get(key(name));
