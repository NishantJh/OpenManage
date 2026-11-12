import type { KeyboardEvent } from "react";
import { Cable, EthernetPort, Wifi } from "lucide-react";
import type { UsageInterface } from "../types";
import { bytesText } from "./ui/format";

// One physical port number from an interface name: lan2 -> 2, eth0.100 -> 0.
export function portNumber(name: string): string | undefined {
  const m = /(\d+)(?:\.\d+)*$/.exec(name);
  return m?.[1];
}

// "HomeWiFi · 5 GHz" -> SSID and band. A label without a band keeps the whole text as the SSID.
export function wifiParts(label: string | undefined) {
  if (!label) return { ssid: "WI-FI", band: "—" };
  const i = label.lastIndexOf(" · ");
  return i < 0 ? { ssid: label, band: "—" } : { ssid: label.slice(0, i), band: label.slice(i + 3) || "—" };
}

const friendlyIface = (row: UsageInterface) => {
  if (row.label) return row.label;
  if (row.kind === "wifi") return "Wi-Fi";
  if (row.kind === "wan") return "Internet (WAN)";
  if (row.kind === "bridge") return row.name === "br-lan" ? "LAN bridge" : row.name.startsWith("br-") ? row.name.slice(3) + " bridge" : row.name;
  return row.name;
};

const uplinkLabel = (kind: string, name: string) => kind === "router" ? "Router" : kind === "switch" ? (name ? "Switch · " + name : "Switch") : "Uplink";

const clientsText = (row: UsageInterface) => {
  const n = row.clients?.length ?? 0;
  return n + (n === 1 ? " client" : " clients");
};

// One tile in the Radios and ports bay. Port notes are the port's name, so the note saved under
// Network -> Devices and ports is what this tile shows. Editable tiles open the note editor.
export function PortTile({ row, localPort, uplink, uplinkName, uplinkSub, onEdit }: { row: UsageInterface; localPort?: string; uplink?: boolean; uplinkName?: string; uplinkSub?: string; onEdit?: () => void }) {
  const live = (row.clients?.length ?? 0) > 0 || row.rx_bytes + row.tx_bytes > 0;
  const wifi = row.kind === "wifi";
  const parts = wifi ? wifiParts(row.label) : null;
  const number = row.kind === "wan" ? portNumber(localPort || row.name) : row.kind === "port" ? portNumber(row.name) : undefined;
  const name = uplink ? (uplinkName || friendlyIface(row)) : wifi ? parts!.band : row.kind === "wan" && localPort ? localPort : friendlyIface(row);
  const sub = uplink ? (uplinkSub || "not seen") : wifi || row.clients?.length ? clientsText(row) : bytesText(row.rx_bytes + row.tx_bytes);
  const label = uplink ? "UPLINK" : row.kind === "wan" ? "WAN" : wifi ? (row.label ? parts!.ssid : "") : "";
  const title = [row.name, row.label].filter(Boolean).join(" · ");
  const className = "usage-port" + (row.kind === "wan" ? " wan" : "") + (wifi ? " wifi" : "") + (uplink ? " uplink" : "") + (live ? "" : " idle") + (onEdit ? " editable" : "") + (label ? "" : " no-label");
  return <div className={className} title={onEdit ? `Edit the note for ${row.name}` : title}
    {...(onEdit ? {
      role: "button", tabIndex: 0, "aria-label": `Edit the note for ${row.name}`,
      onClick: onEdit,
      onKeyDown: (e: KeyboardEvent) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onEdit() } },
    } : {})}>
    <span className={"usage-led " + (live ? "on" : "idle")} />
    {number && <span className="usage-port-no" aria-hidden="true">{number}</span>}
    {wifi ? <Wifi size={18} /> : row.kind === "wan" ? <Cable size={18} /> : <EthernetPort size={18} />}
    {label && <small>{label}</small>}
    <em>{name}</em>
    <span className="usage-port-sub">{sub}</span>
  </div>;
}

