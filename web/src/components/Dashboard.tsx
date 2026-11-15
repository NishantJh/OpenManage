import SupportLinks from "./SupportLinks";
import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import {
  Plus,
  RefreshCw,
  Search,
  AlertTriangle,
  Info,
  LogOut,
  Router,
  KeyRound,
  Moon,
  Sun,
  Bell,
  ChevronDown,
  Menu,
  X,
} from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type {
  AuditEvent,
  Device,
  HealthResponse,
  MonitoringCheck,
  MonitoringSettings,
  Role,
} from "../types";
import {
  navigate,
  pathOf,
  sectionOf,
  sections,
  useDeviceRoute,
  usePage,
  advancedPages,
} from "../nav";
import type { PageKey } from "../nav";
import Sidebar, { sectionIcons, sectionTones } from "./Sidebar";
import SectionTabs from "./SectionTabs";
import DevicePage from "./DevicePage";
import { can } from "../permissions";
import MonitoringHistory from "./MonitoringHistory";
import DeviceTable from "./DeviceTable";
import DevicePickerPage from "./DevicePickerPage";
import AuditLog from "./AuditLog";
import HealthModal from "./HealthModal";
import EnrollModal from "./EnrollModal";
import AddApWizard from "./AddApWizard";
import RadiusSetupSteps, { wideModal } from "./RadiusSetupSteps";
import AddDeviceModal from "./AddDeviceModal";
import type { DeviceForm } from "./AddDeviceModal";
import ConfigModal from "./ConfigModal";
import SettingsLink from "./SettingsLink";
import DeviceBackups from "./DeviceBackups";
import DeviceFirmware from "./DeviceFirmware";
import FirmwareRollouts from "./FirmwareRollouts";
import SoftwareSources from "./SoftwareSources";
import UsersSection from "./UsersSection";
import RoomPresence from "./RoomPresence";
import WifiPage from "./WifiPage";
import GuestWifiPage from "./GuestWifiPage";
import Ipam from "./Ipam";
import Usage from "./Usage";
import NetworkTopology from "./NetworkTopology";
import NetworkPlan from "./NetworkPlan";
import NetworkPathTest from "./NetworkPathTest";
import Home from "./Home";
import FloorPlan from "./floorplan/MapPage";
import PasswordModal from "./PasswordModal";
import AdminPasswordPrompt from "./AdminPasswordPrompt";
import DeviceSettings from "./DeviceSettings";
import AppSettings from "./AppSettings";
import GlobalSearch from "./GlobalSearch";
import { Button, Callout, Modal, PageHeader, useAutoClear } from "./ui";
import { useUIPrefs } from "../useUIPrefs";

