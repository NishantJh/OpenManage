import ChangesCard from "./ChangesCard";
import SetupPreview from "./SetupPreview";
import { useEffect, useState } from "react";
import {
  Antenna,
  ArrowLeft,
  ChevronDown,
  CircleCheck,
  DatabaseBackup,
  Download,
  Eye,
  GitCompareArrows,
  KeyRound,
  LayoutDashboard,
  Package,
  Router,
  SlidersHorizontal,
  MoreHorizontal,
  Stethoscope,
  Terminal,
  Trash2,
  Users,
  Wifi,
} from "lucide-react";
import type { ReactNode } from "react";
import { apiJSON } from "../api";
import { deviceTabPath, navigate } from "../nav";
import type { DeviceTab } from "../nav";
import type {
  BackupResult,
  Device,
  MonitoringCheck,
  MonitoringSettings,
  Role,
  UsageInterface,
  UsageView,
  WifiClient,
} from "../types";
import ActivityWindow from "./ActivityWindow";
import DeviceBackups from "./DeviceBackups";
import DeviceFirmware from "./DeviceFirmware";
import DeviceSettings from "./DeviceSettings";
import MaintenanceCard from "./MaintenanceCard";
import DeviceWiringCard from "./DeviceWiringCard";
import DevicePortsCard from "./DevicePortsCard";
import WifiPackageUpgrade from "./WifiPackageUpgrade";
import {
  BarStrip,
  Button,
  Callout,
  Card,
  DataTable,
  EmptyState,
  KpiTile,
  Menu,
  SignalBars,
  StatusPill,
  Tabs,
  timeAgo,
  wifiLabel,
} from "./ui";
import { showWifiAbsentCard } from "./wifiAbsent";

const tabs: { key: DeviceTab; label: string; icon: ReactNode }[] = [
  { key: "overview", label: "Overview", icon: <LayoutDashboard size={16} /> },
  { key: "settings", label: "Settings", icon: <SlidersHorizontal size={16} /> },
  { key: "backups", label: "Backups", icon: <DatabaseBackup size={16} /> },
  { key: "updates", label: "Firmware", icon: <Download size={16} /> },
];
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
function go(path: string) {
  return (e: React.MouseEvent) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
    e.preventDefault();
    navigate(path);
  };
}

type Props = {
  device: Device | undefined;
  loading: boolean;
  tab: DeviceTab;
  role: Role;
  devices: Device[];
  savedSettings: MonitoringSettings | null;
  healthBusy: boolean;
  simple: boolean;
  onHealthCheck: (d: Device) => void;
  onEnroll: (d: Device) => void;
  onRemove: (d: Device) => void;
  onReviewChanges: (d: Device) => void;
  onSetWifiAbsent: (d: Device, absent: boolean) => void;
  onChanged: () => void;
};

