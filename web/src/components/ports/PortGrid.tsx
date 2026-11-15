import type { ReactNode } from "react";
import type { UsageInterface } from "../../types";
import { bytesText } from "../ui/format";
import { physicalPorts, portNumber, wifiParts } from "../PortTiles";
import PortCard, { type PortStatus } from "./PortCard";
import "./ports.css";

const friendlyIface = (row: UsageInterface) => {
  if (row.label) return row.label;
  if (row.kind === "wifi") return "Wi-Fi";
  if (row.kind === "wan") return "Internet (WAN)";
  if (row.kind === "bridge")
    return row.name === "br-lan"
      ? "LAN bridge"
      : row.name.startsWith("br-")
        ? row.name.slice(3) + " bridge"
        : row.name;
  return row.name;
};

const uplinkLabel = (kind: string, name: string) =>
  kind === "router"
    ? "Router"
    : kind === "switch"
      ? name
        ? "Switch · " + name
        : "Switch"
      : "Uplink";

const clientsText = (row: UsageInterface) => {
  const n = row.clients?.length ?? 0;
  return n + (n === 1 ? " client" : " clients");
};

// Where the uplink goes, from the wiring saved on the device page. The local port is part of the
// port tile, never a second tile.
const uplinkText = (meta?: UsageInterface, bridge?: UsageInterface) => {
  const local = meta?.uplink_local_port;
  const far =
    meta?.uplink_kind === "switch"
      ? meta.uplink_name
        ? "Switch · " + meta.uplink_name
        : "Switch"
      : meta?.uplink_kind === "router"
        ? "Router"
        : "";
  const parts = [local, far].filter(Boolean);
  return parts.length ? parts.join(" → ") : bridge ? "LAN bridge" : "not seen";
};

type Opts = {
  localPort?: string;
  uplink?: boolean;
  uplinkName?: string;
  uplinkSub?: string;
  live?: boolean;
  onEdit?: () => void;
};

const portLabel = (name: string) => {
  const n = portNumber(name);
  return n ? "LAN " + n : name;
};

const rowStatus = (row: UsageInterface): PortStatus =>
  (row.clients?.length ?? 0) > 0 || row.rx_bytes + row.tx_bytes > 0 ? "connected" : "nolink";

// One row of data as one card. Port notes are the port's name, so the note saved under
// Network -> Devices and ports is what the card shows.
function RowCard({
  row,
  localPort,
  uplink,
  uplinkName,
  uplinkSub,
  live,
  onEdit,
}: Opts & { row: UsageInterface }) {
  const wifi = row.kind === "wifi";
  const parts = wifi ? wifiParts(row.label) : null;
  const first = row.clients?.[0]?.name;
  const clients = row.clients?.length ?? 0;
  const who =
    row.label || (first ? first + (clients > 1 ? ` +${clients - 1}` : "") : "Nothing connected");
  const title = uplink
    ? uplinkName || row.label || row.name
    : wifi
      ? row.label
        ? parts!.ssid
        : "Wi-Fi"
      : row.kind === "wan"
        ? "Internet"
        : who;
  const traffic = bytesText(row.rx_bytes + row.tx_bytes);
  const meta = uplink
    ? uplinkSub || "not seen"
    : wifi
      ? clientsText(row)
      : [clients ? clientsText(row) : "", traffic].filter(Boolean).join(" · ");
  const label = uplink
    ? "Uplink"
    : row.kind === "wan"
      ? "WAN"
      : wifi
        ? parts!.band
        : portLabel(row.name);
  const kind = uplink ? "uplink" : wifi ? "radio" : row.kind === "wan" ? "wan" : "ethernet";
  return (
    <PortCard
      label={label}
      kind={kind}
      status={rowStatus(row)}
      live={live}
      title={title}
      meta={meta}
      tip={[row.name, row.label].filter(Boolean).join(" · ")}
      editName={row.name}
      onEdit={onEdit}
    />
  );
}

// Only for an access point whose uplink port is not readable at all: without a row there is
// nothing to attach the uplink to, so one placeholder card stands in for it.
function UplinkCard({ meta, bridge }: { meta?: UsageInterface; bridge?: UsageInterface }) {
  const live = Boolean(bridge) || meta?.uplink_kind !== "auto";
  return (
    <PortCard
      label="Uplink"
      kind="uplink"
      status={live ? "connected" : "nolink"}
      title={
        bridge ? "LAN bridge" : meta ? uplinkLabel(meta.uplink_kind, meta.uplink_name) : "Not set"
      }
      meta={uplinkText(meta, bridge)}
    />
  );
}