// Where the uplink goes, from the wiring saved on the device page. The local port is part of the
// port tile, never a second tile.
const uplinkText = (meta?: UsageInterface, bridge?: UsageInterface) => {
  const local = meta?.uplink_local_port;
  const far = meta?.uplink_kind === "switch" ? (meta.uplink_name ? "Switch · " + meta.uplink_name : "Switch") : meta?.uplink_kind === "router" ? "Router" : "";
  const parts = [local, far].filter(Boolean);
  return parts.length ? parts.join(" → ") : bridge ? "LAN bridge" : "not seen";
};

// Only for an access point whose uplink port is not readable at all: without a row there is
// nothing to attach the uplink to, so one placeholder tile stands in for it.
function UplinkTile({ meta, bridge }: { meta?: UsageInterface; bridge?: UsageInterface }) {
  const live = Boolean(bridge) || meta?.uplink_kind !== "auto";
  return <div className="usage-port uplink">
    <span className={"usage-led " + (live ? "on" : "idle")} />
    <Cable size={18} />
    <small>UPLINK</small>
    <em>{bridge ? "LAN bridge" : meta ? uplinkLabel(meta.uplink_kind, meta.uplink_name) : "Not set"}</em>
    <span className="usage-port-sub">{uplinkText(meta, bridge)}</span>
  </div>;
}

// How many tiles the bay draws: every readable interface once, plus the stand-in uplink tile when
// an access point has no readable uplink row at all. A router's bridge row is not a port and is
// not counted; the physical row carrying the WAN is shown once, as the WAN tile.
// Older rows may still hold virtual interfaces until the next poll cleans them; never draw them
// as physical ports.
const virtualPort = /^(ifb|pppoe|ppp|tun|tap|wg|veth|docker|dummy|macvlan|ipvlan|sit|gre|ip6tnl|ip6gre|6in4|6to4|he-|ip6)/;

// Physical Ethernet rows: no radios, no WAN (its own tile), no bridge and no virtual interface.
export function physicalPorts(rows: UsageInterface[]): UsageInterface[] {
  return rows.filter(r => r.kind !== "wifi" && r.kind !== "wan" && r.kind !== "bridge" && !virtualPort.test(r.name));
}

export function portTileCount(rows: UsageInterface[]): number {
  if (rows.length === 0) return 0;
  const meta = rows[0];
  const isAP = !rows.some(r => r.kind === "wan");
  if (!isAP) {
    const wanPorts = new Set(rows.filter(r => r.kind === "wan").map(r => meta.uplink_local_port || r.name));
    let n = rows.filter(r => r.kind !== "bridge" && !(r.kind === "port" && virtualPort.test(r.name))).length;
    for (const r of rows) if (r.kind === "port" && !virtualPort.test(r.name) && wanPorts.has(r.name)) n--;
    return n;
  }
  const hasUplinkRow = rows.some(r => (Boolean(meta.uplink_local_port) && r.name === meta.uplink_local_port) || r.kind === "bridge");
  return rows.length + (hasUplinkRow ? 0 : 1);
}

// The widest row of tiles in the bay, so a card with more ports can grow horizontally instead of
// shrinking the tiles or wrapping them.
export function portGridColumns(rows: UsageInterface[]): number {
  const physical = physicalPorts(rows);
  const radios = rows.filter(r => r.kind === "wifi").length;
  const wan = rows.filter(r => r.kind === "wan");
  const isAP = wan.length === 0;
  const bridge = rows.find(r => r.kind === "bridge");
  const meta = rows[0];
  const portCount = meta?.port_count ?? 0;
  const uplinkRow = isAP ? rows.find(r => Boolean(meta?.uplink_local_port) && r.name === meta!.uplink_local_port) ?? bridge : undefined;
  const wanPorts = new Set(wan.map(r => meta?.uplink_local_port || r.name));
  const rest = physical.filter(r => r.name !== uplinkRow?.name && !(!isAP && wanPorts.has(r.name)));
  const ethernet = wan.length + rest.length;
  const uplink = (uplinkRow || isAP) ? 1 : 0;
  const unknown = Math.max(0, portCount - ethernet - uplink);
  return Math.max(ethernet + uplink + unknown, radios, 1);
}

