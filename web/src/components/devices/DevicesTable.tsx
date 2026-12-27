import { useState } from "react";
import {
  ChevronRight,
  CircleCheck,
  GitCompareArrows,
  Plus,
  Router,
  TriangleAlert,
  Wifi,
} from "lucide-react";
import { navigate } from "../../nav";
import { hasManagedRouter, routerKindWords } from "../../networkMode";
import type { Device, Role, RouterKind } from "../../types";
import StateFreshness from "../StateFreshness";
import DeviceTemp from "../DeviceTemp";
import { findRouterCandidate } from "../setup/routerSetupHelpers";
import { filterByChip, statusText, statusTone, type DeviceChip } from "./deviceFilters";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  Chips,
  DataTable,
  Disclosure,
  EmptyState,
  KpiTile,
  RefreshButton,
  SearchInput,
  StatusPill,
  timeAgo,
} from "../ui";

type RoleFilter = "all" | "router" | "access_point";

// Table view (UX5): unchanged table, with the page's shared chip filter and its own search.
export default function DevicesTable({
  devices,
  filtered,
  loading,
  query,
  chip,
  updateReady,
  needs,
  onChip,
  onRefresh,
  onAdd,
  onAddRouter,
  onQuery,
  columns,
  onColumns,
  expert = false,
  apOnly = false,
  routerKind = "unknown",
  role = "readonly",
  routerSetupUnlocked = false,
  onSetupRouter,
}: {
  devices: Device[];
  filtered: Device[];
  loading: boolean;
  query: string;
  chip: DeviceChip;
  updateReady: Set<string>;
  needs: Set<string>;
  onChip: (chip: DeviceChip) => void;
  onRefresh?: () => void;
  onAdd: () => void;
  onAddRouter?: () => void;
  onQuery: (query: string) => void;
  columns?: string[];
  onColumns?: (columns: string[]) => void;
  expert?: boolean;
  apOnly?: boolean;
  routerKind?: RouterKind;
  role?: Role;
  routerSetupUnlocked?: boolean;
  onSetupRouter?: (device: Device | null) => void;
}) {
  const showRouterSetup = role === "admin" && routerSetupUnlocked && Boolean(onSetupRouter);
  const routerTarget = showRouterSetup ? findRouterCandidate(devices) : null;
  const allKeys = ["device", "role", "status", "address", "firmware", "seen", "open"];
  const columnLabels: Record<string, string> = {
    device: "Device",
    role: "Role",
    status: "Status",
    address: "IP address",
    firmware: "Firmware",
    seen: "Last seen",
    open: "Open link",
  };
  const chosen = columns?.length ? allKeys.filter((k) => columns.includes(k)) : allKeys;
  const shown = chosen.includes("device") ? chosen : ["device", ...chosen];
  const [roleFilter, setRoleFilter] = useState<RoleFilter>("all");
  const visible = filterByChip(filtered, chip, updateReady, needs).filter(
    (d) => roleFilter === "all" || d.role === roleFilter,
  );
  const online = devices.filter((d) => d.status === "online").length,
    offline = devices.filter((d) => d.status === "offline").length,
    unchecked = devices.filter((d) => d.status === "unknown").length,
    changed = devices.filter((d) => d.config_drift).length,
    needsCount = devices.filter((d) => needs.has(d.id)).length;
  return (
    <>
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
          footer={
            <span>
              {offline
                ? offline + " offline"
                : unchecked
                  ? unchecked + " not checked"
                  : "All reachable"}
            </span>
          }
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
          footer={<span>{needsCount ? "Listed on Home" : "All clear"}</span>}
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
          <div className="ui-card-actions devices-table-actions">
            <SearchInput
              value={query}
              onChange={onQuery}
              label="Search devices"
              placeholder="Search by name, model or IP"
            />
            {onRefresh && <RefreshButton readDevices onRefresh={() => onRefresh()} />}
          </div>
        }
      >
        <StateFreshness />
        <div className="ui-device-filters">
          <Chips
            items={[
              { key: "all", label: "All roles" },
              { key: "router", label: "Routers" },
              { key: "access_point", label: "Access points" },
            ]}
            value={roleFilter}
            onChange={setRoleFilter}
          />
          {showRouterSetup && (
            <Button
              variant="secondary"
              className="router-setup-entry-btn"
              onClick={() => onSetupRouter?.(routerTarget)}
            >
              Set up this router
            </Button>
          )}
        </div>
        {expert && onColumns && (
          <div className="devices-columns">
            <Disclosure title="Columns" count={shown.length}>
              <div className="side-pin-list">
                {allKeys.map((k) => (
                  <Checkbox
                    key={k}
                    checked={shown.includes(k)}
                    disabled={k === "device"}
                    label={columnLabels[k]}
                    onChange={(on) => {
                      const next = on ? [...shown, k] : shown.filter((x) => x !== k);
                      if (next.length) onColumns(allKeys.filter((x) => next.includes(x)));
                    }}
                  />
                ))}
              </div>
            </Disclosure>
          </div>
        )}
        {apOnly && !hasManagedRouter(devices) && roleFilter !== "access_point" && (
          <Callout tone="info" className="devices-unmanaged-note">
            <div className="devices-unmanaged-note-row">
              <span>
                Main router, not managed ({routerKindWords(routerKind)}). OpenManage tracks your
                access points only.
              </span>
              {onAddRouter && (
                <Button size="sm" variant="secondary" onClick={onAddRouter}>
                  Add an OpenWrt router
                </Button>
              )}
            </div>
          </Callout>
        )}
        <DataTable
          rows={visible}
          rowKey={(d) => d.id}
          onRowClick={(d) => navigate("/devices/" + d.id)}
          columns={[
            {
              key: "device",
              label: "Device",
              className: "ui-table-name",
              render: (d: Device) => (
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
                    <small className="ui-device-sub">
                      <span title={d.model || undefined}>{d.model || "Model not set"}</span>
                      <DeviceTemp device={d} />
                    </small>
                  </span>
                </div>
              ),
            },
            {
              key: "role",
              label: "Role",
              render: (d: Device) => (
                <StatusPill tone={d.role === "router" ? "info" : "mute"} dot={false}>
                  {d.role === "router" ? "Main router" : "Access point"}
                </StatusPill>
              ),
            },
            {
              key: "status",
              label: "Status",
              render: (d: Device) =>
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
            {
              key: "address",
              label: "IP address",
              className: "mono",
              render: (d: Device) => d.address,
            },
            {
              key: "firmware",
              label: "Firmware",
              className: "mono",
              render: (d: Device) => d.firmware || "-",
            },
            {
              key: "seen",
              label: "Last seen",
              render: (d: Device) => (d.status === "unknown" ? "Never" : timeAgo(d.last_seen_at)),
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
          ].filter((c) => shown.includes(c.key))}
          empty={
            loading ? (
              <div>Loading inventory.</div>
            ) : (
              <EmptyState
                picture="devices"
                tone="indigo"
                title={
                  query
                    ? "No devices match that search."
                    : devices.length === 0
                      ? "No devices yet. Add your first OpenWrt router or access point."
                      : "No devices match these filters."
                }
                action={
                  devices.length === 0 ? (
                    <Button variant="primary" icon={<Plus size={16} />} onClick={onAdd}>
                      Add device
                    </Button>
                  ) : chip !== "all" || roleFilter !== "all" ? (
                    <Button
                      onClick={() => {
                        onChip("all");
                        setRoleFilter("all");
                      }}
                    >
                      Show all devices
                    </Button>
                  ) : undefined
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
      </Card>
    </>
  );
}
