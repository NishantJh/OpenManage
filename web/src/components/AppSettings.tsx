import { useEffect, useState } from "react";
import { Bell, Clock, Palette, Plug, SlidersHorizontal, Users } from "lucide-react";
import type { ReactNode } from "react";
import type { Device, MonitoringSettings, Role } from "../types";
import {
  APPEARANCE_EVENT,
  Callout,
  Card,
  Field,
  Segmented,
  Tabs,
  Toggle,
  accents,
  backgrounds,
  backgroundPatch,
  currentBackground,
  appearanceLabels,
  SwatchPicker,
  readAppearancePrefs,
  saveAppearancePrefs,
} from "./ui";
import FleetSettings from "./FleetSettings";
import SharedWifiSettings from "./SharedWifiSettings";
import MonitoringScheduleCard from "./MonitoringScheduleCard";
import BackupSettingsCard from "./BackupSettingsCard";
import SnapshotScheduleCard from "./SnapshotScheduleCard";
import DigestCard from "./DigestCard";
import SiteHistoryCard from "./SiteHistoryCard";
import DnsServerCard from "./DnsServerCard";
import ChatDestinations from "./ChatDestinations";
import HomeAssistantSettings from "./HomeAssistantSettings";
import HomeAssistantPlacement from "./HomeAssistantPlacement";
import UsersSection from "./UsersSection";
import StatusLogsCard from "./devices/StatusLogsCard";
import UpdateCard from "./UpdateCard";
import type { SettingsTab } from "./SettingsLink";
import { useUIPrefsContext } from "../useUIPrefs";

const tabs: { key: SettingsTab; label: string; icon: ReactNode }[] = [
  { key: "general", label: "General", icon: <SlidersHorizontal size={15} /> },
  { key: "schedules", label: "Schedules", icon: <Clock size={15} /> },
  { key: "notifications", label: "Notifications", icon: <Bell size={15} /> },
  { key: "integrations", label: "Integrations", icon: <Plug size={15} /> },
  { key: "appearance", label: "Appearance", icon: <Palette size={15} /> },
  { key: "people", label: "People", icon: <Users size={15} /> },
];
const validTabs = new Set<SettingsTab>(tabs.map((t) => t.key));

function tabFromURL(): SettingsTab {
  const t = new URLSearchParams(window.location.search).get("tab") as SettingsTab | null;
  return t && validTabs.has(t) ? t : "general";
}

function AppearanceCard() {
  const ui = useUIPrefsContext();
  const [prefs, setPrefs] = useState(readAppearancePrefs);
  useEffect(() => {
    const sync = () => setPrefs(readAppearancePrefs());
    window.addEventListener(APPEARANCE_EVENT, sync);
    return () => window.removeEventListener(APPEARANCE_EVENT, sync);
  }, []);
  return (
    <Card
      icon={<Palette size={16} aria-hidden="true" />}
      tone="violet"
      title={appearanceLabels.heading}
      subtitle={appearanceLabels.subtitle}
    >
      <div className="ui-stack">
        <SwatchPicker
          label={appearanceLabels.backgroundLabel}
          help={appearanceLabels.backgroundHelp}
          value={currentBackground(prefs)}
          options={backgrounds}
          onChange={(bg) => setPrefs(saveAppearancePrefs(backgroundPatch(bg)))}
        />
        <SwatchPicker
          label={appearanceLabels.accentLabel}
          help={appearanceLabels.accentHelp}
          value={prefs.accent}
          options={accents}
          onChange={(accent) => setPrefs(saveAppearancePrefs({ accent }))}
        />
        <Field label={appearanceLabels.densityLabel} help={appearanceLabels.densityHelp}>
          <Segmented
            label={appearanceLabels.densityLabel}
            value={prefs.density}
            onChange={(density) => setPrefs(saveAppearancePrefs({ density }))}
            options={[
              { value: "comfortable", label: appearanceLabels.densityComfortable },
              { value: "compact", label: appearanceLabels.densityCompact },
            ]}
          />
        </Field>
        <Toggle
          label={appearanceLabels.motionLabel}
          checked={prefs.motion === "reduce"}
          stateText={
            (prefs.motion === "reduce" ? "On" : "Off") + " · " + appearanceLabels.motionHelp
          }
          onChange={(on) => setPrefs(saveAppearancePrefs({ motion: on ? "reduce" : "standard" }))}
        />
        <Toggle
          label={appearanceLabels.fineTuneLabel}
          checked={ui.prefs.fine_tune_open}
          stateText={
            (ui.prefs.fine_tune_open ? "On" : "Off") + " · " + appearanceLabels.fineTuneHelp
          }
          onChange={(on) => void ui.setFineTuneOpen(on)}
        />
      </div>
    </Card>
  );
}

// One home for app-wide settings (F1): fleet time/NTP, schedules, notifications and
// integrations.
export default function AppSettings({
  username,
  role,
  devices,
  settings,
  onSaved,
  onChanged,
}: {
  username: string;
  role: Role;
  devices: Device[];
  settings: MonitoringSettings | null;
  onSaved: (s: MonitoringSettings) => void;
  onChanged: () => void;
}) {
  const [tab, setTabState] = useState<SettingsTab>(tabFromURL);
  const setTab = (next: SettingsTab) => {
    setTabState(next);
    const u = new URL(window.location.href);
    if (next === "general") u.searchParams.delete("tab");
    else u.searchParams.set("tab", next);
    window.history.replaceState(null, "", u.pathname + u.search);
  };
  useEffect(() => {
    const on = () => setTabState(tabFromURL());
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  if (role !== "admin")
    return (
      <div className="settings-page">
        <AppearanceCard />
        <Callout tone="info">Only administrators can change the other app settings.</Callout>
      </div>
    );
  return (
    <div className="settings-page">
      <div className="page-tabs">
        <Tabs
          items={tabs.map((t) => ({
            ...t,
            href: t.key === "general" ? "/preferences" : "/preferences?tab=" + t.key,
          }))}
          value={tab}
          onChange={setTab}
          label="Settings sections"
        />
      </div>
      {tab === "general" && (
        <>
          <section className="audit-section">
            <FleetSettings devices={devices} onChanged={onChanged} />
          </section>
          <section className="audit-section">
            <SharedWifiSettings devices={devices} onChanged={onChanged} />
          </section>
          <section className="audit-section">
            <SiteHistoryCard settings={settings} isAdmin onSaved={onSaved} />
          </section>
          <section className="audit-section">
            <DnsServerCard />
          </section>
          <section className="audit-section">
            <StatusLogsCard />
          </section>
          <section className="audit-section">
            <UpdateCard />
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
          <ChatDestinations onChanged={onChanged} />
        </section>
      )}
      {tab === "integrations" && (
        <div className="settings-stack">
          <section className="audit-section">
            <HomeAssistantSettings onChanged={onChanged} />
          </section>
          <section className="audit-section">
            <HomeAssistantPlacement onChanged={onChanged} />
          </section>
        </div>
      )}
      {tab === "appearance" && <AppearanceCard />}
      {tab === "people" && (
        <section className="audit-section">
          <UsersSection currentUsername={username} onChanged={onChanged} />
        </section>
      )}
    </div>
  );
}
