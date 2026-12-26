import { useEffect, useState } from "react";
import { Bell, Clock, Info, Palette, Plug, SlidersHorizontal, Users } from "lucide-react";
import type { ReactNode } from "react";
import type { Device, MonitoringSettings, Role } from "../types";
import { advancedPages, navigate, pages, pathOf } from "../nav";
import {
  APPEARANCE_EVENT,
  Button,
  Callout,
  Card,
  Disclosure,
  Field,
  Segmented,
  Tabs,
  Toggle,
  accents,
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
import ChatDestinations from "./ChatDestinations";
import HomeAssistantSettings from "./HomeAssistantSettings";
import HomeAssistantPlacement from "./HomeAssistantPlacement";
import UsersSection from "./UsersSection";
import StatusLogsCard from "./devices/StatusLogsCard";
import UpdateCard from "./UpdateCard";
import type { SettingsTab } from "./SettingsLink";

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
        <Field label={appearanceLabels.themeLabel} help={appearanceLabels.themeHelp}>
          <Segmented
            label={appearanceLabels.themeLabel}
            value={prefs.theme}
            onChange={(theme) => setPrefs(saveAppearancePrefs({ theme }))}
            options={[
              { value: "light", label: appearanceLabels.themeLight },
              { value: "dark", label: appearanceLabels.themeDark },
            ]}
          />
        </Field>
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
        <p className="field-help">
          <b>{appearanceLabels.depthLabel}:</b> {appearanceLabels.depthNote}
        </p>
      </div>
    </Card>
  );
}

// One home for app-wide settings (F1): fleet time/NTP, schedules, notifications and
// integrations. Simple/Expert depth is set from the top bar (ModeSwitch); this page only
// lists the pages that stay Expert-only.
function AdvancedPages() {
  return (
    <section className="audit-section">
      <Disclosure title="Advanced pages" count={advancedPages.length}>
        <p className="muted">Pages shown in Expert mode.</p>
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
  username,
  role,
  simple = false,
  devices,
  settings,
  onSaved,
  onChanged,
  onSimpleChange,
}: {
  username: string;
  role: Role;
  simple?: boolean;
  devices: Device[];
  settings: MonitoringSettings | null;
  onSaved: (s: MonitoringSettings) => void;
  onChanged: () => void;
  onSimpleChange?: (simple: boolean) => void;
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
        <AdvancedPages />
        <Callout tone="info">Only administrators can change the other app settings.</Callout>
      </div>
    );
  return (
    <div className="settings-page">
      <div className="page-tabs">
        <Tabs
          items={tabs
            .filter((t) => !simple || (t.key !== "schedules" && t.key !== "integrations"))
            .map((t) => ({
              ...t,
              href: t.key === "general" ? "/preferences" : "/preferences?tab=" + t.key,
            }))}
          value={tab}
          onChange={setTab}
          label="Settings sections"
        />
      </div>
      {simple && (tab === "schedules" || tab === "integrations") && (
        <Callout tone="info" icon={<Info size={15} />}>
          <span>
            {tab === "schedules"
              ? "Schedules are for Expert mode."
              : "Integrations are for Expert mode."}
          </span>
          {onSimpleChange && (
            <Button variant="secondary" size="sm" onClick={() => onSimpleChange(false)}>
              Switch to Expert
            </Button>
          )}
        </Callout>
      )}
      {tab === "general" && (
        <>
          {!simple && <AdvancedPages />}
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