export default function DevicePage({
  device,
  loading,
  tab,
  role,
  devices,
  savedSettings,
  healthBusy,
  simple,
  onHealthCheck,
  onEnroll,
  onRemove,
  onReviewChanges,
  onSetWifiAbsent,
  onChanged,
}: Props) {
  const [clients, setClients] = useState<WifiClient[]>([]);
  const [usage, setUsage] = useState<UsageInterface[]>([]);
  const [usageEnabled, setUsageEnabled] = useState(false);
  const [checks, setChecks] = useState<MonitoringCheck[]>([]);
  const [portsRefresh, setPortsRefresh] = useState(0);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [backupBusy, setBackupBusy] = useState(false),
    [backupMsg, setBackupMsg] = useState<{ tone: "ok" | "error"; text: string } | null>(null);
  const [activityOpen, setActivityOpen] = useState(false),
    [activityRunning, setActivityRunning] = useState(false);
  useEffect(() => {
    setActivityOpen(false);
    setActivityRunning(false);
    setBackupMsg(null);
  }, [device?.id]);
  useEffect(() => {
    if (!device) return;
    let live = true;
    void (async () => {
      try {
        const list = await apiJSON<WifiClient[]>(
          "/api/wifi-clients",
          "GET",
          undefined,
          "Could not load clients",
        );
        if (live) setClients(list.filter((c) => c.device_id === device.id && c.connected));
      } catch {
        /* the page works without live clients */
      }
      if (role !== "readonly") {
        try {
          const u = await apiJSON<UsageView>(
            "/api/usage?hours=24",
            "GET",
            undefined,
            "Could not load wired clients",
          );
          if (live) setUsage(u.interfaces.filter((i) => i.device_id === device.id));
          if (live) setUsageEnabled(u.enabled);
        } catch {
          /* wired clients need usage tracking */
        }
      }
      try {
        const history = await apiJSON<MonitoringCheck[]>(
          "/api/monitoring/history?limit=50",
          "GET",
          undefined,
          "Could not load checks",
        );
        if (live) setChecks(history.filter((c) => c.device_id === device.id));
      } catch {
        /* checks are optional */
      }
    })();
    return () => {
      live = false;
    };
  }, [device?.id, role]);
  const back = (
    <a className="device-back" href="/devices" onClick={go("/devices")}>
      <ArrowLeft size={16} /> All devices
    </a>
  );
  if (!device)
    return (
      <div className="device-page">
        {back}
        <div className="home-empty">
          <h2>{loading ? "Loading device." : "This device is not in your inventory"}</h2>
          {!loading && (
            <p>It may have been removed. Go back to the device list to pick another one.</p>
          )}
        </div>
      </div>
    );
  const single = [device];
  async function backUpNow(d: Device) {
    setBackupBusy(true);
    setBackupMsg(null);
    try {
      const r = await apiJSON<BackupResult>(
        "/api/devices/" + d.id + "/backups",
        "POST",
        undefined,
        "Backup failed",
      );
      setBackupMsg({
        tone: "ok",
        text: r.unchanged
          ? "The device has not changed since its newest backup, so no new copy was stored."
          : "Backup stored.",
      });
      onChanged();
    } catch (e) {
      setBackupMsg({ tone: "error", text: e instanceof Error ? e.message : "Backup failed" });
    } finally {
      setBackupBusy(false);
    }
  }
  const canWrite = role === "admin" || role === "operator";
  const recent = checks.slice(0, 24).reverse();
  type ClientRow = {
    key: string;
    name: string;
    mac: string;
    iface: string;
    ifaceRaw: string;
    signal: number | null;
    lastSeen: string | null;
    wired: boolean;
  };
  const wifiRows: ClientRow[] = clients.map((c) => ({
    key: "w-" + c.id,
    name: c.label || c.name || "Unnamed device",
    mac: c.mac_hint,
    iface: c.interface_label ? wifiLabel(c.interface_label) : c.interface || "-",
    ifaceRaw: c.interface || "",
    signal: c.signal_dbm,
    lastSeen: c.last_seen,
    wired: false,
  }));
  const known = new Set(wifiRows.map((r) => r.mac));
  const wiredRows: ClientRow[] = [];
  for (const row of usage) {
    if (row.kind !== "port") continue;
    for (const c of row.clients ?? []) {
      if (known.has(c.mac_hint)) continue;
      known.add(c.mac_hint);
      wiredRows.push({
        key: "e-" + c.mac_hint,
        name: c.name || "Unnamed device",
        mac: c.mac_hint,
        iface: row.name,
        ifaceRaw: row.label,
        signal: null,
        lastSeen: null,
        wired: true,
      });
    }
  }
  const connectedRows = [...wifiRows, ...wiredRows];
  const radioCount = usage.filter((i) => i.kind === "wifi").length;
  const showWifiCard =
    role === "admin" &&
    showWifiAbsentCard({
      wifiAbsent: device.wifi_absent,
      radiosKnown: usageEnabled && usage.length > 0,
      radios: radioCount,
    });
  return (
    <div className="device-page">
      {back}
      <div className="ui-device-header">
        <span
          className={
            "ui-tile ui-tile-lg " + (device.role === "router" ? "ui-tile-blue" : "ui-tile-violet")
          }
        >
          {device.role === "router" ? <Router size={26} /> : <Antenna size={26} />}
        </span>
        <div className="ui-device-title">
          <div className="ui-device-name">
            <h1>{device.name}</h1>
            <StatusPill tone={statusTone[device.status]}>{statusText[device.status]}</StatusPill>
            {device.config_drift && <StatusPill tone="warn">Changed</StatusPill>}
            <StatusPill tone={device.role === "router" ? "info" : "mute"} dot={false}>
              {device.role === "router" ? "Main router" : "Access point"}
            </StatusPill>
          </div>
          <p>
            {[device.model, device.address, device.firmware].filter(Boolean).join(" · ")} · Last
            seen {device.has_key ? timeAgo(device.last_seen_at) : "never"}
          </p>
        </div>
        <div className="ui-page-actions">
          {device.has_key ? (
            <Button
              icon={<Stethoscope size={16} />}
              disabled={healthBusy}
              onClick={() => onHealthCheck(device)}
            >
              Run check
            </Button>
          ) : (
            <Button
              variant="primary"
              icon={<KeyRound size={16} />}
              disabled={!device.enrollable || !canWrite}
              onClick={() => onEnroll(device)}
            >
              Connect device
            </Button>
          )}
          {device.has_key && (
            <Button
              variant="ghost"
              ariaExpanded={activityOpen}
              icon={<Terminal size={16} />}
              onClick={() => setActivityOpen(true)}
            >
              Activity
              {activityRunning && (
                <>
                  <span className="sr-only"> — a command is running</span>
                  <i className="activity-dot" aria-hidden="true" />
                </>
              )}
            </Button>
          )}
          {device.has_key && (
            <Button
              icon={<DatabaseBackup size={16} />}
              disabled={backupBusy || !canWrite}
              onClick={() => void backUpNow(device)}
            >
              {backupBusy ? "Backing up…" : "Back up now"}
            </Button>
          )}
          {role === "admin" && (
            <Menu
              label=""
              icon={<MoreHorizontal size={16} />}
              ariaLabel="More actions"
              items={[
                { label: "Remove device", danger: true, onSelect: () => setConfirmRemove(true) },
              ]}
            />
          )}
        </div>
      </div>

      {backupMsg && (
        <Callout tone={backupMsg.tone} className="ui-gap-bottom">
          {backupMsg.text}
          {backupMsg.tone === "ok" && (
            <>
              {" "}
              <a
                href={deviceTabPath(device.id, "backups")}
                onClick={go(deviceTabPath(device.id, "backups"))}
              >
                See backups
              </a>
            </>
          )}
        </Callout>
      )}
      {confirmRemove && (
        <div className="danger-confirm" role="alertdialog" aria-label="Confirm device removal">
          <div>
            <b>Remove {device.name}?</b>
            <p>
              This deletes the device, its stored credentials, configuration backups and snapshots.
              It does not change the router itself. This cannot be undone.
            </p>
          </div>
          <div className="tools">
            <Button
              variant="danger"
              icon={<Trash2 size={16} />}
              onClick={() => {
                setConfirmRemove(false);
                onRemove(device);
              }}
            >
              Remove permanently
            </Button>
            <Button variant="ghost" onClick={() => setConfirmRemove(false)}>
              Cancel
            </Button>
          </div>
        </div>
      )}

      <div className="page-tabs">
        <Tabs
          label="Device pages"
          value={tab}
          onChange={(k) => navigate(deviceTabPath(device.id, k))}
          items={tabs.map((t) => ({
            key: t.key,
            label: t.label,
            icon: t.icon,
            href: deviceTabPath(device.id, t.key),
          }))}
        />
      </div>

      {tab === "overview" && (
        <div className="ui-device-overview">
          {device.config_drift && (
            <Card
              icon={<GitCompareArrows size={17} />}
              tone="amber"
              title="Changed outside OpenManage"
              subtitle="Its settings differ from the last saved snapshot."
              action={
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Eye size={14} />}
                  onClick={() => onReviewChanges(device)}
                >
                  Review changes
                </Button>
              }
            >
              <p className="muted">
                Review the diff before the next change, or restore a known backup.
              </p>
            </Card>
          )}
          <ChangesCard deviceId={device.id} role={role} limit={10} />
          {role === "admin" && device.has_key && <SetupPreview device={device} />}
          <div className="ui-home-kpis">
            <KpiTile
              compact
              label="Clients"
              value={connectedRows.length}
              icon={<Users size={16} />}
              tone="green"
              footer={
                <span>{connectedRows.length ? "Connected now" : "No connected clients"}</span>
              }
            />
            <KpiTile
              compact
              label="Status"
              value={statusText[device.status]}
              icon={<CircleCheck size={16} />}
              tone={
                statusTone[device.status] === "ok"
                  ? "green"
                  : statusTone[device.status] === "bad"
                    ? "red"
                    : "amber"
              }
              footer={<span>{device.has_key ? "SSH key installed" : "Not connected yet"}</span>}
            />
            <KpiTile
              compact
              label="Role"
              value={device.role === "router" ? "Main router" : "Access point"}
              icon={device.role === "router" ? <Router size={16} /> : <Wifi size={16} />}
              tone={device.role === "router" ? "blue" : "violet"}
              footer={<span>{device.dhcp_host ? "DHCP host" : "Not the DHCP host"}</span>}
            />
            <KpiTile
              compact
              label="Last check"
              value={checks[0] ? timeAgo(checks[0].finished_at) : "Never"}
              icon={<Stethoscope size={16} />}
              tone="cyan"
              footer={
                <span>
                  {checks[0]
                    ? (statusText[checks[0].status as Device["status"]] ?? checks[0].status)
                    : "Run the first check"}
                </span>
              }
            />
          </div>

          <div className="ui-home-split">
            <Card
              icon={<Users size={16} />}
              tone="green"
              title="Connected clients"
              subtitle={
                connectedRows.length
                  ? "Wi-Fi and Ethernet, from the last poll"
                  : "Client tracking may be off"
              }
              action={
                <Button size="sm" variant="ghost" onClick={() => navigate("/wifi?tab=clients")}>
                  Open Wi-Fi
                </Button>
              }
            >
              <DataTable
                rows={connectedRows}
                rowKey={(r) => r.key}
                empty={
                  <EmptyState
                    icon={<Users size={20} />}
                    tone="green"
                    title={
                      device.wifi_absent
                        ? "This device has no Wi-Fi radios or wired clients."
                        : "No connected clients in the last poll."
                    }
                  />
                }
                columns={[
                  {
                    key: "client",
                    label: "Client",
                    render: (r) => (
                      <div>
                        <b>{r.name}</b>
                        <small className="muted mono">{r.mac}</small>
                      </div>
                    ),
                  },
                  {
                    key: "interface",
                    label: "Interface",
                    render: (r) => (
                      <div>
                        <b>{r.iface}</b>
                        {r.ifaceRaw && <small className="muted mono">{r.ifaceRaw}</small>}
                      </div>
                    ),
                  },
                  {
                    key: "signal",
                    label: "Signal",
                    render: (r) =>
                      r.wired ? (
                        <span className="muted">Wired</span>
                      ) : r.signal === null ? (
                        "-"
                      ) : (
                        <span className="ui-signal-text">
                          <SignalBars dbm={r.signal} />
                          <span>{r.signal} dBm</span>
                        </span>
                      ),
                  },
                  {
                    key: "seen",
                    label: "Last seen",
                    render: (r) =>
                      r.wired ? <span className="muted">now</span> : timeAgo(r.lastSeen ?? ""),
                  },
                ]}
              />
            </Card>
            <Card icon={<Router size={16} />} tone="indigo" title="Details">
              <dl className="ui-dl">
                <div>
                  <dt>Address</dt>
                  <dd className="mono">{device.address}</dd>
                </div>
                <div>
                  <dt>Model</dt>
                  <dd>{device.model || "Not set"}</dd>
                </div>
                <div>
                  <dt>Software</dt>
                  <dd>{device.firmware || "Not set"}</dd>
                </div>
                <div>
                  <dt>Last seen</dt>
                  <dd>{device.has_key ? timeAgo(device.last_seen_at) : "Never"}</dd>
                </div>
                <div>
                  <dt>Connection</dt>
                  <dd>{device.has_key ? "SSH key" : "Not connected"}</dd>
                </div>
              </dl>
            </Card>
          </div>

          <div className="ui-home-split">
            <Card
              icon={<Stethoscope size={16} />}
              tone="teal"
              title="Checks, last 24 hours"
              subtitle={
                checks.length
                  ? checks.filter((c) => c.status === "online").length +
                    " of " +
                    checks.length +
                    " passed"
                  : "No checks recorded yet"
              }
            >
              {recent.length >= 6 ? (
                <>
                  <BarStrip
                    values={recent.map((c) =>
                      c.status === "online" ? 1 : c.status === "degraded" ? 0.55 : 0.15,
                    )}
                    tone="teal"
                  />
                  <div className="ui-home-legend">
                    <StatusPill tone="ok">Passed</StatusPill>
                    <StatusPill tone="warn">Warning</StatusPill>
                    <StatusPill tone="bad">Failed</StatusPill>
                  </div>
                </>
              ) : recent.length ? (
                <p className="muted">
                  {recent.filter((c) => c.status === "online").length} of {recent.length} passed.
                  The history chart appears after 6 checks.
                </p>
              ) : (
                <EmptyState
                  icon={<Stethoscope size={20} />}
                  tone="teal"
                  title="Run a check to start this device's history."
                  action={<Button onClick={() => onHealthCheck(device)}>Run check</Button>}
                />
              )}
            </Card>
            {showWifiCard && (
              <Card
                icon={<Wifi size={16} />}
                tone="violet"
                title="No Wi-Fi on this device?"
                subtitle={
                  device.wifi_absent
                    ? "Wi-Fi warnings are hidden for this device"
                    : "Hide Wi-Fi warnings for a device that has no radios. You can turn them back on."
                }
              >
                <Button size="sm" onClick={() => onSetWifiAbsent(device, !device.wifi_absent)}>
                  {device.wifi_absent ? "Show Wi-Fi warnings" : "Hide Wi-Fi warnings"}
                </Button>
              </Card>
            )}
          </div>

          {canWrite && <MaintenanceCard device={device} />}
          {(role === "admin" || role === "operator") && (
            <DevicePortsCard device={device} role={role} refreshKey={portsRefresh} />
          )}
          {role === "admin" && (
            <DeviceWiringCard device={device} onSaved={() => setPortsRefresh((n) => n + 1)} />
          )}
          {!device.has_key && (
            <Card
              icon={<CircleCheck size={16} />}
              tone="green"
              title="Connect this device to manage it"
              subtitle="Once connected you can see its settings, back it up and update it."
            >
              <Button
                variant="primary"
                icon={<KeyRound size={16} />}
                onClick={() => onEnroll(device)}
              >
                Connect device
              </Button>
            </Card>
          )}
        </div>
      )}

      {tab === "settings" &&
        (role === "admin" ? (
          <DeviceSettings devices={devices} role={role} simple={simple} />
        ) : (
          <div className="notice">Device settings are available to administrators.</div>
        ))}
      {tab === "backups" && (
        <DeviceBackups
          devices={single}
          role={role}
          settings={savedSettings}
          onChanged={onChanged}
        />
      )}
      {tab === "updates" && (
        <>
          <DeviceFirmware view="update" devices={single} role={role} onChanged={onChanged} />
          {role === "admin" && device.has_key && device.role !== "router" && (
            <WifiPackageUpgrade device={device} onChanged={onChanged} />
          )}
          <details className="table-card plan-details">
            <summary className="table-meta">
              <span className="plan-details-title">
                <Package size={15} /> Advanced: installed software
              </span>
              <span className="plan-details-hint">
                <span className="plan-details-copy">
                  Packages, feeds and the desired package set
                </span>
                <ChevronDown size={16} className="plan-details-chevron" />
              </span>
            </summary>
            <DeviceFirmware view="advanced" devices={single} role={role} onChanged={onChanged} />
          </details>
        </>
      )}
      <ActivityWindow
        device={device}
        open={activityOpen}
        onOpenChange={setActivityOpen}
        onRunningChange={setActivityRunning}
      />
    </div>
  );
}
