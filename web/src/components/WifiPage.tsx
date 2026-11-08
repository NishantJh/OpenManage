import { useState } from "react";
import type { ReactNode } from "react";
import type { Device, Role } from "../types";
import WifiRoaming from "./WifiRoaming";
import WifiAdvisor from "./WifiAdvisor";
import RoamingProfile from "./RoamingProfile";
import LearnedRoaming from "./LearnedRoaming";
import AutoChannel from "./AutoChannel";
import GuestWifiQR from "./GuestWifiQR";
import ChatDestinations from "./ChatDestinations";
import BestPractice from "./BestPractice";
import FleetSettings from "./FleetSettings";
import HomeAssistantSettings from "./HomeAssistantSettings";
import HomeAssistantPlacement from "./HomeAssistantPlacement";
import WifiSection from "./WifiSection";

type Tab = "overview" | "roaming" | "channels" | "guests" | "advanced";

const tabs: { key: Tab; label: string }[] = [
  { key: "overview", label: "Overview" },
  { key: "roaming", label: "Roaming" },
  { key: "channels", label: "Channels" },
  { key: "guests", label: "Guests" },
  { key: "advanced", label: "Advanced" },
];

function Section({ title, desc, children }: { title: string; desc: string; children: ReactNode }) {
  return <section className="audit-section">
    <div className="section-head"><div><h2>{title}</h2><p>{desc}</p></div></div>
    {children}
  </section>;
}

// One page for the Wi-Fi work, split by job. The long single scroll mixed roaming,
// channels, guests, Home Assistant, fleet settings and RADIUS; each tab now owns one job.
export default function WifiPage({ devices, role, onChanged }: { devices: Device[]; role: Role; onChanged: () => void }) {
  const [tab, setTab] = useState<Tab>("overview");
  const isAdmin = role === "admin", canWrite = isAdmin || role === "operator";
  const online = devices.filter(d => d.status === "online").length;
  const drifted = devices.filter(d => d.config_drift).length;
  return <div className="wifi-page">
    <div className="section-tabs" role="tablist" aria-label="Wi-Fi sections">
      {tabs.map(t => <button key={t.key} role="tab" aria-selected={tab === t.key} className={tab === t.key ? "active" : ""} onClick={() => setTab(t.key)}>{t.label}</button>)}
    </div>

    {tab === "overview" && <>
      <div className="home-counts wifi-summary">
        <div className="home-count"><strong>{devices.length}</strong><span>{devices.length === 1 ? "device" : "devices"}</span></div>
        <div className="home-count"><strong>{online}</strong><span>online</span></div>
        <div className="home-count"><strong>{drifted}</strong><span>unreviewed changes</span></div>
      </div>
      <Section title="Roaming check" desc="Do all access points offer the same Wi-Fi, so phones can move between them? This only checks. Nothing is changed.">
        <WifiRoaming />
      </Section>
    </>}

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
        <WifiAdvisor />
      </Section>
    </>}

    {tab === "channels" && <Section title="Auto channel" desc="Optional, off by default. Re-picks 5 GHz and 6 GHz channels every hour by congestion, with a 60 second rollback on every change.">
      <AutoChannel onChanged={onChanged} />
    </Section>}

    {tab === "guests" && <>
      {canWrite ? <Section title="Guest Wi-Fi QR" desc="Show a code visitors can scan to join your guest Wi-Fi. This only reads the saved configuration.">
        <GuestWifiQR devices={devices} role={role} />
      </Section> : <div className="notice">Only administrators and operators can show the guest Wi-Fi QR.</div>}
      {isAdmin && <Section title="Chat destinations" desc="Telegram or Discord chats a guest Wi-Fi QR can be sent to. Tokens are stored encrypted and never shown again.">
        <ChatDestinations onChanged={onChanged} />
      </Section>}
    </>}

    {tab === "advanced" && (isAdmin ? <>
      <Section title="Best-practice checks" desc="Spots risky or unusual settings. Simple problems have a Fix button: you see exactly what changes before anything is applied.">
        <BestPractice onChanged={onChanged} />
      </Section>
      <Section title="Fleet settings" desc="Set the time zone and NTP servers once and apply them to every device, with a preview, a backup and one-click undo.">
        <FleetSettings devices={devices} onChanged={onChanged} />
      </Section>
      <Section title="Home Assistant" desc="Optional. Sends how many tracked devices are in each room to Home Assistant over MQTT. Counts only; nothing is written to Home Assistant.">
        <HomeAssistantSettings onChanged={onChanged} />
      </Section>
      <Section title="Home Assistant room hints" desc="Optional and read-only. Home Assistant devices with a room train the room map for you.">
        <HomeAssistantPlacement onChanged={onChanged} />
      </Section>
      <Section title="Advanced: Wi-Fi sign-in (RADIUS)" desc="RADIUS gives each person their own Wi-Fi login instead of one shared password. Optional, off by default.">
        <WifiSection devices={devices} onChanged={onChanged} />
      </Section>
    </> : <div className="notice">Advanced Wi-Fi settings are available to administrators.</div>)}
  </div>;
}
