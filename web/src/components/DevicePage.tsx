import { useClientDetails } from "./ClientLinks";
import TrackingOff, { useTracking } from "./TrackingOff";
import { statusText, statusTone } from "../deviceStatus";
import ChangesCard from "./ChangesCard";
import SetupPreview from "./SetupPreview";
import ApSpeedCard from "./apspeed/ApSpeedCard";
import KickClientButton from "./KickClientButton";
import DeviceDetailDrawer from "./clients/DeviceDetailDrawer";
import { bandChannel } from "../bandChannel";
import { Gauge } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import {
  Activity,
  ArrowLeft,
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
  Terminal,
  Trash2,
  Users,
  Wifi,
  Wand2,
} from "lucide-react";
import type { ReactNode } from "react";
import { apiJSON } from "../api";
import { useNetworkState, useSharedUsage } from "../networkState";
import { deviceTabPath, navigate } from "../nav";
import type { DeviceTab } from "../nav";
import type {
  AttentionItem,
  BackupResult,
  ClientUsage,
  ClientUsageView,
  DeviceBackup,
  Device,
  DeviceCapabilities,
  HealthDetail,
  MeshView,
  MonitoringCheck,
  MonitoringSettings,
  Role,
} from "../types";
import ActivityWindow from "./ActivityWindow";
import DeviceBackups from "./DeviceBackups";
import DeviceFirmware from "./DeviceFirmware";
import DeviceHealthCard from "./DeviceHealthCard";
import { deviceReadText, newestReadAt } from "./deviceHealth";
import DeviceRadiosCard from "./DeviceRadiosCard";
import DeviceSettings from "./DeviceSettings";
import StatusTab from "./devices/StatusTab";
import ToolsTab from "./devices/ToolsTab";
import StatusLightCard from "./devices/StatusLightCard";
import MaintenanceCard from "./MaintenanceCard";
import DevicePortsCard from "./DevicePortsCard";
import WifiPackageUpgrade from "./WifiPackageUpgrade";
import WpadAtAdd from "./mesh/WpadAtAdd";
import DeviceRename from "./DeviceRename";
import WifiLinkFlow from "./mesh/WifiLinkFlow";
import WifiLinkHealthCard from "./mesh/WifiLinkHealthCard";
import { linkByWifiUnavailableReason, shouldShowLinkByWifiAction } from "./mesh/wifiLinkHelpers";
import { DeviceArt, artKind } from "./ui/DeviceArt";
import { PHONE_QUERY, useMediaQuery } from "./ui/media";
import {
  SignalBars,
  BrandBadge,
  Button,
  Callout,
  Card,
  ClientTypeIcon,
  DataTable,
  EmptyState,
  Menu,
  StatusPill,
  Tabs,
  WidgetBoundary,
  timeAgo,
  Chevron,
  Loading,
} from "./ui";
import { bytesText } from "./ui/format";
import { firmwareReadyFromAttention } from "./deviceFirmwareReady";

const tabs: { key: DeviceTab; label: string; icon: ReactNode }[] = [
  { key: "overview", label: "Overview", icon: <LayoutDashboard size={16} /> },
  { key: "settings", label: "Settings", icon: <SlidersHorizontal size={16} /> },
  { key: "status", label: "Status", icon: <Activity size={16} /> },
  { key: "tools", label: "Tools", icon: <Terminal size={16} /> },
  { key: "backups", label: "Backups", icon: <DatabaseBackup size={16} /> },
  { key: "updates", label: "Firmware", icon: <Download size={16} /> },
];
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
  healthDetail?: HealthDetail;
  attentionItems: AttentionItem[];
  onHealthCheck: (d: Device) => void;
  onEnroll: (d: Device) => void;
  onRemove: (d: Device) => void;
  onReviewChanges: (d: Device) => void;
  onSetWifiAbsent: (d: Device, absent: boolean) => unknown;
  onAddRouter?: () => void;
  routerSetupUnlocked?: boolean;
  onSetupRouter?: (d: Device) => void;
  onChanged: () => void;
  meshView?: MeshView | null;
};

