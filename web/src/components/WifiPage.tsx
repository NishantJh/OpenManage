import { useState } from "react";
import type { ReactNode } from "react";
import type { Device, Role } from "../types";
import WifiRoaming from "./WifiRoaming";
import WifiAdvisor from "./WifiAdvisor";
import RoamingProfile from "./RoamingProfile";
import LearnedRoaming from "./LearnedRoaming";
import AutoChannel from "./AutoChannel";
import BestPractice from "./BestPractice";
import WifiSection from "./WifiSection";
import SettingsLink from "./SettingsLink";
import WifiClients from "./WifiClients";
import WifiPassphraseCard from "./WifiPassphraseCard";
import { KpiTile, Tabs } from "./ui";

type Tab = "networks" | "clients" | "roaming" | "channels";

const tabs: { key: Tab; label: string }[] = [
  { key: "networks", label: "Networks" },
  { key: "clients", label: "Clients" },
  { key: "roaming", label: "Roaming" },
  { key: "channels", label: "Channels" },
];

function Section({ title, desc, children }: { title: string; desc: string; children: ReactNode }) {
  return <section className="audit-section">
    <div className="section-head"><div><h2>{title}</h2><p>{desc}</p></div></div>
    {children}
  </section>;
}

// One page for the Wi-Fi work, split by job. The long single scroll mixed roaming,
// channels, Home Assistant, fleet settings and RADIUS; each tab now owns one job.
// Guest Wi-Fi has its own sidebar page.
export default function WifiPage({ devices, role, onChanged }: { devices: Device[]; role: Role; onChanged: () => void }) {
  const [tab, setTab] = useState<Tab>("networks");
  const isAdmin = role === "admin", canWrite = isAdmin || role === "operator";
  const online = devices.filter(d => d.status === "online").length;
  const drifted = devices.filter(d => d.config_drift).length;
  const aps = devices.filter(d => d.role === "access_point").length;
  return <div className="wifi-page">
    <Tabs items={tabs} value={tab} onChange={setTab} label="Wi-Fi sections"/>

    {tab === "networks" && <>
      <div className="ui-home-kpis">
        <KpiTile compact label="Devices" value={devices.length} tone="violet" footer={<span>{aps} access points</span>}/>
        <KpiTile compact label="Online" value={online} tone="green" footer={<span>{devices.length-online} offline</span>}/>
        <KpiTile compact label="Changed outside" value={drifted} tone="amber" footer={<span>{drifted?"Review before the next change":"Nothing drifted"}</span>}/>
      </div>
      <Section title="Roaming check" desc="Do all access points offer the same Wi-Fi, so phones can move between them? This only checks. Nothing is changed.">
        <WifiRoaming />
      </Section>
      {isAdmin&&<WifiPassphraseCard onChanged={onChanged}/>}
      {isAdmin ? <>
        <Section title="Best-practice checks" desc="Spots risky or unusual settings. Simple problems have a Fix button: you see exactly what changes before anything is applied.">
          <BestPractice onChanged={onChanged} />
        </Section>
        <SettingsLink tab="general">Fleet time zone and NTP</SettingsLink>
        <SettingsLink tab="integrations">Home Assistant and room hints</SettingsLink>
        <Section title="Wi-Fi sign-in (RADIUS)" desc="RADIUS gives each person their own Wi-Fi login instead of one shared password. Optional, off by default.">
          <WifiSection devices={devices} onChanged={onChanged} />
        </Section>
      </> : <div className="notice">Advanced Wi-Fi settings are available to administrators.</div>}
    </>}

    {tab === "clients" && <WifiClients devices={devices}/>}

    {tab === "roaming" && <>
      <Section title="Roaming check" desc="Do all access points offer the same Wi-Fi, so phones can move between them? This only checks. Nothing is changed.">
        <WifiRoaming />
      </Section>
      {canWrite && <Section title="Roaming profile" desc="Turn on the standard roaming helpers for one network on all access points at once, with a backup and one-click undo.">
        <RoamingProfile onChanged={onChanged} />
      </Section>}
      {canWrite && <Section title="Learned roaming settings" desc="Waits until enough roaming data is collected, then suggests turning on fast roaming and later shows whether it helped. This only suggests.">
        <LearnedRoaming />
      </Section>}
      <Section title="Roaming advisor" desc="Where devices cling to a weak access point, bounce between two, or where the Wi-Fi is weak or crowded. This only suggests.">
        <WifiAdvisor devices={devices}/>
      </Section>
    </>}

    {tab === "channels" && <Section title="Auto channel" desc="Optional, off by default. Re-picks 5 GHz and 6 GHz channels every hour by congestion, with a 60 second rollback on every change.">
      <AutoChannel onChanged={onChanged} />
    </Section>}
  </div>;
}
