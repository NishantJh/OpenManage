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
import { advancedPages, sectionOf, usePage, useDeviceRoute } from "../nav";
import type { PageKey } from "../nav";
import type { useAttention } from "../components/attention/useAttention";
import { sectionIcons, sectionTones } from "../components/Sidebar";
import SectionTabs from "../components/SectionTabs";
import DevicePage from "../components/DevicePage";
import { can } from "../permissions";
import MonitoringHistory from "../components/MonitoringHistory";
import DeviceTable from "../components/DeviceTable";
import { updateReadyIds } from "../components/devices/deviceFilters";
import DevicePickerPage from "../components/DevicePickerPage";
import AuditLog from "../components/AuditLog";
import SettingsLink from "../components/SettingsLink";
import DeviceFirmware from "../components/DeviceFirmware";
import FirmwareRollouts from "../components/FirmwareRollouts";
import SoftwareSources from "../components/SoftwareSources";
import RoomPresence from "../components/RoomPresence";
import WifiPage from "../components/WifiPage";
import GuestWifiPage from "../components/GuestWifiPage";
import Ipam from "../components/Ipam";
import Usage from "../components/Usage";
import NetworkTopology from "../components/NetworkTopology";
import NetworkPlan from "../components/NetworkPlan";
import NetworkPathTest from "../components/NetworkPathTest";
import Home from "../components/Home";
import FloorPlan from "../components/floorplan/MapPage";
import AppSettings from "../components/AppSettings";
import { Button, Callout, CoachMark, PageHeader } from "../components/ui";