const headings: Record<PageKey, [string, string]> = {
  overview: ["Home", "What is running, and what needs you."],
  devices: ["Devices", "Every device OpenManage looks after."],
  floorplan: ["Map", "Where your access points and devices sit, room by room."],
  configuration: ["Wi-Fi", "Your Wi-Fi networks, who is connected, roaming and channels."],
  guestWifi: [
    "Guest Wi-Fi",
    "Show the QR code for an existing guest network and send it to a chat.",
  ],
  monitoring: ["Checks", "Scheduled health checks and their history."],
  ipam: [
    "Addresses",
    "Which IP addresses your network uses, and where each one comes from. Read-only.",
  ],
  usage: [
    "Usage",
    "How much data your devices send and receive. Off until you turn it on; view only.",
  ],
  network: [
    "Network",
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
  firmware: [
    "Firmware updates",
    "Update one device's firmware. Nothing is installed until you confirm.",
  ],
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
  settings: ["Settings", "Schedules, notifications, time and integrations for the whole app."],
  device: ["Device", ""],
};

export default function Dashboard({
  username,
  role,
  onLogout,
}: {
  username: string;
  role: string;
  onLogout: () => void;
}) {
  const [devices, setDevices] = useState<Device[]>([]),
    [loading, setLoading] = useState(true),
    [error, setError] = useState(""),
    [query, setQuery] = useState(""),
    [showAdd, setShowAdd] = useState(false),
    [showWizard, setShowWizard] = useState(false),
    [wizardDevice, setWizardDevice] = useState<Device | null>(null),
    [radiusShown, setRadiusShown] = useState<{ device: Device; secret: string } | null>(null),
    [saving, setSaving] = useState(false),
    [notice, setNotice] = useState("");
  const [backupAsk, setBackupAsk] = useState<{ d: Device; msg: string } | null>(null);
  const [form, setForm] = useState<DeviceForm>({ name: "", address: "", model: "", firmware: "" }),
    [audit, setAudit] = useState<AuditEvent[]>([]),
    [auditLoading, setAuditLoading] = useState(true),
    [auditError, setAuditError] = useState("");
  const [enrollingDevice, setEnrollingDevice] = useState<Device | null>(null),
    [enrollForm, setEnrollForm] = useState({
      username: "root",
      private_key: "",
      expected_fingerprint: "",
    }),
    [enrollSaving, setEnrollSaving] = useState(false),
    [enrollError, setEnrollError] = useState<{ message: string; code?: string } | null>(null);
  const [healthDevice, setHealthDevice] = useState<Device | null>(null),
    [healthResult, setHealthResult] = useState<HealthResponse | null>(null),
    [healthBusy, setHealthBusy] = useState(false);
  const [monitoring, setMonitoring] = useState(false),
    [monitorError, setMonitorError] = useState(""),
    [monitorHistory, setMonitorHistory] = useState<MonitoringCheck[]>([]);
  const [configDevice, setConfigDevice] = useState<Device | null>(null),
    [savedSettings, setSavedSettings] = useState<MonitoringSettings | null>(null),
    [changingPassword, setChangingPassword] = useState(false);
  const [theme, setTheme] = useState<"light" | "dark">(() =>
    document.documentElement.dataset.theme === "dark" ? "dark" : "light",
  );
  const [accountOpen, setAccountOpen] = useState(false),
    [moreOpen, setMoreOpen] = useState(false),
    [searchOpen, setSearchOpen] = useState(false);
  const uiPrefs = useUIPrefs();
  const closeSearch = () => {
    setSearchOpen(false);
    requestAnimationFrame(() => document.getElementById("mobile-search-toggle")?.focus());
  };
  useAutoClear(Boolean(notice), () => setNotice(""), 9000);
  const accountRef = useRef<HTMLDivElement>(null);
  function toggleTheme() {
    const next = theme === "dark" ? "light" : "dark";
    document.documentElement.dataset.theme = next;
    try {
      localStorage.setItem("om_theme", next);
    } catch {
      /* storage may be unavailable */
    }
    setTheme(next);
  }
  useEffect(() => {
    document
      .querySelector('meta[name="theme-color"]')
      ?.setAttribute("content", theme === "dark" ? "#080c12" : "#f4f6fb");
  }, [theme]);
  useEffect(() => {
    const on = (e: PointerEvent) => {
      if (!accountRef.current?.contains(e.target as Node)) setAccountOpen(false);
    };
    document.addEventListener("pointerdown", on);
    return () => document.removeEventListener("pointerdown", on);
  }, []);
  const page = usePage();
  const deviceRoute = useDeviceRoute();
  async function load(silent = false) {
    if (!silent) setLoading(true);
    setError("");
    try {
      const r = await apiFetch("/api/devices");
      if (!r.ok) throw Error();
      setDevices(await r.json());
    } catch {
      setDevices((prev) => prev.map((d) => ({ ...d, status: "unknown" as const })));
      setError("Could not reach the API. Check that OpenManage and PostgreSQL are running.");
    } finally {
      if (!silent) setLoading(false);
    }
  }
  async function loadAudit() {
    setAuditLoading(true);
    setAuditError("");
    try {
      const r = await apiFetch("/api/audit");
      if (!r.ok) throw Error();
      setAudit(await r.json());
    } catch {
      setAuditError("Could not load audit events.");
    } finally {
      setAuditLoading(false);
    }
  }
  async function loadMonitoring() {
    try {
      const [settingsResponse, historyResponse] = await Promise.all([
        apiFetch("/api/monitoring/settings"),
        apiFetch("/api/monitoring/history?limit=50"),
      ]);
      if (!settingsResponse.ok || !historyResponse.ok) throw Error();
      const settings = (await settingsResponse.json()) as MonitoringSettings;
      setSavedSettings(settings);
      setMonitoring(Boolean(settings.enabled));
      setMonitorHistory(await historyResponse.json());
      setMonitorError("");
    } catch {
      setMonitorError("Could not load the check schedule and history.");
    }
  }
  useEffect(() => {
    void load();
    void loadAudit();
    void loadMonitoring();
    const timer = window.setInterval(() => {
      void load(true);
      void loadMonitoring();
    }, 30000);
    return () => window.clearInterval(timer);
  }, []);
  const filtered = devices.filter((d) =>
    [d.name, d.address, d.model, d.firmware].join(" ").toLowerCase().includes(query.toLowerCase()),
  );
  async function add(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setNotice("");
    try {
      const { radius, ...body } = form;
      const data = await apiJSON<Device>("/api/devices", "POST", body, "Could not add device");
      setDevices((prev) => [data, ...prev]);
      setForm({ name: "", address: "", model: "", firmware: "" });
      setShowAdd(false);
      setNotice("Device added to inventory.");
      void loadAudit();
      if (radius) {
        try {
          const sec = await apiJSON<{ secret: string }>(
            "/api/devices/" + data.id + "/radius-secret",
            "POST",
            undefined,
            "Could not create the RADIUS secret",
          );
          setRadiusShown({ device: data, secret: sec.secret });
        } catch {
          setNotice(
            "Added " +
              data.name +
              ", but the RADIUS secret could not be created. Create it on the Configuration page.",
          );
        }
      }
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Could not add device");
    } finally {
      setSaving(false);
    }
  }
  async function setWifiAbsent(d: Device, absent: boolean) {
    setNotice("");
    try {
      const r = await apiFetch("/api/devices/" + d.id + "/wifi-absent", "PUT", { absent });
      if (!r.ok) {
        const data = await r.json().catch(() => ({}));
        throw Error(data.error || "Could not save the setting");
      }
      setDevices((prev) => prev.map((x) => (x.id === d.id ? { ...x, wifi_absent: absent } : x)));
      setNotice(
        absent
          ? "Wi-Fi warnings are hidden for " + d.name + "."
          : "Wi-Fi warnings are shown again for " + d.name + ".",
      );
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Could not save the setting");
    }
  }
  function openEnrollment(d: Device) {
    setEnrollForm({ username: "root", private_key: "", expected_fingerprint: "" });
    setEnrollError(null);
    setEnrollingDevice(d);
    setNotice("");
  }
  function closeEnrollment() {
    setEnrollingDevice(null);
    setEnrollError(null);
    setEnrollForm({ username: "root", private_key: "", expected_fingerprint: "" });
  }
  async function enroll(e: FormEvent) {
    e.preventDefault();
    if (!enrollingDevice) return;
    setEnrollSaving(true);
    setNotice("");
    setEnrollError(null);
    try {
      const r = await apiFetch(
        "/api/devices/" + enrollingDevice.id + "/enroll",
        "POST",
        enrollForm,
      );
      const data = await r.json().catch(() => ({}));
      if (!r.ok) {
        setEnrollError({ message: data.error || "SSH enrollment failed", code: data.code });
        return;
      }
      setDevices((prev) =>
        prev.map((d) =>
          d.id === enrollingDevice.id
            ? { ...d, status: "online", last_seen_at: data.updated_at, has_key: true }
            : d,
        ),
      );
      setNotice(
        "SSH authentication verified and credential stored for " + enrollingDevice.name + ".",
      );
      closeEnrollment();
      void loadAudit();
    } catch {
      setEnrollError({
        message: "Could not reach the OpenManage API. Check that the server is running.",
      });
    } finally {
      setEnrollSaving(false);
      setEnrollForm((prev) => ({ ...prev, private_key: "" }));
    }
  }
  async function runHealthCheck(d: Device) {
    setHealthDevice(d);
    setHealthResult(null);
    setHealthBusy(true);
    setNotice("");
    try {
      const data = await apiJSON<HealthResponse>(
        "/api/devices/" + d.id + "/health-check",
        "POST",
        undefined,
        "Health check failed",
      );
      setHealthResult(data);
      setDevices((prev) =>
        prev.map((item) =>
          item.id === d.id
            ? { ...item, status: data.status as Device["status"], last_seen_at: data.checked_at }
            : item,
        ),
      );
      void load(true);
      void loadAudit();
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Health check failed");
      setHealthDevice(null);
    } finally {
      setHealthBusy(false);
    }
  }
  async function remove(d: Device, deleteBackups = false) {
    setBackupAsk(null);
    const r = await apiFetch(
      "/api/devices/" + d.id,
      "DELETE",
      deleteBackups ? { confirm_name: d.name, delete_backups: true } : { confirm_name: d.name },
    );
    if (r.status === 409) {
      const e = await r.json().catch(() => ({ error: "" }));
      if (/backup/.test(e.error || "")) {
        setBackupAsk({ d, msg: e.error });
        return;
      }
      setNotice(e.error || "Could not remove device.");
      return;
    }
    if (r.ok) {
      setDevices((prev) => prev.filter((x) => x.id !== d.id));
      setNotice("Device removed.");
      if (deviceRoute?.id === d.id) navigate("/devices");
      void loadAudit();
    } else setNotice("Could not remove device.");
  }
  const online = devices.filter((d) => d.status === "online").length,
    offline = devices.filter((d) => d.status === "offline").length,
    drifted = devices.filter((d) => d.config_drift).length;
  const needsYou = devices.reduce(
    (n, d) =>
      n +
      (d.status === "offline" ? 1 : 0) +
      (d.status === "degraded" ? 1 : 0) +
      (d.config_drift ? 1 : 0),
    0,
  );
  const initials = username.slice(0, 2).toUpperCase();
  const roleText =
    role === "admin" ? "Administrator" : role === "operator" ? "Operator" : "Read-only";
  const phoneSections = sections.filter((x) => ["home", "devices", "wifi", "map"].includes(x.key));
  const moreSections = sections.filter((x) => !["home", "devices", "wifi", "map"].includes(x.key));
  const moreActive = moreSections.some((x) => x.key === sectionOf(page).key);
  return (
    <div className="shell">
      <a className="skip-link" href="#main-content">
        Skip to content
      </a>
      <Sidebar deviceCount={devices.length} simple={uiPrefs.simple} />
      <main className="main">
        <header className="topbar">
          <span className="topbar-section">{sectionOf(page).label}</span>
          <GlobalSearch devices={devices} />
          <div className="top-actions">
            <Button
              id="mobile-search-toggle"
              variant="icon"
              mobileOnly
              ariaLabel="Search devices and pages"
              icon={<Search size={18} />}
              onClick={() => setSearchOpen(true)}
            />
            <button
              className="icon-btn theme-toggle"
              onClick={toggleTheme}
              aria-pressed={theme === "dark"}
              title={theme === "dark" ? "Switch to light theme" : "Switch to dark theme"}
              aria-label={theme === "dark" ? "Switch to light theme" : "Switch to dark theme"}
            >
              {theme === "dark" ? <Sun size={18} /> : <Moon size={18} />}
            </button>
            <a
              className="icon-btn bell"
              href="/"
              onClick={(e) => {
                e.preventDefault();
                navigate("/");
              }}
              title={needsYou ? needsYou + " need you" : "Nothing needs you now"}
              aria-label={needsYou ? needsYou + " items need you" : "Nothing needs you now"}
            >
              <Bell size={18} />
              {needsYou > 0 && <span className="badge">{needsYou}</span>}
            </a>
            <div className="account" ref={accountRef}>
              <button
                type="button"
                className="account-btn"
                aria-expanded={accountOpen}
                aria-haspopup="menu"
                onClick={() => setAccountOpen((v) => !v)}
              >
                <span className="avatar">{initials}</span>
                <span className="account-name">{username}</span>
                <ChevronDown size={14} />
              </button>
              {accountOpen && (
                <div className="account-menu" role="menu">
                  <span className="account-role">{roleText}</span>
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setAccountOpen(false);
                      setChangingPassword(true);
                    }}
                  >
                    <KeyRound size={14} /> Change password
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setAccountOpen(false);
                      void onLogout();
                    }}
                  >
                    <LogOut size={14} /> Sign out
                  </button>
                </div>
              )}
            </div>
          </div>
        </header>
        {searchOpen && (
          <div
            className="mobile-search"
            role="search"
            aria-label="Search devices and pages"
            onKeyDown={(e) => {
              if (e.key === "Escape") closeSearch();
            }}
          >
            <GlobalSearch devices={devices} autoFocus onClose={closeSearch} />
            <Button variant="ghost" onClick={closeSearch}>
              Close
            </Button>
          </div>
        )}
        <nav className="mobile-nav" aria-label="Sections">
          {phoneSections.map((x) => (
            <a
              key={x.key}
              href={pathOf(x.pages[0])}
              data-label={x.label}
              className={x.key === sectionOf(page).key ? "active" : ""}
              aria-current={x.key === sectionOf(page).key ? "page" : undefined}
              onClick={(e) => {
                if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                e.preventDefault();
                navigate(pathOf(x.pages[0]));
              }}
            >
              {sectionIcons[x.key]}
              <span>{x.label}</span>
            </a>
          ))}
          <Button
            variant="nav"
            className="mobile-nav-more"
            active={moreActive}
            ariaExpanded={moreOpen}
            ariaHasPopup="dialog"
            onClick={() => setMoreOpen(true)}
            icon={<Menu size={18} />}
          >
            More
          </Button>
        </nav>
        <section className="content" id="main-content" tabIndex={-1}>
          {!deviceRoute && page !== "overview" && (
            <PageHeader
              icon={sectionIcons[sectionOf(page).key]}
              title={headings[page][0]}
              subtitle={headings[page][1]}
              tone={sectionTones[sectionOf(page).key]}
              actions={
                page === "devices" ? (
                  <Button
                    variant="primary"
                    icon={<Plus size={16} />}
                    onClick={() => {
                      setWizardDevice(null);
                      setShowWizard(true);
                    }}
                  >
                    Add device
                  </Button>
                ) : undefined
              }
            />
          )}
          {uiPrefs.simple && advancedPages.includes(page) && (
            <Callout tone="info" icon={<Info size={15} />}>
              This is an advanced page. Simple mode hides it from the menu, but you can keep using
              it here.
            </Callout>
          )}
          <SectionTabs role={role} simple={uiPrefs.simple} />
          {notice && (
            <div className="notice">
              {notice}
              <button onClick={() => setNotice("")}>Dismiss</button>
            </div>
          )}
          {error && (
            <div className="error">
              <AlertTriangle size={17} />
              {error}
              <button onClick={() => void load()}>
                <RefreshCw size={15} /> Retry
              </button>
            </div>
          )}
          {page === "monitoring" && (
            <div className="section-head">
              <div>
                <h2>Scheduled checks</h2>
                <p>OpenManage keeps checking your devices even when this page is closed.</p>
              </div>
            </div>
          )}
          {page === "monitoring" &&
            (can("update_monitoring_settings") ? (
              <SettingsLink tab="schedules">The check interval and automatic checks</SettingsLink>
            ) : (
              <div className="notice">
                An administrator sets the check interval and automatic checks.
              </div>
            ))}
          {page === "monitoring" && monitorError && (
            <div className="error">
              <AlertTriangle size={17} />
              {monitorError}
              <button onClick={() => void loadMonitoring()}>Retry</button>
            </div>
          )}
          {page === "monitoring" && (
            <MonitoringHistory
              monitorHistory={monitorHistory}
              onRefresh={() => void loadMonitoring()}
            />
          )}
          {deviceRoute && (
            <DevicePage
              device={devices.find((x) => x.id === deviceRoute.id)}
              loading={loading}
              tab={deviceRoute.tab}
              role={role as Role}
              devices={devices}
              savedSettings={savedSettings}
              healthBusy={healthBusy}
              simple={uiPrefs.simple}
              onHealthCheck={(d) => void runHealthCheck(d)}
              onEnroll={(d) => {
                if (d.has_key) {
                  openEnrollment(d);
                  return;
                }
                setNotice("");
                setWizardDevice(d);
                setShowWizard(true);
              }}
              onRemove={(d) => void remove(d)}
              onReviewChanges={(d) => {
                setNotice("");
                setConfigDevice(d);
              }}
              onSetWifiAbsent={(d, a) => void setWifiAbsent(d, a)}
              onChanged={() => void loadAudit()}
            />
          )}
          {page === "devices" && !deviceRoute && (
            <DeviceTable
              devices={devices}
              filtered={filtered}
              loading={loading}
              query={query}
              role={role}
              healthBusy={healthBusy}
              error={error}
              onRefresh={() => {
                setNotice("");
                return load();
              }}
              onHealthCheck={(d) => void runHealthCheck(d)}
              onEnroll={(d) => {
                if (d.has_key) {
                  openEnrollment(d);
                  return;
                }
                setNotice("");
                setWizardDevice(d);
                setShowWizard(true);
              }}
              onRemove={(d) => void remove(d)}
              onAdd={() => {
                setWizardDevice(null);
                setShowWizard(true);
              }}
              onConfig={(d) => {
                setNotice("");
                setConfigDevice(d);
              }}
              onQuery={setQuery}
            />
          )}
          {page === "deviceSettings" &&
            !deviceRoute &&
            (can("edit_settings_fields") ? (
              <DevicePickerPage kind="settings" devices={devices} />
            ) : (
              <div className="notice">Device settings are available to administrators.</div>
            ))}
          {page === "settings" && (
            <AppSettings
              role={role as Role}
              devices={devices}
              settings={savedSettings}
              onSaved={(s) => {
                setSavedSettings(s);
                setMonitoring(Boolean(s.enabled));
                void loadMonitoring();
                void loadAudit();
              }}
              onChanged={() => void loadAudit()}
              simple={uiPrefs.simple}
              onSimpleChange={(next) => void uiPrefs.setSimple(next)}
              simpleBusy={uiPrefs.busy}
              simpleError={uiPrefs.error}
            />
          )}
          {page === "people" &&
            (can("list_users") ? (
              <UsersSection currentUsername={username} onChanged={() => void loadAudit()} />
            ) : (
              <div className="notice">Only administrators can manage people.</div>
            ))}
          {page === "configuration" && (
            <WifiPage
              devices={devices}
              role={role as Role}
              simple={uiPrefs.simple}
              onChanged={() => void loadAudit()}
            />
          )}
          {page === "guestWifi" && <GuestWifiPage devices={devices} role={role as Role} />}
          {page === "ipam" && <Ipam role={role as Role} />}
          {page === "usage" && <Usage role={role as Role} devices={devices} />}
          {page === "network" && <NetworkTopology role={role as Role} />}
          {page === "networkPlan" && <NetworkPlan role={role as Role} />}
          {page === "networkPathTest" && <NetworkPathTest role={role as Role} />}
          {page === "floorplan" && (
            <FloorPlan
              devices={devices}
              role={role as Role}
              onChanged={() => void loadAudit()}
              presence={
                <div className="audit-section">
                  <div className="section-head">
                    <div>
                      <h2>Time in rooms</h2>
                      <p>
                        How long each tracked device stayed in each room over the selected period,
                        from its room calibration and the access points that heard it. Read-only.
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
              auditLoading={auditLoading}
              auditError={auditError}
              onRefresh={() => void loadAudit()}
            />
          )}
          {page === "overview" && (
            <Home
              username={username}
              role={role as Role}
              devices={devices}
              monitoring={monitoring}
              history={monitorHistory}
              audit={audit}
              loading={loading}
              loadError={error}
              onAdd={() => {
                setWizardDevice(null);
                setShowWizard(true);
              }}
              onReviewChanges={(d) => {
                setNotice("");
                setConfigDevice(d);
              }}
            />
          )}
          {page === "firmware" && (
            <DeviceFirmware
              view="update"
              devices={devices}
              role={role as Role}
              onChanged={() => void loadAudit()}
            />
          )}
          {page === "firmwarePackages" && <SoftwareSources devices={devices} role={role as Role} />}
          {page === "firmwareRollouts" && (
            <FirmwareRollouts
              devices={devices}
              role={role as Role}
              onChanged={() => void loadAudit()}
            />
          )}
          {page === "firmwareSoftware" && (
            <DeviceFirmware
              view="advanced"
              devices={devices}
              role={role as Role}
              onChanged={() => void loadAudit()}
            />
          )}
          {page === "backups" && <DevicePickerPage kind="backups" devices={devices} />}
          {page === "backups" && (
            <SettingsLink tab="schedules">The backup and snapshot schedules</SettingsLink>
          )}
          {page === "configuration" && role !== "admin" && (
            <div className="notice">Only administrators can change network configuration.</div>
          )}
          <div className="support support-mobile">
            <small>Free for personal use</small>
            <SupportLinks />
            <a
              className="support-license"
              href="https://github.com/NishantJh/OpenManage/blob/main/COMMERCIAL.md"
              target="_blank"
              rel="noopener noreferrer"
            >
              Commercial license
            </a>
          </div>
          <footer>
            OpenManage{" "}
            <span>
              Lightweight by design ·{" "}
              <a href="https://github.com/NishantJh/OpenManage">GitHub repository ↗</a>
            </span>
          </footer>
        </section>
      </main>
      {healthDevice && (
        <HealthModal
          healthDevice={healthDevice}
          healthResult={healthResult}
          healthBusy={healthBusy}
          onClose={() => {
            setHealthDevice(null);
            setHealthResult(null);
          }}
          onRunAgain={() => void runHealthCheck(healthDevice)}
        />
      )}
      {enrollingDevice && (
        <EnrollModal
          enrollingDevice={enrollingDevice}
          enrollForm={enrollForm}
          setEnrollForm={setEnrollForm}
          enrollError={enrollError}
          enrollSaving={enrollSaving}
          enroll={enroll}
          closeEnrollment={closeEnrollment}
        />
      )}
      {configDevice && (
        <ConfigModal
          device={configDevice}
          onClose={() => setConfigDevice(null)}
          onChanged={() => {
            void load(true);
            void loadAudit();
          }}
        />
      )}
      {backupAsk && (
        <Modal
          title="Delete backups too?"
          subtitle={backupAsk.d.name}
          onClose={() => setBackupAsk(null)}
        >
          <p>{backupAsk.msg}.</p>
          <div className="tools">
            <Button variant="danger" onClick={() => void remove(backupAsk.d, true)}>
              Delete device and backups
            </Button>
            <Button variant="ghost" onClick={() => setBackupAsk(null)}>
              Cancel
            </Button>
          </div>
        </Modal>
      )}
      <AdminPasswordPrompt />
      {changingPassword && (
        <PasswordModal
          target={null}
          onClose={() => setChangingPassword(false)}
          onDone={(text) => {
            setChangingPassword(false);
            setNotice(text);
            if (role === "admin") void loadAudit();
          }}
        />
      )}
      {showWizard && (
        <AddApWizard
          existing={wizardDevice}
          onClose={() => setShowWizard(false)}
          onAdvanced={() => {
            setShowWizard(false);
            if (wizardDevice) openEnrollment(wizardDevice);
            else setShowAdd(true);
          }}
          onAdded={(d) => {
            setShowWizard(false);
            setDevices((prev) =>
              prev.some((x) => x.id === d.id)
                ? prev.map((x) => (x.id === d.id ? d : x))
                : [d, ...prev],
            );
            void loadAudit();
            void runHealthCheck(d);
            setNotice(
              (wizardDevice ? "Set up " : "Added ") +
                d.name +
                ". Key installed and connection verified.",
            );
          }}
        />
      )}
      {radiusShown && (
        <div className="overlay">
          <div className="modal" style={wideModal}>
            <div className="modal-head">
              <div>
                <div className="eyebrow">WI-FI</div>
                <h2>RADIUS secret for {radiusShown.device.name}</h2>
                <p>Set up RADIUS on the device with the steps below.</p>
              </div>
            </div>
            <RadiusSetupSteps
              deviceName={radiusShown.device.name}
              deviceAddress={radiusShown.device.address}
              secret={radiusShown.secret}
            />
            <div className="modal-actions">
              <button type="button" className="primary" onClick={() => setRadiusShown(null)}>
                I have saved it
              </button>
            </div>
          </div>
        </div>
      )}
      {showAdd && (
        <AddDeviceModal
          form={form}
          setForm={setForm}
          saving={saving}
          add={add}
          onClose={() => setShowAdd(false)}
        />
      )}
      {moreOpen && (
        <Modal title="More" onClose={() => setMoreOpen(false)}>
          <div className="ui-stack">
            {moreSections.map((x) => (
              <Button
                key={x.key}
                variant="ghost"
                icon={sectionIcons[x.key]}
                className="ui-more-link"
                onClick={() => {
                  setMoreOpen(false);
                  navigate(pathOf(x.pages[0]));
                }}
              >
                {x.label}
              </Button>
            ))}
          </div>
        </Modal>
      )}
    </div>
  );
}
