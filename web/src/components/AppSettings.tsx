import { useEffect, useState } from "react";
import { Bell, Clock, Plug, SlidersHorizontal } from "lucide-react";
import type { ReactNode } from "react";
import type { Device, MonitoringSettings, Role } from "../types";
import { Tabs } from "./ui";
import FleetSettings from "./FleetSettings";
import SharedWifiSettings from "./SharedWifiSettings";
import MonitoringScheduleCard from "./MonitoringScheduleCard";
import BackupSettingsCard from "./BackupSettingsCard";
import SnapshotScheduleCard from "./SnapshotScheduleCard";
import ChatDestinations from "./ChatDestinations";
import HomeAssistantSettings from "./HomeAssistantSettings";
import HomeAssistantPlacement from "./HomeAssistantPlacement";
import type { SettingsTab } from "./SettingsLink";

const tabs:{key:SettingsTab;label:string;icon:ReactNode}[]=[
 {key:"general",label:"General",icon:<SlidersHorizontal size={15}/>},
 {key:"schedules",label:"Schedules",icon:<Clock size={15}/>},
 {key:"notifications",label:"Notifications",icon:<Bell size={15}/>},
 {key:"integrations",label:"Integrations",icon:<Plug size={15}/>},
];
const validTabs=new Set<SettingsTab>(tabs.map(t=>t.key));

function tabFromURL():SettingsTab{
 const t=new URLSearchParams(window.location.search).get("tab") as SettingsTab|null;
 return t&&validTabs.has(t)?t:"general";
}

// One home for app-wide settings (F1): fleet time/NTP, schedules, notifications and
// integrations. The old pages keep a one-line SettingsLink.
export default function AppSettings({role,devices,settings,onSaved,onChanged}:{role:Role;devices:Device[];settings:MonitoringSettings|null;onSaved:(s:MonitoringSettings)=>void;onChanged:()=>void}){
 const [tab,setTab]=useState<SettingsTab>(tabFromURL);
 useEffect(()=>{const on=()=>setTab(tabFromURL());window.addEventListener("popstate",on);return()=>window.removeEventListener("popstate",on)},[]);
 if(role!=="admin")return <div className="notice">Only administrators can change app settings.</div>;
 return <div className="settings-page">
  <Tabs items={tabs} value={tab} onChange={setTab} label="Settings sections"/>
  {tab==="general"&&<section className="audit-section"><div className="section-head"><div><h2>Fleet time and NTP</h2><p>Set a safe key once for every device. The narrowest scope wins.</p></div></div><FleetSettings devices={devices} onChanged={onChanged}/></section>}
  {tab==="general"&&<section className="audit-section"><div className="section-head"><div><h2>Shared Wi-Fi network</h2><p>One SSID and passphrase across every device that carries it. The passphrase is sealed and never returned.</p></div></div><SharedWifiSettings devices={devices} onChanged={onChanged}/></section>}
  {tab==="schedules"&&<div className="settings-grid">
   <MonitoringScheduleCard settings={settings} isAdmin onSaved={onSaved}/>
   <BackupSettingsCard settings={settings} isAdmin onSaved={onSaved}/>
   <SnapshotScheduleCard settings={settings} isAdmin onSaved={onSaved}/>
  </div>}
  {tab==="notifications"&&<section className="audit-section"><div className="section-head"><div><h2>Notifications</h2><p>Device alerts and the chats a guest Wi-Fi QR can be sent to.</p></div></div><ChatDestinations onChanged={onChanged}/></section>}
  {tab==="integrations"&&<div className="settings-stack">
   <section className="audit-section"><div className="section-head"><div><h2>Home Assistant</h2><p>Publish room counts over MQTT. Counts only; nothing is written to Home Assistant.</p></div></div><HomeAssistantSettings onChanged={onChanged}/></section>
   <section className="audit-section"><div className="section-head"><div><h2>Home Assistant room hints</h2><p>Read-only. Home Assistant devices with a room train the room map.</p></div></div><HomeAssistantPlacement onChanged={onChanged}/></section>
  </div>}
 </div>;
}
