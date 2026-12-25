import { Suspense, lazy } from "react";
import { useFocusTarget } from "../focus";
import type { Dispatch, SetStateAction } from "react";
import { Plus, RefreshCw, AlertTriangle, Info } from "lucide-react";
import type {
  Device,
  AuditEvent,
  HealthDetail,
  MonitoringCheck,
  MonitoringSettings,
  Role,
} from "../types";
import { isExpertOnlyPage, sectionOf, usePage, useDeviceRoute } from "../nav";
import type { PageKey } from "../nav";
import type { useAttention } from "../components/attention/useAttention";
import { sectionIcons, sectionTones } from "../components/Sidebar";
import SectionTabs from "../components/SectionTabs";
const DevicePage = lazy(() => import("../components/DevicePage"));
import { can } from "../permissions";
import DeviceTable from "../components/DeviceTable";
import { needsYouIds, updateReadyIds } from "../components/devices/deviceFilters";
import DevicePickerPage from "../components/DevicePickerPage";
import SettingsLink from "../components/SettingsLink";
import DeviceFirmware from "../components/DeviceFirmware";
import FirmwareRollouts from "../components/FirmwareRollouts";
import SoftwareSources from "../components/SoftwareSources";
import WifiPage from "../components/WifiPage";
import GuestWifiPage from "../components/GuestWifiPage";
import Usage from "../components/Usage";
import Home from "../components/Home";
import AppSettings from "../components/AppSettings";
import { MapHub } from "../components/hubs/HubPlaceholders";
import HealthHub from "../components/hubs/HealthHub";
import InternetHub from "../components/hubs/InternetHub";
import LocalNetworkHub from "../components/hubs/LocalNetworkHub";
import SecurityHub from "../components/hubs/SecurityHub";
import { Button, Callout, Card, CoachMark, PageHeader, Loading } from "../components/ui";

const headings: Record<PageKey, [string, string]> = {
  home: ["Home", "What is running, and what needs you."],
  devices: ["Devices", "Every OpenWrt device you manage."],
  floorplan: ["Map", "Where your access points and devices sit, and how they connect."],
  wifi: ["Wi-Fi & mesh", "Your Wi-Fi networks, who is connected, roaming and channels."],
  guestWifi: [
    "Guest Wi-Fi",
    "Give visitors their own Wi-Fi, show its QR code or send it to a chat.",
  ],
  internet: ["Internet", "Your WAN connection, smart queue, Dynamic DNS and IPv6."],
  localNetwork: [
    "Local network",
    "IP addresses, DHCP reservations and VLAN segments across your network.",
  ],
  security: [
    "Security",
    "Port forwarding, firewall, UPnP and VPN. Changes go through review and Undo.",
  ],
  health: ["Health & logs", "Scheduled health checks, activity history and diagnostics."],
  usage: [
    "Usage",
    "How much data your devices send and receive. Off until you turn it on; view only.",
  ],
  people: ["People", "Who can sign in to OpenManage, and what they can do."],
  backups: ["Backups", "Back up a device, restore it, and spot changes made outside OpenManage."],
  firmware: ["Updates", "Update one device's firmware. Nothing is installed until you confirm."],
  firmwareRollouts: ["Rollouts", "Staged updates for several devices, one batch at a time."],
  firmwareSoftware: [
    "Software",
    "What a device runs today and the desired package set for future firmware.",
  ],
  firmwarePackages: [
    "Extra packages",
    "Install packages on a device, from its software feed or your own file.",
  ],
  deviceSettings: ["Device settings", "See and change a device's settings."],
  appSettings: ["Settings", "Schedules, notifications, time and integrations for the whole app."],
  device: ["Device", ""],
};

// One plain hint per page (UX13), shown once in Simple mode and kept in the browser. Each line is
// under 90 characters and points at the page's main control.
const coach: Partial<Record<PageKey, string>> = {
  home: "Start here: what needs you, and what is running.",
  devices: "Pick a device to see its health, settings and backups.",
  floorplan: "Drag a device to its room. Wall types estimate Wi-Fi reach.",
  wifi: "Manage your Wi-Fi networks, channels, and roaming here. Switch to Expert for tuning.",
  usage: "Choose a range, then a device to see its ports and clients.",
  appSettings: "Schedules, notifications and integrations live here.",
};