export default function DevicePage({
  device,
  loading,
  tab,
  role,
  devices,
  savedSettings,
  healthBusy,
  healthDetail,
  attentionItems,
  onHealthCheck,
  onEnroll,
  onRemove,
  onReviewChanges,
  onSetWifiAbsent,
  onAddRouter,
  routerSetupUnlocked = false,
  onSetupRouter,
  onChanged,
  meshView: meshViewProp,
}: Props) {
  const networkState = useNetworkState().state;
  const snapshotClients = networkState?.clients;
  const [tracking, recheckTracking] = useTracking("client");
  const clients = (snapshotClients ?? []).filter((c) => c.device_id === device?.id && c.connected);
  const sharedUsage = useSharedUsage();
  const usage = (sharedUsage?.interfaces ?? []).filter((i) => i.device_id === device?.id);
  const [usageClients, setUsageClients] = useState<ClientUsage[]>([]);
  const [checks, setChecks] = useState<MonitoringCheck[]>([]);
  const [lastBackup, setLastBackup] = useState<string | null>(null);
  const [detailClient, setDetailClient] = useState<{
    id: string;
    label: string;
    type?: string;
    vendor?: string;
  } | null>(null);
  const { clientLink, drawer } = useClientDetails();
  const phone = useMediaQuery(PHONE_QUERY);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [backupBusy, setBackupBusy] = useState(false),
    [backupMsg, setBackupMsg] = useState<{ tone: "ok" | "error"; text: string } | null>(null);
  const [activityOpen, setActivityOpen] = useState(false),
    [activityRunning, setActivityRunning] = useState(false);
  const [settingsRead, setSettingsRead] = useState<{ at: string; source: string } | null>(null);
  const [fetchedMeshView, setFetchedMeshView] = useState<MeshView | null>(null);
  const [wifiLinkOpen, setWifiLinkOpen] = useState(false);
  // Simple mode has no Tools tab, so "Find this device" is offered from More actions.
  const [locateCaps, setLocateCaps] = useState<DeviceCapabilities | null>(null);
  const [locating, setLocating] = useState(false);
  const [locateMsg, setLocateMsg] = useState("");
  const [backupTick, setBackupTick] = useState(0);
  const locateTimer = useRef<number | null>(null);
  const effectiveMeshView = meshViewProp !== undefined ? meshViewProp : fetchedMeshView;
  useEffect(() => {
    setActivityOpen(false);
    setActivityRunning(false);
    setBackupMsg(null);
    setLastBackup(null);
    setSettingsRead(null);
    setFetchedMeshView(null);
    setWifiLinkOpen(false);
    setLocating(false);
    setLocateMsg("");
    if (locateTimer.current) window.clearTimeout(locateTimer.current);
  }, [device?.id]);
  useEffect(() => {
    if (!device) return;
    let live = true;
    apiJSON<DeviceCapabilities>(
      "/api/devices/" + encodeURIComponent(device.id) + "/capabilities",
      "GET",
      undefined,
      "Could not load capabilities",
    )
      .then((data) => live && setLocateCaps(data))
      .catch(() => live && setLocateCaps(null));
    return () => {
      live = false;
    };
  }, [device?.id]);
  // The stored detail (scheduled checks and earlier manual checks) fills the Health card before
  // anyone presses Run check. A check run here replaces it.
  const [storedHealth, setStoredHealth] = useState<HealthDetail | null>(null);
  useEffect(() => {
    setStoredHealth(null);
    if (!device || role === "readonly") return;
    let live = true;
    apiJSON<{ detail: HealthDetail | null }>(
      "/api/devices/" + encodeURIComponent(device.id) + "/health-detail",
      "GET",
      undefined,
      "Could not load stored health",
    )
      .then((r) => live && setStoredHealth(r.detail))
      .catch(() => live && setStoredHealth(null));
    return () => {
      live = false;
    };
  }, [device?.id, role, healthDetail]);
  useEffect(() => {
    if (!device) return;
    let live = true;
    const tasks: Promise<void>[] = [];
    if (role !== "readonly") {
      tasks.push(
        apiJSON<ClientUsageView>(
          "/api/usage/clients?hours=24",
          "GET",
          undefined,
          "Could not load client usage",
        )
          .then((uc) => {
            if (live) setUsageClients(uc.clients);
          })
          .catch(() => {
            /* the Today column stays empty without usage */
          }),
      );
    }
    if (role === "admin") {
      tasks.push(
        apiJSON<DeviceBackup[]>(
          "/api/devices/" + encodeURIComponent(device.id) + "/backups",
          "GET",
          undefined,
          "Could not load backups",
        )
          .then((list) => {
            if (live) setLastBackup(list[0]?.captured_at ?? null);
          })
          .catch(() => {
            /* the header shows a dash without it */
          }),
      );
    }
    tasks.push(
      apiJSON<MonitoringCheck[]>(
        "/api/monitoring/history?limit=50",
        "GET",
        undefined,
        "Could not load checks",
      )
        .then((history) => {
          if (live) setChecks(history.filter((c) => c.device_id === device.id));
        })
        .catch(() => {
          /* checks are optional */
        }),
    );
    if (
      (device.role === "access_point" || device.role === "router") &&
      meshViewProp === undefined
    ) {
      tasks.push(
        apiJSON<MeshView>(
          "/api/network/mesh",
          "GET",
          undefined,
          "Could not load Wi-Fi link readiness",
        )
          .then((mv) => {
            if (live) setFetchedMeshView(mv);
          })
          .catch(() => {
            /* Wi-Fi link card stays hidden when unavailable */
          }),
      );
    }
    void Promise.all(tasks);
    return () => {
      live = false;
    };
  }, [device?.id, device?.role, meshViewProp, role, backupTick]);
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
      if (r?.backup?.captured_at) setLastBackup(r.backup.captured_at);
      onChanged();
    } catch (e) {
      setBackupMsg({ tone: "error", text: e instanceof Error ? e.message : "Backup failed" });
    } finally {
      setBackupBusy(false);
    }
  }
  const canWrite = role === "admin" || role === "operator";
  // locate blinks the device's status light for 30 seconds, or stops it early. It is the
  // same call the Tools tab makes; Simple mode offers it from More actions.
  async function locate() {
    if (!device) return;
    const stop = locating;
    setLocateMsg("");
    try {
      await apiJSON<{ led: string }>(
        "/api/devices/" + encodeURIComponent(device.id) + "/locate",
        "POST",
        { stop },
        "Could not reach the status light",
      );
      setLocating(!stop);
      setLocateMsg(
        stop
          ? "The status light is back to normal."
          : "The status light blinks for 30 seconds so you can tell this device apart.",
      );
      if (locateTimer.current) window.clearTimeout(locateTimer.current);
      if (!stop) {
        locateTimer.current = window.setTimeout(() => {
          setLocating(false);
          setLocateMsg("");
        }, 31000);
      }
    } catch (e) {
      setLocateMsg(e instanceof Error ? e.message : "Could not reach the status light");
    }
  }
  type ClientRow = {
    key: string;
    name: string;
    how: string;
    signal: number | null;
    today: number | null;
    wired: boolean;
    clientId?: string;
    type?: string;
    vendor?: string;
  };
  const usageBytes = new Map<string, number>();
  for (const u of usageClients) {
    const total = u.up_bytes + u.down_bytes;
    usageBytes.set(u.mac_hint, total);
    usageBytes.set(u.name.toLowerCase(), total);
  }
  const todayFor = (mac: string, name: string) =>
    usageBytes.get(mac) ?? usageBytes.get(name.toLowerCase()) ?? null;
  const bandText = (label: string | undefined, fallback: string) => {
    const band = label?.split(" · ").pop();
    return band || fallback;
  };
  const wifiRows: ClientRow[] = clients.map((c) => ({
    key: "w-" + c.id,
    name: c.label || c.name || "Unnamed device",
    how: bandChannel(c) || bandText(c.interface_label, "Wi-Fi"),
    signal: c.signal_dbm,
    today: todayFor(c.mac_hint, c.label || c.name || ""),
    wired: false,
    clientId: c.id,
    type: c.type,
    vendor: c.vendor,
  }));
  const known = new Set(clients.map((c) => c.mac_hint));
  const wiredRows: ClientRow[] = [];
  for (const row of usage) {
    if (row.kind !== "port") continue;
    for (const c of row.clients ?? []) {
      if (known.has(c.mac_hint)) continue;
      known.add(c.mac_hint);
      wiredRows.push({
        key: "e-" + c.mac_hint,
        name: c.name || "Unnamed device",
        how: "Cable · " + row.name.toUpperCase(),
        signal: null,
        today: todayFor(c.mac_hint, c.name || ""),
        wired: true,
        type: "wired",
      });
    }
  }
  const connectedRows = [...wifiRows, ...wiredRows];
  const nameCell = (r: ClientRow) =>
    r.clientId ? clientLink({ id: r.clientId, type: r.type, vendor: r.vendor }, r.name) : r.name;
  // Any device the admin manages may be marked as not using Wi-Fi; the choice always stays reachable,
  // whatever the last poll saw (a router can have radios and still not use them).
  const showWifiCard = role === "admin";
  const readyUpdate = firmwareReadyFromAttention(attentionItems, device.id);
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
      timeAgo(newestReadAt(device.last_seen_at, settingsRead?.at)) +
      (readSource ? ", from " + readSource : ""),
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <div className="device-page">
      {back}
      <section
        className={"ui-card ui-device-header" + (compactHeader ? " ui-device-header-compact" : "")}
        aria-labelledby="device-title"
      >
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
            size={compactHeader ? 48 : 112}
            label={device.name}
          />
        </span>
        <div className="ui-device-title">
          <div className="ui-device-name">
            <h1 id="device-title">{device.name}</h1>
            {canWrite && !compactHeader && <DeviceRename device={device} onChanged={onChanged} />}
            <StatusPill tone={statusTone[device.status]}>{statusText[device.status]}</StatusPill>
            {!compactHeader && device.config_drift && <StatusPill tone="warn">Changed</StatusPill>}
            {!compactHeader && (
              <StatusPill tone={device.role === "router" ? "info" : "mute"} dot={false}>
                {device.role === "router" ? "Main router" : "Access point"}
              </StatusPill>
            )}
          </div>
          <p className="ui-device-meta">
            {compactHeader
              ? compactMeta
              : (device.model || "Model not set") +
                " · " +
                deviceReadText({
                  status: device.status,
                  lastSeenAt: device.last_seen_at,
                  readAt: settingsRead?.at,
                })}
          </p>
          {!compactHeader && (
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
              {role === "admin" && device.has_key && (
                <div>
                  <dt>Last backup</dt>
                  <dd>{lastBackup ? timeAgo(lastBackup) : "None yet"}</dd>
                </div>
              )}
            </dl>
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
                    busy={backupBusy}
                    icon={<DatabaseBackup size={16} />}
                    disabled={backupBusy || !canWrite}
                    onClick={() => backUpNow(device)}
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
                          onSelect: () => backUpNow(device),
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
                  ...(showWifiCard
                    ? [
                        {
                          label: device.wifi_absent
                            ? "Show Wi-Fi warnings"
                            : "No Wi-Fi used: hide Wi-Fi warnings",
                          onSelect: () => onSetWifiAbsent(device, !device.wifi_absent),
                        },
                      ]
                    : []),
                  ...(canWrite && locateCaps?.locate_led
                    ? [
                        {
                          label: locating ? "Stop blinking the light" : "Find this device",
                          onSelect: () => locate(),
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
      </section>

      {phone && backupBusy && <Loading label="Backing up…" />}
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
      {locateMsg && (
        <Callout tone={locating ? "info" : "ok"} className="ui-gap-bottom">
          {locateMsg}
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
        <WidgetBoundary name="Device overview">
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
            <div className="ui-home-split ui-device-split">
              <div className="ui-device-col">
                {readyUpdate && (
                  <div className="ui-firmware-ready">
                    <span className="ui-tile ui-tile-blue">
                      <Download size={18} />
                    </span>
                    <div>
                      <b>Firmware {readyUpdate.version} is ready for this device</b>
                      <p>
                        Takes about 4 minutes. Wi-Fi here is off while it restarts. A backup is
                        taken first.
                      </p>
                    </div>
                    <Button
                      variant="primary"
                      onClick={() => navigate(deviceTabPath(device.id, "updates"))}
                    >
                      Review update
                    </Button>
                  </div>
                )}
                {(role === "admin" || role === "operator") && (
                  <DevicePortsCard device={device} role={role} />
                )}
                {device.status !== "offline" && <StatusLightCard deviceId={device.id} />}
                <Card
                  icon={<Users size={16} />}
                  tone="green"
                  title="Connected now"
                  subtitle={
                    connectedRows.length
                      ? `${wifiRows.length} on Wi-Fi, ${wiredRows.length} by cable`
                      : "No clients seen"
                  }
                  action={
                    <Button size="sm" variant="ghost" onClick={() => navigate("/wifi?tab=clients")}>
                      All clients
                    </Button>
                  }
                >
                  {tracking === false && <TrackingOff kind="client" onOn={recheckTracking} />}
                  {tracking === false && connectedRows.length === 0 ? null : phone ? (
                    <div className="ui-client-list">
                      {connectedRows.map((r) => (
                        <div className="ui-client-row" key={r.key}>
                          <div className="ui-client-name">
                            <ClientTypeIcon type={r.type} />
                            <b>{nameCell(r)}</b>
                            <BrandBadge vendor={r.vendor} />
                          </div>
                          {r.clientId && (
                            <div className="ui-cluster">
                              <Button
                                size="sm"
                                variant="ghost"
                                onClick={() =>
                                  setDetailClient({
                                    id: r.clientId!,
                                    label: r.name === "Unnamed device" ? "Device" : r.name,
                                    type: r.type,
                                    vendor: r.vendor,
                                  })
                                }
                              >
                                Details
                              </Button>
                              <KickClientButton
                                clientId={r.clientId}
                                label={r.name === "Unnamed device" ? "this device" : r.name}
                                connected
                                role={role}
                              />
                            </div>
                          )}
                          <span className="ui-client-today num">
                            {r.today === null ? "—" : bytesText(r.today)}
                          </span>
                          <span className="ui-client-how">
                            {r.how}
                            {!r.wired && r.signal !== null && (
                              <>
                                {" · "}
                                <SignalBars dbm={r.signal} />
                              </>
                            )}
                          </span>
                        </div>
                      ))}
                    </div>
                  ) : (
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
                          label: "Device",
                          className: "ui-table-name",
                          render: (r) => (
                            <div className="client-cell">
                              <ClientTypeIcon type={r.type} />
                              <div>
                                <b>
                                  {nameCell(r)} <BrandBadge vendor={r.vendor} />
                                </b>
                                {r.vendor && <small className="muted">{r.vendor}</small>}
                              </div>
                            </div>
                          ),
                        },
                        {
                          key: "how",
                          label: "How",
                          render: (r) => <span className="muted">{r.how}</span>,
                        },
                        {
                          key: "signal",
                          label: "Signal",
                          render: (r) =>
                            r.wired ? (
                              <span className="muted">Wired</span>
                            ) : r.signal === null ? (
                              <span className="muted">—</span>
                            ) : (
                              <SignalBars dbm={r.signal} />
                            ),
                        },
                        {
                          key: "today",
                          label: "Today",
                          render: (r) =>
                            r.today === null ? (
                              <span className="muted">—</span>
                            ) : (
                              <span className="num">{bytesText(r.today)}</span>
                            ),
                        },
                        {
                          key: "kick",
                          label: "",
                          render: (r) =>
                            r.clientId ? (
                              <div className="ui-cluster">
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  onClick={() =>
                                    setDetailClient({
                                      id: r.clientId!,
                                      label: r.name === "Unnamed device" ? "Device" : r.name,
                                      type: r.type,
                                      vendor: r.vendor,
                                    })
                                  }
                                >
                                  Details
                                </Button>
                                <KickClientButton
                                  clientId={r.clientId}
                                  label={r.name === "Unnamed device" ? "this device" : r.name}
                                  connected
                                  role={role}
                                />
                              </div>
                            ) : null,
                        },
                      ]}
                    />
                  )}
                </Card>
              </div>
              <div className="ui-device-col">
                <DeviceRadiosCard deviceId={device.id} clients={clients} role={role} />
                <DeviceHealthCard
                  checks={checks}
                  detail={healthDetail ?? storedHealth}
                  busy={healthBusy}
                  onRun={() => onHealthCheck(device)}
                />
                <WifiLinkHealthCard
                  device={device}
                  role={role}
                  meshView={effectiveMeshView}
                  onOpenFlow={() => setWifiLinkOpen(true)}
                />
                <ChangesCard deviceId={device.id} role={role} limit={4} />
                <ApSpeedCard role={role} device={device} devices={devices} />
                {device.role === "router" && role === "admin" && (
                  <Card
                    icon={<Gauge size={17} />}
                    tone="blue"
                    title="Speed & smart queue"
                    action={
                      <Button
                        size="sm"
                        variant="secondary"
                        onClick={() => navigate("/internet?tab=sqm")}
                      >
                        Open
                      </Button>
                    }
                  >
                    <p className="muted">
                      Keep calls and games smooth when your internet is busy. Smart queue setup and
                      tuning live under Internet &gt; Speed &amp; smart queue.
                    </p>
                  </Card>
                )}
                {role === "admin" &&
                  (routerSetupUnlocked && device.role === "router" && onSetupRouter ? (
                    <Card
                      icon={<Wand2 size={17} />}
                      tone="violet"
                      title="Set up this router"
                      subtitle="Guided internet, home address range, Wi-Fi and device password."
                      action={
                        <Button size="sm" onClick={() => onSetupRouter(device)}>
                          Set up this router
                        </Button>
                      }
                    >
                      <p className="muted">Nothing changes until you confirm the preview.</p>
                    </Card>
                  ) : (
                    device.has_key && (
                      <SetupPreview
                        device={device}
                        compact
                        meshView={effectiveMeshView}
                        onOpenWifiLink={() => setWifiLinkOpen(true)}
                      />
                    )
                  ))}
                {shouldShowLinkByWifiAction(role, device, effectiveMeshView) && (
                  <Card
                    icon={<Wifi size={16} aria-hidden="true" />}
                    tone="violet"
                    title="Link by Wi-Fi"
                    subtitle="Connect wirelessly when no cable reaches this spot."
                    action={
                      <Button size="sm" onClick={() => setWifiLinkOpen(true)}>
                        Link by Wi-Fi
                      </Button>
                    }
                  >
                    <p className="muted">
                      Use a cable if you can. Start a guided check to bridge this device over Wi-Fi.
                    </p>
                  </Card>
                )}
                {linkByWifiUnavailableReason(role, device, effectiveMeshView) && (
                  <Card
                    icon={<Wifi size={16} aria-hidden="true" />}
                    tone="gray"
                    title="Link by Wi-Fi"
                    subtitle="Not available for this device."
                  >
                    <p className="muted">
                      {linkByWifiUnavailableReason(role, device, effectiveMeshView)}
                    </p>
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
        </WidgetBoundary>
      )}

      {tab === "settings" && (
        <WidgetBoundary name="Device settings">
          {role === "admin" ? (
            <DeviceSettings
              devices={devices}
              role={role}
              onAddRouter={onAddRouter}
              onRead={setSettingsRead}
            />
          ) : (
            <Callout tone="info">Device settings are available to administrators.</Callout>
          )}
        </WidgetBoundary>
      )}
      {tab === "status" && <StatusTab deviceId={device.id} role={role} />}
      {tab === "tools" && <ToolsTab deviceId={device.id} />}
      {tab === "backups" && (
        <WidgetBoundary name="Device backups">
          <DeviceBackups
            devices={single}
            role={role}
            settings={savedSettings}
            onChanged={() => {
              setBackupTick((t) => t + 1);
              onChanged();
            }}
          />
        </WidgetBoundary>
      )}
      {tab === "updates" && (
        <WidgetBoundary name="Device firmware">
          <>
            <DeviceFirmware
              view="update"
              devices={single}
              role={role}
              singleDevice
              onChanged={onChanged}
            />
            {role === "admin" && device.has_key && device.role === "router" && (
              <WpadAtAdd device={device} />
            )}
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
                  <Chevron />
                </span>
              </summary>
              <DeviceFirmware view="advanced" devices={single} role={role} onChanged={onChanged} />
            </details>
          </>
        </WidgetBoundary>
      )}
      <ActivityWindow
        device={device}
        open={activityOpen}
        onOpenChange={setActivityOpen}
        onRunningChange={setActivityRunning}
      />
      {wifiLinkOpen && shouldShowLinkByWifiAction(role, device, effectiveMeshView) && (
        <WifiLinkFlow
          device={device}
          initialMeshView={effectiveMeshView}
          onClose={() => setWifiLinkOpen(false)}
          onChanged={() => {
            onChanged();
            if (meshViewProp === undefined) {
              void apiJSON<MeshView>(
                "/api/network/mesh",
                "GET",
                undefined,
                "Could not load Wi-Fi link readiness",
              )
                .then(setFetchedMeshView)
                .catch(() => {});
            }
          }}
        />
      )}
      {drawer}
      {detailClient && (
        <DeviceDetailDrawer
          clientId={detailClient.id}
          label={detailClient.label}
          type={detailClient.type}
          vendor={detailClient.vendor}
          initialTab="signal"
          onClose={() => setDetailClient(null)}
        />
      )}
    </div>
  );
}