const headings: Record<PageKey, [string, string]> = {
  home: ["Home", "What is running, and what needs you."],
  devices: ["Devices", "Every OpenWrt device you manage."],
  floorplan: ["Map", "Where your access points and devices sit, room by room."],
  wifi: ["Wi-Fi", "Your Wi-Fi networks, who is connected, roaming and channels."],
  guestWifi: [
    "Guest Wi-Fi",
    "Show the QR code for an existing guest network and send it to a chat.",
  ],
  checks: ["Checks", "Scheduled health checks and their history."],
  ipam: [
    "Addresses",
    "Which IP addresses your network uses, and where each one comes from. Add, change or remove reservations here.",
  ],
  usage: [
    "Usage",
    "How much data your devices send and receive. Off until you turn it on; view only.",
  ],
  network: [
    "Connections",
    "Ports, VLANs and how your devices connect. OpenManage never configures a switch.",
  ],
  networkPlan: [
    "VLAN plan",
    "What a new VLAN would change on each device, and the switch ports to set by hand. Nothing is applied.",
  ],
  networkPathTest: [
    "Path test",
    "Check that a VLAN really crosses the cable and any switch, then roll both devices back. Temporary and time-limited.",
  ],
  people: ["People", "Who can sign in to OpenManage, and what they can do."],
  activity: ["Activity", "Who did what, and when."],
  backups: ["Backups", "Back up a device, restore it, and spot changes made outside OpenManage."],
  firmware: ["Updates", "Update one device's firmware. Nothing is installed until you confirm."],
  firmwareRollouts: ["Rollouts", "Staged updates for several devices, one batch at a time."],
  firmwareSoftware: [
    "Software",
    "What a device runs today and the desired package set for future firmware.",
  ],
  firmwarePackages: [
    "Extra packages",
    "Third-party .ipk and .apk sources, confirmed before anything is installed.",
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
  wifi: "Pick a network to manage it. Roaming is under Expert.",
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
}: {
  username: string;
  role: Role;
  simple: boolean;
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
  onPrepare: () => void;
  onEnroll: (d: Device) => void;
  onHealthCheck: (d: Device) => void;
  onRemove: (d: Device) => void;
  attention: ReturnType<typeof useAttention>;
  onReviewChanges: (d: Device) => void;
  onSetWifiAbsent: (d: Device, absent: boolean) => void;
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
}) {
  const page = usePage();
  const deviceRoute = useDeviceRoute();
  useFocusTarget();
  const firmwareReady = new Set(
    attention.state.phase === "ready"
      ? attention.state.data.items
          .filter((i) => i.source === "firmware")
          .flatMap((i) => i.devices ?? [])
          .map((d) => d.id)
          .filter((id): id is string => Boolean(id))
      : [],
  );
  return (
    <section className="content" id="main-content" tabIndex={-1}>
      {!deviceRoute && page !== "home" && (
        <PageHeader
          icon={sectionIcons[sectionOf(page).key]}
          title={headings[page][0]}
          subtitle={headings[page][1]}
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
      {simple && advancedPages.includes(page) && (
        <Callout tone="info" icon={<Info size={15} />}>
          This is an advanced page. Simple mode hides it from the menu, but you can keep using it
          here.
        </Callout>
      )}
      <SectionTabs role={role} simple={simple} />
      {notice && (
        <div className="notice">
          {notice}
          <button onClick={onDismissNotice}>Dismiss</button>
        </div>
      )}
      {error && (
        <div className="error">
          <AlertTriangle size={17} />
          {error}
          <button onClick={onRetryLoad}>
            <RefreshCw size={15} /> Retry
          </button>
        </div>
      )}
      {page === "checks" && (
        <div className="section-head">
          <div>
            <h2>Scheduled checks</h2>
            <p>OpenManage keeps checking your devices even when this page is closed.</p>
          </div>
        </div>
      )}
      {page === "checks" &&
        (can("update_monitoring_settings") ? (
          <SettingsLink tab="schedules">The check interval and automatic checks</SettingsLink>
        ) : (
          <div className="notice">
            An administrator sets the check interval and automatic checks.
          </div>
        ))}
      {page === "checks" && monitorError && (
        <div className="error">
          <AlertTriangle size={17} />
          {monitorError}
          <button onClick={onReloadMonitoring}>Retry</button>
        </div>
      )}
      {page === "checks" && (
        <MonitoringHistory monitorHistory={monitorHistory} onRefresh={onReloadMonitoring} />
      )}
      {deviceRoute && (
        <DevicePage
          device={devices.find((x) => x.id === deviceRoute.id)}
          loading={loading}
          tab={deviceRoute.tab}
          role={role}
          devices={devices}
          savedSettings={savedSettings}
          healthBusy={healthBusy}
          healthDetail={healthDetails[deviceRoute.id]}
          attentionItems={attention.state.phase === "ready" ? attention.state.data.items : []}
          simple={simple}
          onHealthCheck={onHealthCheck}
          onEnroll={onEnroll}
          onRemove={onRemove}
          onReviewChanges={onReviewChanges}
          onSetWifiAbsent={onSetWifiAbsent}
          onChanged={onChanged}
        />
      )}
      {page === "devices" && !deviceRoute && (
        <DeviceTable
          devices={devices}
          filtered={filtered}
          loading={loading}
          query={query}
          updateReady={
            attention.state.phase === "ready"
              ? updateReadyIds(attention.state.data.items)
              : new Set<string>()
          }
          error={error}
          onRefresh={onRefreshDevices}
          onAdd={onAdd}
          onQuery={onQuery}
        />
      )}
      {page === "deviceSettings" &&
        !deviceRoute &&
        (can("edit_settings_fields") ? (
          <DevicePickerPage kind="settings" devices={devices} />
        ) : (
          <div className="notice">Device settings are available to administrators.</div>
        ))}
      {page === "appSettings" && (
        <AppSettings
          username={username}
          role={role}
          devices={devices}
          settings={savedSettings}
          onSaved={onSettingsSaved}
          onChanged={onChanged}
        />
      )}
      {page === "wifi" && (
        <WifiPage devices={devices} role={role} simple={simple} onChanged={onChanged} />
      )}
      {page === "guestWifi" && <GuestWifiPage devices={devices} role={role} />}
      {page === "ipam" && <Ipam role={role} simple={simple} />}
      {page === "usage" && <Usage role={role} devices={devices} />}
      {page === "network" && <NetworkTopology role={role} />}
      {page === "networkPlan" && <NetworkPlan role={role} />}
      {page === "networkPathTest" && <NetworkPathTest role={role} />}
      {page === "floorplan" && (
        <FloorPlan
          devices={devices}
          role={role}
          onChanged={onChanged}
          simple={simple}
          presence={
            <div className="audit-section">
              <div className="section-head">
                <div>
                  <h2>Time in rooms</h2>
                  <p>
                    How long each tracked device stayed in each room over the selected period, from
                    its room calibration and the access points that heard it. Read-only.
                  </p>
                </div>
              </div>
              <RoomPresence />
            </div>
          }
        />
      )}
      {page === "activity" && (
        <AuditLog
          audit={audit}
          devices={devices}
          role={role}
          auditLoading={auditLoading}
          auditError={auditError}
          onRefresh={onChanged}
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
          onPrepare={onPrepare}
          simple={simple}
          attention={attention}
          onReviewChanges={onReviewChanges}
        />
      )}
      {page === "firmware" && (
        <DeviceFirmware
          view="update"
          devices={devices}
          role={role}
          ready={firmwareReady}
          onChanged={onChanged}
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
      {page === "wifi" && role !== "admin" && (
        <div className="notice">Only administrators can change network configuration.</div>
      )}
      {coach[page] && (
        <CoachMark page={page} text={coach[page]} enabled={simple && devices.length > 0} />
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