// Picks what to show for the current page. All state lives in Dashboard; this only reads it.
export default function PageRouter({
  username,
  role,
  simple,
  devices,
  filtered,
  loading,
  error,
  query,
  onQuery,
  notice,
  onDismissNotice,
  onRetryLoad,
  onRefreshDevices,
  onAdd,
  onAddRouter,
  onPrepare,
  onEnroll,
  onHealthCheck,
  onRemove,
  attention,
  onReviewChanges,
  onSetWifiAbsent,
  healthBusy,
  healthDetails,
  savedSettings,
  onSettingsSaved,
  monitoring,
  monitorError,
  monitorHistory,
  onReloadMonitoring,
  audit,
  auditLoading,
  auditError,
  onChanged,
  onSimpleChange,
  routerSetupUnlocked = false,
  onSetupRouter,
}: {
  username: string;
  role: Role;
  simple: boolean;
  onSimpleChange: (simple: boolean) => void;
  devices: Device[];
  filtered: Device[];
  loading: boolean;
  error: string;
  query: string;
  onQuery: Dispatch<SetStateAction<string>>;
  notice: string;
  onDismissNotice: () => void;
  onRetryLoad: () => void;
  onRefreshDevices: () => Promise<void>;
  onAdd: () => void;
  onAddRouter: (address?: string) => void;
  onPrepare: () => void;
  onEnroll: (d: Device) => void;
  onHealthCheck: (d: Device) => void;
  onRemove: (d: Device) => void;
  attention: ReturnType<typeof useAttention>;
  onReviewChanges: (d: Device) => void;
  onSetWifiAbsent: (d: Device, absent: boolean) => unknown;
  healthBusy: boolean;
  healthDetails: Record<string, HealthDetail>;
  savedSettings: MonitoringSettings | null;
  onSettingsSaved: (s: MonitoringSettings) => void;
  monitoring: boolean;
  monitorError: string;
  monitorHistory: MonitoringCheck[];
  onReloadMonitoring: () => void;
  audit: AuditEvent[];
  auditLoading: boolean;
  auditError: string;
  onChanged: () => void;
  routerSetupUnlocked?: boolean;
  onSetupRouter?: (d: Device | null) => void;
}) {
  const page = usePage();
  const deviceRoute = useDeviceRoute();
  useFocusTarget();
  const attentionItems = attention.state.phase === "ready" ? attention.state.data.items : [];
  // Without a release comparison the pages must not say a device is on the latest version.
  const firmwareChecked =
    attention.state.phase === "ready" && (attention.state.data.firmware_check ?? "on") === "on";
  const firmwareReady = new Set(
    attention.state.phase === "ready"
      ? attention.state.data.items
          .filter((i) => i.source === "firmware")
          .flatMap((i) => i.devices ?? [])
          .map((d) => d.id)
          .filter((id): id is string => Boolean(id))
      : [],
  );
  const showAdvancedCallout = simple && isExpertOnlyPage(page);
  const topBanner = error ? (
    <Callout tone="error" icon={<AlertTriangle size={15} />}>
      <span>{error}</span>
      <Button variant="secondary" size="sm" onClick={onRetryLoad}>
        <RefreshCw size={15} /> Retry
      </Button>
    </Callout>
  ) : notice ? (
    <Callout tone="ok">
      <span>{notice}</span>
      <Button variant="secondary" size="sm" onClick={onDismissNotice}>
        Dismiss
      </Button>
    </Callout>
  ) : showAdvancedCallout ? (
    <Callout tone="info" icon={<Info size={15} />}>
      <span>This page is for Expert mode.</span>
      <Button variant="secondary" size="sm" onClick={() => onSimpleChange(false)}>
        Switch to Expert
      </Button>
    </Callout>
  ) : null;
  const heading =
    page === "appSettings" && simple
      ? ["Settings", "Notifications, appearance and people for the whole app."]
      : page === "wifi" && simple
        ? ["Wi-Fi & mesh", "Your Wi-Fi networks, who is connected and roaming."]
        : page === "internet" && simple
          ? ["Internet", "Your WAN connection and smart queue."]
          : page === "security" && simple
            ? [
                "Security",
                "Port forwarding, firewall and blocked clients. Changes go through review and Undo.",
              ]
            : headings[page];
  const coachText =
    page === "appSettings" && simple
      ? "Notifications, appearance and people live here."
      : coach[page];
  return (
    <section className="content" id="main-content" tabIndex={-1}>
      {!deviceRoute && page !== "home" && (
        <PageHeader
          icon={sectionIcons[sectionOf(page).key]}
          title={heading[0]}
          subtitle={heading[1]}
          tone={sectionTones[sectionOf(page).key]}
          actions={
            page === "devices" ? (
              <Button variant="primary" icon={<Plus size={16} />} onClick={onAdd}>
                Add device
              </Button>
            ) : undefined
          }
        />
      )}
      <SectionTabs role={role} simple={simple} />
      {topBanner}
      <Suspense
        fallback={
          <p className="muted">
            <Loading />
          </p>
        }
      >
        {deviceRoute && (
          <DevicePage
            key={deviceRoute.id}
            device={devices.find((x) => x.id === deviceRoute.id)}
            loading={loading}
            tab={deviceRoute.tab}
            role={role}
            devices={devices}
            savedSettings={savedSettings}
            healthBusy={healthBusy}
            healthDetail={healthDetails[deviceRoute.id]}
            attentionItems={attentionItems}
            simple={simple}
            onSimpleChange={onSimpleChange}
            onHealthCheck={onHealthCheck}
            onEnroll={onEnroll}
            onRemove={onRemove}
            onReviewChanges={onReviewChanges}
            onSetWifiAbsent={onSetWifiAbsent}
            onAddRouter={onAddRouter}
            routerSetupUnlocked={routerSetupUnlocked}
            onSetupRouter={onSetupRouter}
            onChanged={() => {
              onChanged();
              void onRefreshDevices();
            }}
          />
        )}
        {page === "devices" && !deviceRoute && (
          <DeviceTable
            devices={devices}
            filtered={filtered}
            loading={loading}
            query={query}
            role={role}
            updateReady={
              attention.state.phase === "ready"
                ? updateReadyIds(attention.state.data.items)
                : new Set<string>()
            }
            needs={needsYouIds(devices, attentionItems)}
            firmwareChecked={firmwareChecked}
            error={error}
            onRefresh={onRefreshDevices}
            onAdd={onAdd}
            onAddRouter={role === "readonly" ? undefined : onAddRouter}
            onQuery={onQuery}
            routerSetupUnlocked={routerSetupUnlocked}
            onSetupRouter={onSetupRouter}
          />
        )}
        {page === "deviceSettings" &&
          !deviceRoute &&
          (can("edit_settings_fields") ? (
            <DevicePickerPage kind="settings" devices={devices} />
          ) : (
            <Card icon={<Info size={16} />} tone="gray" title="Device settings">
              <p className="muted">Device settings are available to administrators.</p>
            </Card>
          ))}
        {page === "appSettings" && (
          <AppSettings
            username={username}
            role={role}
            simple={simple}
            devices={devices}
            settings={savedSettings}
            onSaved={onSettingsSaved}
            onChanged={onChanged}
            onSimpleChange={onSimpleChange}
          />
        )}
        {page === "wifi" && (
          <WifiPage
            devices={devices}
            role={role}
            simple={simple}
            onAddDevice={onAdd}
            onChanged={onChanged}
          />
        )}
        {page === "guestWifi" && (
          <GuestWifiPage devices={devices} role={role} simple={simple} onAddRouter={onAddRouter} />
        )}
        {page === "internet" && (
          <InternetHub
            devices={devices}
            role={role}
            simple={simple}
            onSimpleChange={onSimpleChange}
            onAddRouter={() => onAddRouter()}
            onRefreshDevices={onRefreshDevices}
          />
        )}
        {page === "localNetwork" && (
          <LocalNetworkHub
            devices={devices}
            role={role}
            simple={simple}
            onSimpleChange={onSimpleChange}
            onAddRouter={onAddRouter}
            onRefreshDevices={onRefreshDevices}
            fallback={
              <p className="muted">
                <Loading />
              </p>
            }
          />
        )}
        {page === "security" && (
          <SecurityHub
            devices={devices}
            role={role}
            simple={simple}
            onAddRouter={() => onAddRouter()}
            onRefreshDevices={onRefreshDevices}
          />
        )}
        {page === "usage" && (
          <Usage role={role} devices={devices} simple={simple} onAddRouter={onAddRouter} />
        )}
        {page === "floorplan" && (
          <MapHub
            devices={devices}
            role={role}
            simple={simple}
            onChanged={onChanged}
            onAddRouter={onAddRouter}
            fallback={
              <p className="muted">
                <Loading />
              </p>
            }
          />
        )}
        {page === "health" && (
          <HealthHub
            devices={devices}
            role={role}
            simple={simple}
            monitorError={monitorError}
            monitorHistory={monitorHistory}
            onReloadMonitoring={onReloadMonitoring}
            audit={audit}
            auditLoading={auditLoading}
            auditError={auditError}
            onChanged={onChanged}
          />
        )}
        {page === "home" && (
          <Home
            username={username}
            role={role}
            devices={devices}
            monitoring={monitoring}
            history={monitorHistory}
            audit={audit}
            loading={loading}
            loadError={error}
            onAdd={onAdd}
            onAddRouter={onAddRouter}
            onPrepare={onPrepare}
            simple={simple}
            attention={attention}
            onReviewChanges={onReviewChanges}
            routerSetupUnlocked={routerSetupUnlocked}
            onSetupRouter={onSetupRouter}
          />
        )}
        {page === "firmware" && (
          <DeviceFirmware
            view="update"
            devices={devices}
            role={role}
            ready={firmwareReady}
            checked={firmwareChecked}
            onChanged={onChanged}
            simple={simple}
          />
        )}
        {page === "firmwarePackages" && <SoftwareSources devices={devices} role={role} />}
        {page === "firmwareRollouts" && (
          <FirmwareRollouts devices={devices} role={role} onChanged={onChanged} />
        )}
        {page === "firmwareSoftware" && (
          <DeviceFirmware view="advanced" devices={devices} role={role} onChanged={onChanged} />
        )}
        {page === "backups" && <DevicePickerPage kind="backups" devices={devices} />}
        {page === "backups" && (
          <SettingsLink tab="schedules">The backup and snapshot schedules</SettingsLink>
        )}
      </Suspense>
      {coachText && (
        <CoachMark page={page} text={coachText} enabled={simple && devices.length > 0} />
      )}
      <footer>
        OpenManage{" "}
        <span>
          Lightweight by design ·{" "}
          <a href="https://github.com/NishantJh/OpenManage">GitHub repository ↗</a>
        </span>
      </footer>
    </section>
  );
}
