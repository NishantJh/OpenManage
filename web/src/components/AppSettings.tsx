import { useEffect, useState } from "react";
import { Bell, Clock, Plug, SlidersHorizontal, TriangleAlert, Users } from "lucide-react";
import type { ReactNode } from "react";
import type { Device, MonitoringSettings, Role } from "../types";
import { advancedPages, navigate, pages, pathOf } from "../nav";
import { Callout, Disclosure, Tabs, Toggle } from "./ui";
import FleetSettings from "./FleetSettings";
import SharedWifiSettings from "./SharedWifiSettings";
import MonitoringScheduleCard from "./MonitoringScheduleCard";
import BackupSettingsCard from "./BackupSettingsCard";
import SnapshotScheduleCard from "./SnapshotScheduleCard";
import DigestCard from "./DigestCard";
import ChatDestinations from "./ChatDestinations";
import HomeAssistantSettings from "./HomeAssistantSettings";
import HomeAssistantPlacement from "./HomeAssistantPlacement";
import type { SettingsTab } from "./SettingsLink";

const tabs: { key: SettingsTab; label: string; icon: ReactNode }[] = [
  { key: "general", label: "General", icon: <SlidersHorizontal size={15} /> },
  { key: "schedules", label: "Schedules", icon: <Clock size={15} /> },
  { key: "notifications", label: "Notifications", icon: <Bell size={15} /> },
  { key: "integrations", label: "Integrations", icon: <Plug size={15} /> },
];
const validTabs = new Set<SettingsTab>(tabs.map((t) => t.key));

function tabFromURL(): SettingsTab {
  const t = new URLSearchParams(window.location.search).get("tab") as SettingsTab | null;
  return t && validTabs.has(t) ? t : "general";
}

// One home for app-wide settings (F1): fleet time/NTP, schedules, notifications and
// integrations. Simple mode is the one preference every role may change; the rest stays
// administrator-only.
function PreferencesSection({
  simple,
  onSimpleChange,
  busy,
  error,
}: {
  simple: boolean;
  onSimpleChange: (next: boolean) => void;
  busy: boolean;
  error: string;
}) {
  return (
    <section className="audit-section">
      <div className="section-head">
        <div className="settings-lead">
          <span className="ui-tile ui-tile-gray">
            <SlidersHorizontal size={16} />
          </span>
          <div>
            <h2>Simple mode</h2>
            <p>Show the everyday pages and hide the expert ones.</p>
          </div>
        </div>
      </div>
      <Toggle
        label="Simple mode"
        checked={simple}
        disabled={busy}
        onChange={(next) => onSimpleChange(next)}
        stateText="Hides advanced pages. You can still open them from here."
      />
      {error && (
        <Callout tone="warn" icon={<TriangleAlert size={15} />}>
          {error}
        </Callout>
      )}
      <Disclosure title="Advanced pages" count={advancedPages.length}>
        <ul className="ui-stack">
          {advancedPages.map((key) => {
            const page = pages.find((p) => p.key === key)!;
            return (
              <li key={key}>
                <a
                  className="ui-card-link"
                  href={pathOf(key)}
                  onClick={(e) => {
                    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                    e.preventDefault();
                    navigate(pathOf(key));
                  }}
                >
                  {page.label}
                </a>
              </li>
            );
          })}
        </ul>
      </Disclosure>
    </section>
  );
}

export default function AppSettings({
  role,
  devices,
  settings,
  onSaved,
  onChanged,
  simple,
  onSimpleChange,
  simpleBusy,
  simpleError,
}: {
  role: Role;
  devices: Device[];
  settings: MonitoringSettings | null;
  onSaved: (s: MonitoringSettings) => void;
  onChanged: () => void;
  simple: boolean;
  onSimpleChange: (next: boolean) => void;
  simpleBusy: boolean;
  simpleError: string;
}) {
  const [tab, setTab] = useState<SettingsTab>(tabFromURL);
  useEffect(() => {
    const on = () => setTab(tabFromURL());
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  if (role !== "admin")
    return (
      <div className="settings-page">
        <PreferencesSection
          simple={simple}
          onSimpleChange={onSimpleChange}
          busy={simpleBusy}
          error={simpleError}
        />
        <div className="notice">Only administrators can change the other app settings.</div>
      </div>
    );
  return (
    <div className="settings-page">
      <div className="page-tabs">
        <Tabs
          items={[
            ...tabs,
            { key: "people" as const, label: "People", icon: <Users size={15} />, href: "/people" },
          ]}
          value={tab}
          onChange={(k) => (k === "people" ? navigate("/people") : setTab(k))}
          label="Settings sections"
        />
      </div>
      {tab === "general" && (
        <>
          <PreferencesSection
            simple={simple}
            onSimpleChange={onSimpleChange}
            busy={simpleBusy}
            error={simpleError}
          />
          <section className="audit-section">
            <div className="section-head">
              <div className="settings-lead">
                <span className="ui-tile ui-tile-violet">
                  <Clock size={16} />
                </span>
                <div>
                  <h2>Time and NTP for all devices</h2>
                  <p>
                    Set it once for every device. A single device overrides its role, which
                    overrides all devices.
                  </p>
                </div>
              </div>
            </div>
            <FleetSettings devices={devices} onChanged={onChanged} />
          </section>
          <section className="audit-section">
            <SharedWifiSettings devices={devices} onChanged={onChanged} />
          </section>
        </>
      )}
      {tab === "schedules" && (
        <div className="settings-grid">
          <MonitoringScheduleCard settings={settings} isAdmin onSaved={onSaved} />
          <BackupSettingsCard settings={settings} isAdmin onSaved={onSaved} />
          <SnapshotScheduleCard settings={settings} isAdmin onSaved={onSaved} />
          <DigestCard settings={settings} isAdmin onSaved={onSaved} />
        </div>
      )}
      {tab === "notifications" && (
        <section className="audit-section">
          <div className="section-head">
            <div className="settings-lead">
              <span className="ui-tile ui-tile-amber">
                <Bell size={16} />
              </span>
              <div>
                <h2>Notifications</h2>
                <p>Device alerts and the chats a guest Wi-Fi QR can be sent to.</p>
              </div>
            </div>
          </div>
          <ChatDestinations onChanged={onChanged} />
        </section>
      )}
      {tab === "integrations" && (
        <div className="settings-stack">
          <section className="audit-section">
            <div className="section-head">
              <div className="settings-lead">
                <span className="ui-tile ui-tile-blue">
                  <Plug size={16} />
                </span>
                <div>
                  <h2>Home Assistant</h2>
                  <p>
                    Publish room counts over MQTT. Counts only; nothing is written to Home
                    Assistant.
                  </p>
                </div>
              </div>
            </div>
            <HomeAssistantSettings onChanged={onChanged} />
          </section>
          <section className="audit-section">
            <div className="section-head">
              <div className="settings-lead">
                <span className="ui-tile ui-tile-teal">
                  <SlidersHorizontal size={16} />
                </span>
                <div>
                  <h2>Home Assistant room hints</h2>
                  <p>Read-only. Home Assistant devices with a room train the room map.</p>
                </div>
              </div>
            </div>
            <HomeAssistantPlacement onChanged={onChanged} />
          </section>
        </div>
      )}
    </div>
  );
}
