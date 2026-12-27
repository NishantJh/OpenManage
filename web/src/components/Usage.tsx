import { useEffect, useRef, useState } from "react";
import { Activity, ChartColumn, Globe, Router as RouterIcon, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import { isApOnlyMode } from "../networkMode";
import { useOptionalNetworkState } from "../networkState";
import type {
  ClientUsage,
  ClientUsageView,
  Device,
  DeviceUsage,
  DeviceUsageView,
  MonitoringSettings,
  NetworkState,
  Role,
  UsageInterface,
  UsageView,
} from "../types";
import RouterRequiredCard from "./RouterRequiredCard";
import { physicalPorts } from "./PortTiles";
import PortGrid from "./ports/PortGrid";
import { usageOffloadNote } from "./fasterRoutingHelpers";
import { usageEmptyTitle } from "./usageEmpty";
import DeviceDetailDrawer from "./clients/DeviceDetailDrawer";
import { bytesText } from "./ui/format";
import {
  Callout,
  BrandBadge,
  Button,
  Card,
  ClientTypeIcon,
  EmptyState,
  RefreshButton,
  Segmented,
  StatusPill,
  Table,
  TimeChart,
  TableSortButton,
  useConfirm,
  wifiLabel,
  shortDate,
  shortTime,
  Loading,
} from "./ui";

export { bytesText } from "./ui/format";

const ranges = [
  { hours: 24, label: "24 hours" },
  { hours: 168, label: "7 days" },
  { hours: 720, label: "30 days" },
];
const kindLabel: Record<string, string> = {
  wan: "Internet (WAN)",
  wifi: "Wi-Fi",
  bridge: "Network bridge",
  port: "Port",
};

// A device's headline Downloaded/Uploaded. Interfaces overlap (a bridge counts its ports, and a
// Wi-Fi radio's traffic also crosses the uplink), so adding every row counts the same bytes two
// or three times. Use what the device carries once: the Internet port on a router, else the port
// set as its uplink, else the busiest non-bridge interface.
export function deviceTraffic(rows: UsageInterface[]): { rx: number; tx: number } {
  const sum = (list: UsageInterface[]) => ({
    rx: list.reduce((s, r) => s + r.rx_bytes, 0),
    tx: list.reduce((s, r) => s + r.tx_bytes, 0),
  });
  const wan = rows.filter((r) => r.kind === "wan");
  if (wan.length) return sum(wan);
  const local = rows[0]?.uplink_local_port;
  const uplink = local ? rows.filter((r) => r.name === local) : [];
  if (uplink.length) return sum(uplink);
  const rest = rows.filter((r) => r.kind !== "bridge");
  if (!rest.length) return { rx: 0, tx: 0 };
  const busiest = rest.reduce((a, b) =>
    b.rx_bytes + b.tx_bytes > a.rx_bytes + a.tx_bytes ? b : a,
  );
  return sum([busiest]);
}

type SortDir = "asc" | "desc";
type SortState<K extends string> = { key: K; dir: SortDir };
type PortKey = "device" | "port" | "type" | "connected" | "down" | "up" | "total";
type ClientKey = "name" | "ip" | "id" | "down" | "up" | "total";

// A header that sorts its column. The first click sorts descending for numbers (biggest
// first) and ascending for text; clicking the active column flips the direction.
function SortTh<K extends string>({
  label,
  k,
  sort,
  onSort,
  numeric,
}: {
  label: string;
  k: K;
  sort: SortState<K>;
  onSort: (k: K, numeric: boolean) => void;
  numeric: boolean;
}) {
  const active = sort.key === k,
    dir = sort.dir;
  return (
    <th scope="col" aria-sort={active ? (dir === "asc" ? "ascending" : "descending") : "none"}>
      <TableSortButton
        active={active}
        onClick={() => onSort(k, numeric)}
        title={"Sort by " + label.toLowerCase()}
      >
        {label}
        <span aria-hidden="true">{active ? (dir === "asc" ? "▲" : "▼") : "↕"}</span>
      </TableSortButton>
    </th>
  );
}

function nextSort<K extends string>(s: SortState<K>, k: K, numeric: boolean): SortState<K> {
  return s.key === k
    ? { key: k, dir: s.dir === "asc" ? "desc" : "asc" }
    : { key: k, dir: numeric ? "desc" : "asc" };
}

function compareValues(a: string | number, b: string | number) {
  if (typeof a === "number" && typeof b === "number") return a - b;
  return String(a).localeCompare(String(b), undefined, { numeric: true, sensitivity: "base" });
}

function sortRows<T, K extends string>(
  rows: T[],
  sort: SortState<K>,
  value: (row: T, k: K) => string | number,
  tie: (row: T) => string,
) {
  const dir = sort.dir === "asc" ? 1 : -1;
  return [...rows].sort(
    (a, b) =>
      compareValues(value(a, sort.key), value(b, sort.key)) * dir ||
      tie(a).localeCompare(tie(b), undefined, { numeric: true, sensitivity: "base" }),
  );
}

function portValue(i: UsageInterface, k: PortKey): string | number {
  switch (k) {
    case "device":
      return i.device_name;
    case "port":
      return i.name;
    case "type":
      return kindLabel[i.kind] ?? i.kind;
    case "connected":
      return i.clients?.length ?? 0;
    case "down":
      return i.rx_bytes;
    case "up":
      return i.tx_bytes;
    case "total":
      return i.rx_bytes + i.tx_bytes;
  }
  return "";
}

function deviceValue(c: DeviceUsage, k: ClientKey | "kind"): string | number {
  return k === "kind" ? (c.wifi ? "Wi-Fi" : "Wired") : clientValue(c, k as ClientKey);
}

function clientValue(c: ClientUsage, k: ClientKey): string | number {
  switch (k) {
    case "name":
      return c.name || "Unnamed device";
    case "ip":
      return c.ip ?? "";
    case "id":
      return c.mac_hint;
    case "down":
      return c.down_bytes;
    case "up":
      return c.up_bytes;
    case "total":
      return c.down_bytes + c.up_bytes;
  }
  return "";
}

// Download/upload of all Internet (WAN) ports together. A day's range shows hourly
// buckets; 7 and 30 days show daily buckets, so the bars keep a readable width and
// cover the whole chart. Missing hours count as zero.
export function wanHours(list: UsageInterface[], hours: number, now = Date.now()) {
  const byHour = new Map<number, { rx: number; tx: number }>();
  for (const i of list)
    if (i.kind === "wan")
      for (const p of i.series) {
        const t = Date.parse(p.hour),
          e = byHour.get(t) ?? { rx: 0, tx: 0 };
        e.rx += p.rx_bytes;
        e.tx += p.tx_bytes;
        byHour.set(t, e);
      }
  const step = hours <= 24 ? 1 : 24;
  const count = Math.ceil(hours / step);
  const end = Math.floor(now / 3600000) * 3600000;
  const start = end - (hours - 1) * 3600000;
  const out: { t: number; rx: number; tx: number }[] = [];
  for (let i = 0; i < count; i++) {
    const from = start + i * step * 3600000,
      to = from + step * 3600000;
    let rx = 0,
      tx = 0;
    for (const [t, v] of byHour)
      if (t >= from && t < to) {
        rx += v.rx;
        tx += v.tx;
      }
    out.push({ t: from, rx, tx });
  }
  return out;
}

// Devices last seen behind a wired port: names first, then the count of the rest.
// A client with an ID opens on the floor plan like a Wi-Fi device does. The stored place is the
// title, and a client behind a switch says so, because its own switch port is unknown (C8).
export function portClients(i: UsageInterface, openMap: (id: string) => void) {
  if (!i.clients?.length) return "";
  return <PortClients clients={i.clients} openMap={openMap} />;
}

function PortClients({
  clients: c,
  openMap,
}: {
  clients: NonNullable<UsageInterface["clients"]>;
  openMap: (id: string) => void;
}) {
  const [all, setAll] = useState(false);
  const shown = all ? c : c.slice(0, 3),
    rest = c.length - 3;
  return (
    <>
      {shown.map((x, idx) => (
        <span key={(x.id || x.mac_hint) + idx}>
          {idx > 0 && ", "}
          {x.id ? (
            <Button
              variant="link"
              linkTone="inherit"
              className="ui-btn-link-nowrap"
              onClick={() => openMap(x.id!)}
              title={
                x.attachment
                  ? x.attachment + ". Show " + (x.name || x.mac || x.mac_hint) + " on the map"
                  : "Show " + (x.name || x.mac || x.mac_hint) + " on the map"
              }
            >
              {x.name || x.mac || x.mac_hint}
            </Button>
          ) : (
            x.name || x.mac || x.mac_hint
          )}
          {x.attachment?.toLowerCase().startsWith("behind") && (
            <span className="muted"> ({x.attachment})</span>
          )}
          {x.ip ? " (" + x.ip + ")" : ""}
        </span>
      ))}
      {rest > 0 && (
        <>
          {" "}
          <Button variant="link" ariaExpanded={all} onClick={() => setAll(!all)}>
            {all ? "Show fewer" : "+" + rest + " more"}
          </Button>
        </>
      )}
    </>
  );
}

function Chart({
  data,
  unit,
}: {
  data: { t: number; rx: number; tx: number }[];
  unit: "hour" | "day";
}) {
  const step = unit === "day" ? 86400 : 3600;
  const at = (ms: number) => (unit === "day" ? shortDate(ms) : shortTime(ms));
  if (data.length === 0) return null;
  const from = data[0].t / 1000;
  const to = data[data.length - 1].t / 1000 + step;
  const byT = new Map(data.map((d) => [d.t / 1000, d]));
  return (
    <TimeChart
      label={`Internet traffic per ${unit}`}
      from={from}
      to={to}
      unit={unit === "day" ? "per day" : "per hour"}
      stacks={data.map((d) => ({ t: d.t / 1000, parts: [d.rx, d.tx] }))}
      stackSpanS={step}
      formatY={bytesText}
      xLabel={(t, edge) => at(edge === "end" ? (to - step) * 1000 : t * 1000)}
      readout={(t) => {
        const d = byT.get(t);
        if (!d) return null;
        return {
          title: at(t * 1000),
          rows: [
            { label: "Download", value: bytesText(d.rx) },
            { label: "Upload", value: bytesText(d.tx) },
            { label: "Total", value: bytesText(d.rx + d.tx) },
          ],
        };
      }}
    />
  );
}

const wifiName = (row: UsageInterface) => {
  if (!row.label) return "Wi-Fi";
  return wifiLabel(row.label);
};

function DeviceUsageCard({
  rows,
  device,
  onWiring,
  fleetPeak,
}: {
  rows: UsageInterface[];
  device?: Device;
  onWiring: () => void;
  fleetPeak: number;
}) {
  const physical = physicalPorts(rows);
  const portCount = rows[0]?.port_count ?? 0;
  const { rx, tx } = deviceTraffic(rows);
  const clientKeys = new Set(rows.flatMap((r) => (r.clients ?? []).map((c) => c.mac_hint))).size;
  // Built once so the span and its hover title show the same full text.
  const meta = [
    device?.address || "",
    device?.model || "",
    device?.role ? (device.role === "router" ? "router" : "access point") : "",
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <article className="usage-device-card">
      <header className="usage-device-head">
        <span
          className={"ui-tile " + (device?.role === "router" ? "ui-tile-blue" : "ui-tile-violet")}
        >
          {device?.role === "router" ? <RouterIcon size={17} /> : <Wifi size={17} />}
        </span>
        <div className="usage-device-title">
          <span className="usage-device-name">
            {rows[0]?.device_name ?? device?.name ?? "Device"}
          </span>
          <span className="usage-device-meta" title={meta || undefined}>
            {meta}
          </span>
        </div>
        <StatusPill tone={device?.status === "online" ? "ok" : "mute"} dot={false}>
          {device?.status === "online" ? "Online" : (device?.status ?? "Unknown")}
        </StatusPill>
      </header>
      <div className="usage-device-stats">
        <div>
          <b>{bytesText(rx)}</b>
          <span>Downloaded</span>
        </div>
        <div>
          <b>{bytesText(tx)}</b>
          <span>Uploaded</span>
        </div>
        <div>
          <b>{clientKeys}</b>
          <span>Clients</span>
        </div>
      </div>
      <div className="usage-device-ports">
        <PortGrid
          rows={rows}
          footer={
            <>
              <span>
                {portCount
                  ? `${physical.length} of ${portCount} port${portCount === 1 ? "" : "s"} readable.`
                  : "Only readable ports are shown."}
              </span>
              <Button variant="link" onClick={onWiring}>
                Edit wiring
              </Button>
            </>
          }
        />
      </div>
      <div className="usage-meter">
        <div className="usage-meter-bar">
          <i
            style={{
              width: Math.max(2, Math.round(((rx + tx) / Math.max(1, fleetPeak)) * 100)) + "%",
            }}
          />
        </div>
        <span>{Math.round(((rx + tx) / Math.max(1, fleetPeak)) * 100)}% of the busiest device</span>
      </div>
    </article>
  );
}

// Opt-in traffic totals from the devices' interface counters and per-client Wi-Fi byte counters. View only.
export default function Usage({
  role,
  devices,
  onAddRouter,
  networkState: networkStateProp,
}: {
  role: Role;
  devices: Device[];
  onAddRouter?: () => void;
  networkState?: NetworkState | null;
}) {
  const netCtx = useOptionalNetworkState();
  const apOnly = isApOnlyMode(networkStateProp !== undefined ? networkStateProp : netCtx?.state);
  const [hours, setHours] = useState(24),
    [usage, setUsage] = useState<UsageView | null>(null),
    [clients, setClients] = useState<ClientUsageView | null>(null),
    [devUsage, setDevUsage] = useState<DeviceUsageView | null>(null);
  const [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [loading, setLoading] = useState(true),
    [busy, setBusy] = useState(false);
  const [portSort, setPortSort] = useState<SortState<PortKey>>({ key: "total", dir: "desc" });
  const [detailClient, setDetailClient] = useState<{
    id: string;
    label: string;
    type?: string;
    vendor?: string;
  } | null>(null);
  const [clientSort, setClientSort] = useState<SortState<ClientKey>>({ key: "total", dir: "desc" });
  const [devSort, setDevSort] = useState<SortState<ClientKey | "kind">>({
    key: "total",
    dir: "desc",
  });
  const [view, setView] = useState<"cards" | "table">("cards");
  const { confirm, dialog } = useConfirm();
  const isAdmin = role === "admin",
    canView = role === "admin" || role === "operator";
  const loadSeq = useRef(0);
  async function load(h = hours) {
    const seq = ++loadSeq.current;
    if (!canView) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError("");
    try {
      const [u, c, d] = await Promise.all([
        apiJSON<UsageView>("/api/usage?hours=" + h, "GET", undefined, "Could not load usage"),
        apiJSON<ClientUsageView>(
          "/api/usage/clients?hours=" + h,
          "GET",
          undefined,
          "Could not load client usage",
        ),
        apiJSON<DeviceUsageView>(
          "/api/usage/devices?hours=" + h,
          "GET",
          undefined,
          "Could not load device usage",
        ),
      ]);
      if (seq !== loadSeq.current) return;
      setUsage(u);
      setClients(c);
      setDevUsage(d);
    } catch (e) {
      if (seq !== loadSeq.current) return;
      setError(e instanceof Error ? e.message : "Could not load usage");
    } finally {
      if (seq === loadSeq.current) setLoading(false);
    }
  }
  useEffect(() => {
    void load(hours);
  }, [hours, canView]);
  async function setTracking(on: boolean) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const cur = await apiJSON<MonitoringSettings>(
        "/api/monitoring/settings",
        "GET",
        undefined,
        "Could not read settings",
      );
      await apiJSON<MonitoringSettings>(
        "/api/monitoring/settings",
        "PUT",
        {
          enabled: cur.enabled,
          interval_seconds: cur.interval_seconds,
          usage_tracking_enabled: on,
        },
        "Could not save the usage setting",
      );
      setNotice(
        on
          ? "Usage tracking is on. Numbers appear after the next few readings (every 5 minutes)."
          : "Usage tracking is off. Data already collected stays until it expires after 30 days or you delete it.",
      );
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the usage setting");
    } finally {
      setBusy(false);
    }
  }
  async function clearAll() {
    if (
      !(await confirm({
        title: "Delete usage data?",
        body: "All stored usage totals will be erased. This cannot be undone.",
        confirmLabel: "Delete data",
        danger: true,
      }))
    )
      return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await apiJSON("/api/usage", "DELETE", undefined, "Could not delete usage data");
      setNotice("Usage data deleted.");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not delete usage data");
    } finally {
      setBusy(false);
    }
  }
  if (!canView)
    return (
      <div className="usage">
        <Callout tone="info">Only administrators and operators can see traffic usage.</Callout>
      </div>
    );
  const list = usage?.interfaces ?? [],
    enabled = Boolean(usage?.enabled);
  const wan = wanHours(list, hours),
    wanRx = wan.reduce((s, d) => s + d.rx, 0),
    wanTx = wan.reduce((s, d) => s + d.tx, 0);
  const hasWan = list.some((i) => i.kind === "wan"),
    hasData = list.length > 0;
  const portRows = sortRows(list, portSort, portValue, (i) => i.device_name + "\u0000" + i.name);
  const clientRows = sortRows(
    clients?.clients ?? [],
    clientSort,
    clientValue,
    (c) => (c.name || "") + "\u0000" + c.mac_hint,
  );
  const devRows = sortRows(
    devUsage?.devices ?? [],
    devSort,
    deviceValue,
    (c) => (c.name || "") + "\u0000" + c.mac_hint,
  );
  const devSortBy = (k: ClientKey | "kind", n: boolean) => setDevSort((s) => nextSort(s, k, n));
  const portSortBy = (k: PortKey, n: boolean) => setPortSort((s) => nextSort(s, k, n));
  const clientSortBy = (k: ClientKey, n: boolean) => setClientSort((s) => nextSort(s, k, n));
  const deviceMap = new Map(devices.map((d) => [d.id, d]));
  const grouped = new Map<string, UsageInterface[]>();
  for (const i of portRows) grouped.set(i.device_id, [...(grouped.get(i.device_id) ?? []), i]);
  const cards = [...grouped.entries()]
    .map(([id, rows]) => ({ id, rows, device: deviceMap.get(id) }))
    .sort((a, b) => (a.rows[0]?.device_name ?? "").localeCompare(b.rows[0]?.device_name ?? ""));
  const fleetPeak = Math.max(
    1,
    ...cards.map((c) => {
      const t = deviceTraffic(c.rows);
      return t.rx + t.tx;
    }),
  );
  const openMap = (id: string) => navigate("/floor-plan?device=" + encodeURIComponent(id));
  const openWiring = (id: string) => navigate("/devices/" + encodeURIComponent(id));
  // No data at all: one empty state instead of a page of empty sections, so nothing repeats
  // (audit P7 / H4). Tracking off is the fresh-install state; on with no readings means the
  // first reading has not happened yet.
  if (usage && !hasData && !loading) {
    return (
      <div className="usage">
        {error && <Callout tone="error">{error}</Callout>}
        {notice && <Callout tone="info">{notice}</Callout>}
        <EmptyState
          picture="usage"
          tone="cyan"
          title={usageEmptyTitle(enabled, Boolean(usage?.collecting))}
          action={
            enabled ? (
              <RefreshButton
                onRefresh={() => void load()}
                readDevices
                label="Read the devices now"
              />
            ) : isAdmin ? (
              <Button variant="primary" busy={busy} onClick={() => setTracking(true)}>
                Turn on
              </Button>
            ) : undefined
          }
        />
      </div>
    );
  }
  return (
    <div className="usage">
      {error && <Callout tone="error">{error}</Callout>}
      {notice && <Callout tone="info">{notice}</Callout>}
      <Card
        icon={<Activity size={16} />}
        tone="cyan"
        title="Tracking"
        subtitle={
          enabled
            ? "On. Each device is read every 5 minutes (counters only, nothing is changed) and hourly totals are kept for 30 days."
            : "Off. Turn it on to count bytes per port and per Wi-Fi device. Nothing is collected until then."
        }
        className="usage-tracking"
        action={
          <div className="tools">
            {isAdmin && (
              <Button
                variant={enabled ? "secondary" : "primary"}
                disabled={busy || !usage}
                onClick={() => setTracking(!enabled)}
              >
                {enabled ? "Turn off" : "Turn on"}
              </Button>
            )}
            {isAdmin && (
              <Button variant="danger" disabled={busy || !usage} onClick={() => clearAll()}>
                Delete data
              </Button>
            )}
          </div>
        }
      >
        {usage && !enabled && !isAdmin && (
          <Callout tone="info">Usage tracking is off. An administrator can turn it on.</Callout>
        )}
        {enabled && !hasData && !loading && (
          <Callout tone="info">
            No readings yet. The first reading only sets a starting point, so numbers appear after
            the second.
          </Callout>
        )}
      </Card>
      <Card
        icon={<Globe size={16} />}
        tone="cyan"
        title="Internet traffic"
        className="usage-section"
        subtitle={
          <>
            Download and upload on the Internet (WAN) port, per {hours <= 24 ? "hour" : "day"}.
            {usageOffloadNote(usage, devUsage?.available ? devUsage.matched_percent : undefined)}
            {devUsage?.available && devUsage.matched_percent !== undefined
              ? " " +
                Math.round(devUsage.matched_percent) +
                "% of Internet traffic matched to devices."
              : ""}
          </>
        }
        action={
          <Segmented
            label="Time range"
            value={String(hours)}
            onChange={(v) => setHours(Number(v))}
            options={ranges.map((r) => ({ value: String(r.hours), label: r.label }))}
          />
        }
      >
        {hasWan ? (
          <div className="usage-wan-card">
            <div className="usage-wan-totals">
              <span>
                Downloaded <b>{bytesText(wanRx)}</b>
              </span>
              <span>
                Uploaded <b>{bytesText(wanTx)}</b>
              </span>
            </div>
            <Chart data={wan} unit={hours <= 24 ? "hour" : "day"} />
            <div className="usage-legend muted">
              <span>
                <i className="usage-dot usage-dot-down" /> Download
              </span>
              <span>
                <i className="usage-dot usage-dot-up" /> Upload (stacked)
              </span>
            </div>
          </div>
        ) : apOnly ? (
          <RouterRequiredCard
            action="apply_device_offload"
            title="Whole-home Internet (WAN) usage"
            reason="Internet gateway totals need an OpenWrt router. Per-AP and Wi-Fi device counters keep running below."
            excludeReasonId="usage_wan"
            role={role}
            primaryVariant="secondary"
            onAddRouter={onAddRouter}
          />
        ) : (
          <EmptyState
            picture="usage"
            title={
              enabled ? loading ? <Loading /> : "No Internet port seen yet." : "Nothing to show."
            }
          />
        )}
      </Card>
      <div className="section-head usage-section">
        <div>
          <h2>By device and port</h2>
          <p>Bytes received (down) and sent (up) by each device and port over the same period.</p>
        </div>
        <div className="tools">
          <Segmented
            label="Usage view"
            value={view}
            onChange={(v) => setView(v as "cards" | "table")}
            options={[
              { value: "cards", label: "Cards" },
              { value: "table", label: "Table" },
            ]}
          />
        </div>
      </div>
      {view === "cards" ? (
        <div className="usage-devices">
          {cards.map((c) => (
            <DeviceUsageCard
              key={c.id}
              rows={c.rows}
              device={c.device}
              fleetPeak={fleetPeak}
              onWiring={() => openWiring(c.id)}
            />
          ))}
          {cards.length === 0 && <EmptyState title={loading ? <Loading /> : "No data yet."} />}
        </div>
      ) : (
        <div className="table-card table-scroll ui-table-stack">
          <Table>
            <thead>
              <tr>
                <SortTh
                  label="Device"
                  k="device"
                  sort={portSort}
                  onSort={portSortBy}
                  numeric={false}
                />
                <SortTh label="Port" k="port" sort={portSort} onSort={portSortBy} numeric={false} />
                <SortTh label="Type" k="type" sort={portSort} onSort={portSortBy} numeric={false} />
                <SortTh
                  label="Connected"
                  k="connected"
                  sort={portSort}
                  onSort={portSortBy}
                  numeric
                />
                <SortTh label="Down" k="down" sort={portSort} onSort={portSortBy} numeric />
                <SortTh label="Up" k="up" sort={portSort} onSort={portSortBy} numeric />
                <SortTh label="Total" k="total" sort={portSort} onSort={portSortBy} numeric />
              </tr>
            </thead>
            <tbody>
              {portRows.map((i) => (
                <tr key={i.device_id + i.name}>
                  <td data-label="Device">{i.device_name}</td>
                  <td data-label="Port" title={i.name}>
                    {i.kind === "wifi" ? wifiName(i) : i.label || i.name}
                  </td>
                  <td data-label="Type">{kindLabel[i.kind] ?? i.kind}</td>
                  <td data-label="Connected">{portClients(i, openMap)}</td>
                  <td data-label="Down">{bytesText(i.rx_bytes)}</td>
                  <td data-label="Up">{bytesText(i.tx_bytes)}</td>
                  <td data-label="Total">{bytesText(i.rx_bytes + i.tx_bytes)}</td>
                </tr>
              ))}
              {portRows.length === 0 && (
                <tr>
                  <td colSpan={7} className="muted">
                    {loading ? <Loading /> : "No data."}
                  </td>
                </tr>
              )}
            </tbody>
          </Table>
        </div>
      )}
      <Card
        icon={<ChartColumn size={16} />}
        tone="cyan"
        title="Top devices (Internet)"
        className="usage-section usage-table-card"
        subtitle="Biggest Internet users over the same period, Wi-Fi and wired. Hidden devices are left out. Click a device name for details."
      >
        {devUsage && !devUsage.available ? (
          <Callout tone="info">
            {apOnly
              ? "Whole-home wired breakdown needs an OpenWrt router; Wi-Fi device totals are listed below."
              : "To see wired devices too, add the nlbwmon package on the main router."}
          </Callout>
        ) : (
          <div className="table-card table-scroll ui-table-stack">
            <Table>
              <thead>
                <tr>
                  <SortTh
                    label="Device"
                    k="name"
                    sort={devSort}
                    onSort={devSortBy}
                    numeric={false}
                  />
                  <SortTh label="IP" k="ip" sort={devSort} onSort={devSortBy} numeric={false} />
                  <SortTh label="Type" k="kind" sort={devSort} onSort={devSortBy} numeric={false} />
                  <SortTh label="Downloaded" k="down" sort={devSort} onSort={devSortBy} numeric />
                  <SortTh label="Uploaded" k="up" sort={devSort} onSort={devSortBy} numeric />
                  <SortTh label="Total" k="total" sort={devSort} onSort={devSortBy} numeric />
                </tr>
              </thead>
              <tbody>
                {devRows.map((c) => (
                  <tr key={c.id}>
                    <td data-label="Device">
                      <span className="client-cell">
                        <ClientTypeIcon type={c.type} />
                        <span className="ui-client-name">
                          <Button
                            variant="link"
                            linkTone="inherit"
                            className="ui-btn-link-nowrap"
                            onClick={() =>
                              setDetailClient({
                                id: c.id,
                                label: c.name || "Unnamed device",
                                type: c.type,
                                vendor: c.vendor,
                              })
                            }
                            title={"Open details for " + (c.name || "Unnamed device")}
                          >
                            {c.name || "Unnamed device"}
                          </Button>
                          <BrandBadge vendor={c.vendor} />
                        </span>
                      </span>
                    </td>
                    <td data-label="IP">
                      {c.ip ? <code>{c.ip}</code> : <span className="muted">unknown</span>}
                    </td>
                    <td data-label="Type">{c.wifi ? "Wi-Fi" : "Wired"}</td>
                    <td data-label="Downloaded">{bytesText(c.down_bytes)}</td>
                    <td data-label="Uploaded">{bytesText(c.up_bytes)}</td>
                    <td data-label="Total">{bytesText(c.down_bytes + c.up_bytes)}</td>
                  </tr>
                ))}
                {devRows.length === 0 && (
                  <tr>
                    <td colSpan={6} className="muted">
                      {loading ? <Loading /> : "No data."}
                    </td>
                  </tr>
                )}
              </tbody>
            </Table>
          </div>
        )}
      </Card>
      <Card
        icon={<Wifi size={16} />}
        tone="cyan"
        title="Top Wi-Fi devices"
        className="usage-section usage-table-card"
        subtitle="Biggest users over the same period, including traffic inside the home, so numbers can be higher than above. Needs device tracking (Map page) on too. Hidden devices are left out. Click a device name to show it on the map."
      >
        <div className="table-card table-scroll ui-table-stack">
          <Table>
            <thead>
              <tr>
                <SortTh
                  label="Device"
                  k="name"
                  sort={clientSort}
                  onSort={clientSortBy}
                  numeric={false}
                />
                <SortTh label="IP" k="ip" sort={clientSort} onSort={clientSortBy} numeric={false} />
                <SortTh label="ID" k="id" sort={clientSort} onSort={clientSortBy} numeric={false} />
                <SortTh
                  label="Downloaded"
                  k="down"
                  sort={clientSort}
                  onSort={clientSortBy}
                  numeric
                />
                <SortTh label="Uploaded" k="up" sort={clientSort} onSort={clientSortBy} numeric />
                <SortTh label="Total" k="total" sort={clientSort} onSort={clientSortBy} numeric />
              </tr>
            </thead>
            <tbody>
              {clientRows.map((c) => (
                <tr key={c.id}>
                  <td data-label="Device">
                    <span className="client-cell">
                      <ClientTypeIcon type={c.type} />
                      <span className="ui-client-name">
                        <Button
                          variant="link"
                          linkTone="inherit"
                          className="ui-btn-link-nowrap"
                          onClick={() => openMap(c.id)}
                          title={"Show " + (c.name || "Unnamed device") + " on the map"}
                        >
                          {c.name || "Unnamed device"}
                        </Button>
                        <BrandBadge vendor={c.vendor} />
                      </span>
                    </span>
                  </td>
                  <td data-label="IP">
                    {c.ip ? <code>{c.ip}</code> : <span className="muted">unknown</span>}
                  </td>
                  <td data-label="ID">
                    <code>{c.mac ?? c.mac_hint}</code>
                  </td>
                  <td data-label="Downloaded">{bytesText(c.down_bytes)}</td>
                  <td data-label="Uploaded">{bytesText(c.up_bytes)}</td>
                  <td data-label="Total">{bytesText(c.down_bytes + c.up_bytes)}</td>
                </tr>
              ))}
              {clientRows.length === 0 && (
                <tr>
                  <td colSpan={6} className="muted">
                    {loading ? <Loading /> : "No data."}
                  </td>
                </tr>
              )}
            </tbody>
          </Table>
        </div>
      </Card>
      {detailClient && (
        <DeviceDetailDrawer
          clientId={detailClient.id}
          label={detailClient.label}
          type={detailClient.type}
          vendor={detailClient.vendor}
          initialTab="data"
          onClose={() => setDetailClient(null)}
        />
      )}
      {dialog}
    </div>
  );
}
