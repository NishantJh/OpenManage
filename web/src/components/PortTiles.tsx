import type { UsageInterface } from "../types";

// One physical port number from an interface name: lan2 -> 2, eth0.100 -> 0.
export function portNumber(name: string): string | undefined {
  const m = /(\d+)(?:\.\d+)*$/.exec(name);
  return m?.[1];
}

// "HomeWiFi · 5 GHz" -> SSID and band. A label without a band keeps the whole text as the SSID.
export function wifiParts(label: string | undefined) {
  if (!label) return { ssid: "WI-FI", band: "—" };
  const i = label.lastIndexOf(" · ");
  return i < 0
    ? { ssid: label, band: "—" }
    : { ssid: label.slice(0, i), band: label.slice(i + 3) || "—" };
}

// How many tiles the bay draws: every readable interface once, plus the stand-in uplink tile when
// an access point has no readable uplink row at all. A router's bridge row is not a port and is
// not counted; the physical row carrying the WAN is shown once, as the WAN tile.
// Older rows may still hold virtual interfaces until the next poll cleans them; never draw them
// as physical ports.
const virtualPort =
  /^(ifb|pppoe|ppp|tun|tap|wg|veth|docker|dummy|macvlan|ipvlan|sit|gre|ip6tnl|ip6gre|6in4|6to4|he-|ip6)/;

// Physical Ethernet rows: no radios, no WAN (its own tile), no bridge and no virtual interface.
export function physicalPorts(rows: UsageInterface[]): UsageInterface[] {
  return rows.filter(
    (r) =>
      r.kind !== "wifi" && r.kind !== "wan" && r.kind !== "bridge" && !virtualPort.test(r.name),
  );
}

export function portTileCount(rows: UsageInterface[]): number {
  if (rows.length === 0) return 0;
  const meta = rows[0];
  const isAP = !rows.some((r) => r.kind === "wan");
  if (!isAP) {
    const wanPorts = new Set(
      rows.filter((r) => r.kind === "wan").map((r) => meta.uplink_local_port || r.name),
    );
    let n = rows.filter(
      (r) => r.kind !== "bridge" && !(r.kind === "port" && virtualPort.test(r.name)),
    ).length;
    for (const r of rows)
      if (r.kind === "port" && !virtualPort.test(r.name) && wanPorts.has(r.name)) n--;
    return n;
  }
  const hasUplinkRow = rows.some(
    (r) =>
      (Boolean(meta.uplink_local_port) && r.name === meta.uplink_local_port) || r.kind === "bridge",
  );
  return rows.length + (hasUplinkRow ? 0 : 1);
}


