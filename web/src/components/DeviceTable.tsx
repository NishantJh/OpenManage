import { useState } from "react";
import {
  ChevronRight,
  CircleCheck,
  GitCompareArrows,
  Plus,
  Router,
  Search,
  TriangleAlert,
  Wifi,
  WifiOff,
} from "lucide-react";
import { navigate } from "../nav";
import type { Device } from "../types";
import {
  Button,
  Card,
  Chips,
  DataTable,
  EmptyState,
  KpiTile,
  RefreshButton,
  StatusPill,
  timeAgo,
} from "./ui";

type StatusFilter = "all" | "online" | "offline" | "needs";
type RoleFilter = "all" | "router" | "access_point";
const statusText: Record<Device["status"], string> = {
  online: "Online",
  offline: "Offline",
  degraded: "Degraded",
  unknown: "Not checked yet",
};
const statusTone: Record<Device["status"], "ok" | "bad" | "warn" | "mute"> = {
  online: "ok",
  offline: "bad",
  degraded: "warn",
  unknown: "mute",
};

export default function DeviceTable({
  devices,
  filtered,
  loading,
  query,
  role,
  healthBusy,
  error,
  onRefresh,
  onHealthCheck,
  onEnroll,
  onRemove,
  onAdd,
  onConfig,
  onQuery,
}: {
  devices: Device[];
  filtered: Device[];
  loading: boolean;
  query: string;
  role: string;
  healthBusy: boolean;
  error?: string;
  onRefresh?: () => void;
  onHealthCheck: (d: Device) => void;
  onEnroll: (d: Device) => void;
  onRemove: (d: Device) => void;
  onAdd: () => void;
  onConfig: (d: Device) => void;
  onQuery: (query: string) => void;
}) {
  const [status, setStatus] = useState<StatusFilter>("all");
  const [roleFilter, setRoleFilter] = useState<RoleFilter>("all");
  const needs = (d: Device) => d.status === "offline" || d.status === "degraded" || d.config_drift;
  const visible = filtered
    .filter((d) => status === "all" || (status === "needs" ? needs(d) : d.status === status))
    .filter((d) => roleFilter === "all" || d.role === roleFilter);
  const online = devices.filter((d) => d.status === "online").length,
    offline = devices.filter((d) => d.status === "offline").length,
    changed = devices.filter((d) => d.config_drift).length,
    needsCount = devices.filter(needs).length;
  return (
    <div>
      <div className="ui-home-kpis">
        <KpiTile
          compact
          label="Total"
          value={devices.length}
          icon={<Router size={16} />}
          tone="blue"
        />
        <KpiTile
          compact
          label="Online"
          value={online}
          icon={<CircleCheck size={16} />}
          tone="green"
          footer={<span>{offline ? offline + " offline" : "All reachable"}</span>}
        />
        <KpiTile
          compact
          label="Changed outside"
          value={changed}
          icon={<GitCompareArrows size={16} />}
          tone="amber"
          footer={<span>{changed ? "Review before the next change" : "Nothing drifted"}</span>}
        />
        <KpiTile
          compact
          label="Needs you"
          value={needsCount}
          icon={<TriangleAlert size={16} />}
          tone={needsCount ? "red" : "gray"}
          footer={<span>{needsCount ? "Offline, degraded or changed" : "All clear"}</span>}
        />
      </div>

      <Card
        icon={<Router size={16} />}
        tone="indigo"
        title="All devices"
        subtitle={
          loading ? "Loading inventory." : visible.length + " of " + devices.length + " devices"
        }
        action={
          <div className="ui-card-actions" style={{ alignItems: "center" }}>
            <div className="search">
              <Search size={16} />
              <input
                aria-label="Search devices"
                placeholder="Search by name, model or IP"
                value={query}
                onChange={(e) => onQuery(e.target.value)}
              />
            </div>
            {onRefresh && <RefreshButton onRefresh={() => onRefresh()} />}
          </div>
        }
      >
        <div className="ui-device-filters">
          <Chips
            items={[
              { key: "all", label: "All", count: devices.length },
              { key: "online", label: "Online", count: online },
              { key: "offline", label: "Offline", count: offline },
              { key: "needs", label: "Needs you", count: needsCount },
            ]}
            value={status}
            onChange={setStatus}
          />
          <Chips
            items={[
              { key: "all", label: "All roles" },
              { key: "router", label: "Routers" },
              { key: "access_point", label: "Access points" },
            ]}
            value={roleFilter}
            onChange={setRoleFilter}
          />
        </div>
        <DataTable
          rows={visible}
          rowKey={(d) => d.id}
          onRowClick={(d) => navigate("/devices/" + d.id)}
          columns={[
            {
              key: "device",
              label: "Device",
              render: (d) => (
                <div className="ui-home-device">
                  <span
                    className={
                      "ui-tile " + (d.role === "router" ? "ui-tile-blue" : "ui-tile-violet")
                    }
                  >
                    {d.role === "router" ? <Router size={16} /> : <Wifi size={16} />}
                  </span>
                  <span>
                    <b>{d.name}</b>
                    <small>{d.model || "Model not set"}</small>
                  </span>
                </div>
              ),
            },
            {
              key: "role",
              label: "Role",
              render: (d) => (
                <StatusPill tone={d.role === "router" ? "info" : "mute"} dot={false}>
                  {d.role === "router" ? "Main router" : "Access point"}
                </StatusPill>
              ),
            },
            {
              key: "status",
              label: "Status",
              render: (d) =>
                d.config_drift ? (
                  <StatusPill tone="warn">Changed</StatusPill>
                ) : d.status === "offline" ? (
                  <StatusPill tone="bad">
                    Offline{d.last_seen_at ? " · " + timeAgo(d.last_seen_at) : ""}
                  </StatusPill>
                ) : (
                  <StatusPill tone={statusTone[d.status]}>{statusText[d.status]}</StatusPill>
                ),
            },
            { key: "address", label: "IP address", className: "mono", render: (d) => d.address },
            {
              key: "firmware",
              label: "Firmware",
              className: "mono",
              render: (d) => d.firmware || "-",
            },
            {
              key: "seen",
              label: "Last seen",
              render: (d) => (d.status === "unknown" ? "Never" : timeAgo(d.last_seen_at)),
            },
            {
              key: "open",
              label: "",
              render: () => (
                <span className="ui-row-open">
                  Open <ChevronRight size={14} />
                </span>
              ),
            },
          ]}
          empty={
            loading ? (
              <div>Loading inventory.</div>
            ) : (
              <EmptyState
                icon={<Router size={20} />}
                tone="indigo"
                title={
                  query
                    ? "No devices match that search."
                    : "No devices yet. Add your first OpenWrt router or access point."
                }
                action={
                  query ? undefined : (
                    <Button variant="primary" icon={<Plus size={16} />} onClick={onAdd}>
                      Add device
                    </Button>
                  )
                }
              />
            )
          }
          footer={
            <span>
              Showing <b>{visible.length}</b> of <b>{devices.length}</b> devices
            </span>
          }
        />
        {error && <div className="error">{error}</div>}
      </Card>
    </div>
  );
}