// The bay itself: WAN, bridge, Ethernet ports, radios and placeholders for ports the device
// reports but OpenManage cannot read. Shared by Usage and the device page. On an access point the
// uplink is one of the Ethernet ports (or its bridge), so that row is labelled UPLINK in place
// instead of appearing twice.
export function PortsGrid({ rows, onEditPort }: { rows: UsageInterface[]; onEditPort?: (row: UsageInterface) => void }) {
  const physical = physicalPorts(rows);
  const radios = rows.filter(r => r.kind === "wifi");
  const wan = rows.filter(r => r.kind === "wan");
  const isAP = wan.length === 0;
  const bridge = rows.find(r => r.kind === "bridge");
  const meta = rows[0];
  const portCount = meta?.port_count ?? 0;
  const uplinkRow = isAP ? rows.find(r => Boolean(meta?.uplink_local_port) && r.name === meta!.uplink_local_port) ?? bridge : undefined;
  // A router's bridge row is not a physical port; the counters on the port rows already carry
  // its traffic. The WAN tile stands for the Ethernet port that carries it, so that port is not
  // drawn a second time.
  const wanPorts = new Set(wan.map(r => meta?.uplink_local_port || r.name));
  const rest = physical.filter(r => r.name !== uplinkRow?.name && !(!isAP && wanPorts.has(r.name)));
  const uplink = uplinkRow
    ? <PortTile key={uplinkRow.name} row={uplinkRow} uplink uplinkSub={uplinkText(meta, bridge)}
      uplinkName={uplinkRow.kind === "bridge" ? meta?.uplink_local_port || undefined : undefined}
      onEdit={onEditPort && uplinkRow.kind === "port" ? () => onEditPort(uplinkRow) : undefined} />
    : isAP ? <UplinkTile key="uplink" meta={meta} bridge={bridge} /> : null;
  const ethernet = [...wan, ...rest];
  const unknown = Math.max(0, portCount - ethernet.length - (uplink ? 1 : 0));
  // Physical order: WAN first, then ports by their number (lan1, lan2, …), so the tiles match the
  // device's own port layout and connections are easier to identify.
  const order = (name: string, kind?: string) => {
    if (kind === "wan") return -1;
    const m = /(\d+)(?:\.\d+)*$/.exec(name);
    return m ? Number(m[1]) : 9999;
  };
  const tiles = [
    ...wan.map(r => ({ key: r.name, order: order(r.name, r.kind), node: <PortTile key={r.name} row={r}
      localPort={r.kind === "wan" ? meta?.uplink_local_port : undefined}
      onEdit={onEditPort && r.kind === "port" ? () => onEditPort(r) : undefined} /> })),
    ...rest.map(r => ({ key: r.name, order: order(r.name, r.kind), node: <PortTile key={r.name} row={r}
      onEdit={onEditPort && r.kind === "port" ? () => onEditPort(r) : undefined} /> })),
  ];
  if (uplink) {
    const uplinkName = uplinkRow ? (uplinkRow.kind === "bridge" ? (meta?.uplink_local_port || uplinkRow.name) : uplinkRow.name) : (meta?.uplink_local_port || "");
    tiles.push({ key: "uplink", order: order(uplinkName, uplinkRow?.kind), node: uplink });
  }
  tiles.sort((a, b) => a.order - b.order || a.key.localeCompare(b.key));
  return <div className="usage-port-rows">
    {(ethernet.length > 0 || uplink || unknown > 0) && <div className="usage-ports">
      {tiles.map(t => t.node)}
      {Array.from({ length: Math.min(unknown, 12) }).map((_, i) => <div className="usage-port unknown no-label" key={"u" + i}>
        <span className="usage-led unknown" />
        <EthernetPort size={18} />
        <em>not read</em>
      </div>)}
    </div>}
    {radios.length > 0 && <div className="usage-ports">
      {radios.map(r => <PortTile key={r.name} row={r} />)}
    </div>}
  </div>;
}
