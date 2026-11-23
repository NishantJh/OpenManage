import ChangesCard from "./ChangesCard";
import SetupPreview from "./SetupPreview";
import { useEffect, useState } from "react";
import {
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
  SlidersHorizontal,
  MoreHorizontal,
  ShieldCheck,
  Stethoscope,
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
  DeviceBackup,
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
import DevicePortsCard from "./DevicePortsCard";
import WifiPackageUpgrade from "./WifiPackageUpgrade";
import { DeviceArt, artKind } from "./ui/DeviceArt";
import { PHONE_QUERY, useMediaQuery } from "./ui/media";
import {
  BarStrip,
  SignalBars,
  Button,
  Callout,
  Card,
  DataTable,
  EmptyState,
  Menu,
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
  const [lastBackup, setLastBackup] = useState<string | null>(null);
  const phone = useMediaQuery(PHONE_QUERY);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [backupBusy, setBackupBusy] = useState(false),
    [backupMsg, setBackupMsg] = useState<{ tone: "ok" | "error"; text: string } | null>(null);
  const [activityOpen, setActivityOpen] = useState(false),
    [activityRunning, setActivityRunning] = useState(false);
  const [settingsRead, setSettingsRead] = useState<{ at: string; source: string } | null>(null);
  useEffect(() => {
    setActivityOpen(false);
    setActivityRunning(false);
    setBackupMsg(null);
    setLastBackup(null);
    setSettingsRead(null);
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
      if (role === "admin") {
        try {
          const list = await apiJSON<DeviceBackup[]>(
            "/api/devices/" + encodeURIComponent(device.id) + "/backups",
            "GET",
            undefined,
            "Could not load backups",
          );
          if (live) setLastBackup(list[0]?.captured_at ?? null);
        } catch {
          /* the header shows a dash without it */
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
      setLastBackup(r.backup.captured_at);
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
  const compactHeader = tab === "settings";
  const readSource =
    settingsRead?.source === "backup"
      ? "a backup"
      : settingsRead?.source === "poll" || settingsRead?.source === "refresh"
        ? "the device"
        : settingsRead?.source;
  const compactMeta = [
    device.model,
    device.address,
    "Updated " +
      timeAgo(settingsRead?.at ?? device.last_seen_at) +
      (readSource ? ", from " + readSource : ""),
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <div className="device-page">
      {back}
      <div className={"ui-device-header" + (compactHeader ? " ui-device-header-compact" : "")}>
        <span className="ui-device-art">
          <DeviceArt
            kind={artKind(device.role, device.model)}
            state={
              device.status === "online"
                ? device.config_drift
                  ? "attention"
                  : "online"
                : device.status === "offline"
                  ? "offline"
                  : "attention"
            }
            size={compactHeader ? 48 : 88}
            label={device.name}
          />
        </span>
        <div className="ui-device-title">
          <div className="ui-device-name">
            <h1>{device.name}</h1>
            <StatusPill tone={statusTone[device.status]}>{statusText[device.status]}</StatusPill>
            {!compactHeader && device.config_drift && <StatusPill tone="warn">Changed</StatusPill>}
            {!compactHeader && (
              <StatusPill tone={device.role === "router" ? "info" : "mute"} dot={false}>
                {device.role === "router" ? "Main router" : "Access point"}
              </StatusPill>
            )}
          </div>
          {compactHeader ? (
            <p className="ui-device-meta">{compactMeta}</p>
          ) : (
            <>
              {device.model && <p>{device.model}</p>}
              <dl className="ui-device-facts">
                <div>
                  <dt>Address</dt>
                  <dd className="mono">{device.address}</dd>
                </div>
                <div>
                  <dt>Firmware</dt>
                  <dd>{device.firmware || "Not set"}</dd>
                </div>
                <div>
                  <dt>Connected</dt>
                  <dd>
                    {connectedRows.length} client{connectedRows.length === 1 ? "" : "s"}
                  </dd>
                </div>
                <div>
                  <dt>Last seen</dt>
                  <dd>{device.has_key ? timeAgo(device.last_seen_at) : "Never"}</dd>
                </div>
                {role === "admin" && device.has_key && (
                  <div>
                    <dt>Last backup</dt>
                    <dd>{lastBackup ? timeAgo(lastBackup) : "None yet"}</dd>
                  </div>
                )}
              </dl>
            </>
          )}
        </div>
        {compactHeader ? (
          role === "admin" ? (
            <span className="settings-assure">
              <ShieldCheck size={14} /> Every change can undo itself
            </span>
          ) : (
            <span className="read-only-tag">View only</span>
          )
        ) : (
          <div className="ui-page-actions">
            {device.has_key ? (
              <>
                {!phone && (
                  <Button
                    icon={<DatabaseBackup size={16} />}
                    disabled={backupBusy || !canWrite}
                    onClick={() => void backUpNow(device)}
                  >
                    {backupBusy ? "Backing up…" : "Back up now"}
                  </Button>
                )}
                <Button
                  variant={phone ? "primary" : undefined}
                  icon={<Stethoscope size={16} />}
                  disabled={healthBusy}
                  onClick={() => onHealthCheck(device)}
                >
                  Run check
                </Button>
              </>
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
            {(device.has_key || role === "admin") && (
              <Menu
                label=""
                icon={<MoreHorizontal size={16} />}
                ariaLabel="More actions"
                items={[
                  ...(device.has_key && phone
                    ? [
                        {
                          label: backupBusy ? "Backing up…" : "Back up now",
                          disabled: backupBusy || !canWrite,
                          onSelect: () => void backUpNow(device),
                        },
                      ]
                    : []),
                  ...(device.has_key
                    ? [
                        {
                          label: activityRunning ? "Activity (a command is running)" : "Activity",
                          onSelect: () => setActivityOpen(true),
                        },
                      ]
                    : []),
                  ...(role === "admin"
                    ? [
                        {
                          label: "Remove device",
                          danger: true,
                          onSelect: () => setConfirmRemove(true),
                        },
                      ]
                    : []),
                ]}
              />
            )}
          </div>
        )}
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
          {role === "admin" && device.has_key && <SetupPreview device={device} />}
          <div className="ui-home-split ui-device-split">
            <div className="ui-device-col">
              {(role === "admin" || role === "operator") && (
                <DevicePortsCard device={device} role={role} />
              )}
              <Card
                icon={<Users size={16} />}
                tone="green"
                title="Connected now"
                subtitle={
                  connectedRows.length
                    ? `${wifiRows.length} on Wi-Fi, ${wiredRows.length} by cable`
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
            </div>
            <div className="ui-device-col">
              <Card
                icon={<Stethoscope size={16} />}
                tone="teal"
                title="Health"
                subtitle={
                  checks.length
                    ? "Checks, last 24 hours: " +
                      checks.filter((c) => c.status === "online").length +
                      " of " +
                      checks.length +
                      " passed. Last check " +
                      timeAgo(checks[0].finished_at)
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
              <ChangesCard deviceId={device.id} role={role} limit={10} />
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
              {canWrite && <MaintenanceCard device={device} />}
            </div>
          </div>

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
          <DeviceSettings devices={devices} role={role} simple={simple} onRead={setSettingsRead} />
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
          <DeviceFirmware
            view="update"
            devices={single}
            role={role}
            singleDevice
            onChanged={onChanged}
          />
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