// The bay itself: WAN, bridge, Ethernet ports, radios and placeholders for ports the device
// reports but OpenManage cannot read. Shared by Usage and the device page. On an access point the
// uplink is one of the Ethernet ports (or its bridge), so that row is labelled UPLINK in place
// instead of appearing twice.
export default function PortGrid({
  rows,
  onEdit,
  liveNames,
  footer,
}: {
  rows: UsageInterface[];
  onEdit?: (row: UsageInterface) => void;
  liveNames?: Set<string>;
  footer?: ReactNode;
}) {
  const physical = physicalPorts(rows);
  const radios = rows.filter((r) => r.kind === "wifi");
  const wan = rows.filter((r) => r.kind === "wan");
  const isAP = wan.length === 0;
  const bridge = rows.find((r) => r.kind === "bridge");
  const meta = rows[0];
  const portCount = meta?.port_count ?? 0;
  const uplinkRow = isAP
    ? (rows.find((r) => Boolean(meta?.uplink_local_port) && r.name === meta!.uplink_local_port) ??
      bridge)
    : undefined;
  // A router's bridge row is not a physical port; the counters on the port rows already carry
  // its traffic. The WAN card stands for the Ethernet port that carries it, so that port is not
  // drawn a second time.
  const wanPorts = new Set(wan.map((r) => meta?.uplink_local_port || r.name));
  const rest = physical.filter(
    (r) => r.name !== uplinkRow?.name && !(!isAP && wanPorts.has(r.name)),
  );
  const lv = (r: UsageInterface) => liveNames?.has(r.name);
  const edit = (r: UsageInterface) => (onEdit && r.kind === "port" ? () => onEdit(r) : undefined);
  const uplink = uplinkRow ? (
    <RowCard
      key={uplinkRow.name}
      row={uplinkRow}
      uplink
      uplinkSub={uplinkText(meta, bridge)}
      live={lv(uplinkRow)}
      uplinkName={uplinkRow.kind === "bridge" ? meta?.uplink_local_port || undefined : undefined}
      onEdit={edit(uplinkRow)}
    />
  ) : isAP ? (
    <UplinkCard key="uplink" meta={meta} bridge={bridge} />
  ) : null;
  const ethernet = [...wan, ...rest];
  const unknown = Math.max(0, portCount - ethernet.length - (uplink ? 1 : 0));
  // Physical order: WAN first, then ports by their number (lan1, lan2, …), so the cards match the
  // device's own port layout and connections are easier to identify.
  const order = (name: string, kind?: string) => {
    if (kind === "wan") return -1;
    const m = /(\d+)(?:\.\d+)*$/.exec(name);
    return m ? Number(m[1]) : 9999;
  };
  const cards = [
    ...wan.map((r) => ({
      key: r.name,
      order: order(r.name, r.kind),
      node: (
        <RowCard
          key={r.name}
          row={r}
          localPort={meta?.uplink_local_port}
          live={lv(r)}
          onEdit={edit(r)}
        />
      ),
    })),
    ...rest.map((r) => ({
      key: r.name,
      order: order(r.name, r.kind),
      node: <RowCard key={r.name} row={r} live={lv(r)} onEdit={edit(r)} />,
    })),
  ];
  if (uplink) {
    const uplinkName = uplinkRow
      ? uplinkRow.kind === "bridge"
        ? meta?.uplink_local_port || uplinkRow.name
        : uplinkRow.name
      : meta?.uplink_local_port || "";
    cards.push({ key: "uplink", order: order(uplinkName, uplinkRow?.kind), node: uplink });
  }
  cards.sort((a, b) => a.order - b.order || a.key.localeCompare(b.key));
  const all = [
    ...cards.map((c) => c.node),
    ...radios.map((r) => <RowCard key={r.name} row={r} live={lv(r)} />),
  ];
  const statuses = [...ethernet, ...radios, ...(uplinkRow ? [uplinkRow] : [])].map(rowStatus);
  const connected =
    statuses.filter((x) => x === "connected").length + (uplink && !uplinkRow ? 1 : 0);
  const nolink = statuses.length - statuses.filter((x) => x === "connected").length;
  return (
    <div className="port-bay">
      <div className="port-summary">
        <span>
          <i className="port-led connected" aria-hidden="true" />
          {connected} connected
        </span>
        <span>
          <i className="port-led nolink" aria-hidden="true" />
          {nolink} no link
        </span>
        {unknown > 0 && (
          <span>
            <i className="port-led unread" aria-hidden="true" />
            {unknown} not read
          </span>
        )}
      </div>
      <div className="port-grid">{all}</div>
      {unknown > 0 && (
        <p className="port-grid-note">
          {unknown} more port{unknown === 1 ? " is" : "s are"} not readable by OpenManage.
        </p>
      )}
      {footer && <div className="port-bay-foot">{footer}</div>}
    </div>
  );
}
