import SupportLinks from "./SupportLinks";
import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { Plus, RefreshCw, Search, CircleHelp, AlertTriangle, LogOut, Router, KeyRound } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { AuditEvent, Device, HealthResponse, MonitoringCheck, MonitoringSettings, Role } from "../types";
import { navigate, pages, pathOf, sectionOf, sections, useDeviceRoute, usePage } from "../nav";
import type { PageKey } from "../nav";
import Sidebar, { sectionIcons } from "./Sidebar";
import SectionTabs from "./SectionTabs";
import DevicePage from "./DevicePage";
import MonitoringHistory from "./MonitoringHistory";
import DeviceTable from "./DeviceTable";
import AuditLog from "./AuditLog";
import HealthModal from "./HealthModal";
import EnrollModal from "./EnrollModal";
import AddApWizard from "./AddApWizard";
import RadiusSetupSteps, { wideModal } from "./RadiusSetupSteps";
import AddDeviceModal from "./AddDeviceModal";
import type { DeviceForm } from "./AddDeviceModal";
import ConfigModal from "./ConfigModal";
import SnapshotScheduleCard from "./SnapshotScheduleCard";
import BackupSettingsCard from "./BackupSettingsCard";
import DeviceBackups from "./DeviceBackups";
import DeviceFirmware from "./DeviceFirmware";
import FirmwareRollouts from "./FirmwareRollouts";
import SoftwareSources from "./SoftwareSources";
import UsersSection from "./UsersSection";
import WifiRoaming from "./WifiRoaming";
import BestPractice from "./BestPractice";
import WifiAdvisor from "./WifiAdvisor";
import RoamingProfile from "./RoamingProfile";
import LearnedRoaming from "./LearnedRoaming";
import FleetSettings from "./FleetSettings";
import AutoChannel from "./AutoChannel";
import GuestWifiQR from "./GuestWifiQR";
import ChatDestinations from "./ChatDestinations";
import HomeAssistantSettings from "./HomeAssistantSettings";
import HomeAssistantPlacement from "./HomeAssistantPlacement";
import RoomPresence from "./RoomPresence";
import Ipam from "./Ipam";
import WifiSection from "./WifiSection";
import Home from "./Home";
import FloorPlan from "./FloorPlan";
import PasswordModal from "./PasswordModal";
import DeviceSettings from "./DeviceSettings";

const headings:Record<PageKey,[string,string]>={
 overview:["Home","What is running, and what needs you."],
 devices:["Devices","Every device OpenManage looks after."],
 floorplan:["Map","Where your access points and devices sit, room by room."],
 configuration:["Wi-Fi","Check that phones can move between your access points. Optional sign-in with RADIUS is under Advanced."],
 monitoring:["Checks","Scheduled health checks and their history."],
 ipam:["Addresses","Which IP addresses your network uses, and where each one comes from. Read-only."],
 people:["People","Who can sign in to OpenManage, and what they can do."],
 activity:["Activity","Who did what, and when."],
 backups:["Backups","Back up a device, restore it, and spot changes made outside OpenManage."],
 firmware:["Updates","Update a device's software, or add extra packages. Nothing is installed until you confirm."],
 firmwareAdvanced:["Updates","Advanced: update several devices in stages, and see exactly what a device has installed."],
 settings:["Device settings","See and change a device's settings."],
 device:["Device",""],
};

export default function Dashboard({username,role,onLogout}:{username:string;role:string;onLogout:()=>void}){
 const [devices,setDevices]=useState<Device[]>([]),[loading,setLoading]=useState(true),[error,setError]=useState(""),[query,setQuery]=useState(""),[showAdd,setShowAdd]=useState(false),[showWizard,setShowWizard]=useState(false),[wizardDevice,setWizardDevice]=useState<Device|null>(null),[radiusShown,setRadiusShown]=useState<{device:Device;secret:string}|null>(null),[saving,setSaving]=useState(false),[notice,setNotice]=useState("");
 const [form,setForm]=useState<DeviceForm>({name:"",address:"",model:"",firmware:""}),[audit,setAudit]=useState<AuditEvent[]>([]),[auditLoading,setAuditLoading]=useState(true),[auditError,setAuditError]=useState("");
 const [enrollingDevice,setEnrollingDevice]=useState<Device|null>(null),[enrollForm,setEnrollForm]=useState({username:"root",private_key:"",expected_fingerprint:""}),[enrollSaving,setEnrollSaving]=useState(false),[enrollError,setEnrollError]=useState<{message:string;code?:string}|null>(null);
 const [healthDevice,setHealthDevice]=useState<Device|null>(null),[healthResult,setHealthResult]=useState<HealthResponse|null>(null),[healthBusy,setHealthBusy]=useState(false);
 const [monitoring,setMonitoring]=useState(false),[monitorInterval,setMonitorInterval]=useState(300),[monitorHistory,setMonitorHistory]=useState<MonitoringCheck[]>([]),[monitorBusy,setMonitorBusy]=useState(false),[monitorMessage,setMonitorMessage]=useState("");
 const [configDevice,setConfigDevice]=useState<Device|null>(null),[savedSettings,setSavedSettings]=useState<MonitoringSettings|null>(null),[changingPassword,setChangingPassword]=useState(false);
 const page=usePage(),pageInfo=pages.find(x=>x.key===page)!;
 const monitorIntervalDirty=useRef(false);
 const deviceRoute=useDeviceRoute();
 async function load(silent=false){if(!silent)setLoading(true);setError("");try{const r=await apiFetch("/api/devices");if(!r.ok)throw Error();setDevices(await r.json())}catch{setError("Could not reach the API. Check that OpenManage and PostgreSQL are running.")}finally{if(!silent)setLoading(false)}}
 async function loadAudit(){setAuditLoading(true);setAuditError("");try{const r=await apiFetch("/api/audit");if(!r.ok)throw Error();setAudit(await r.json())}catch{setAuditError("Could not load audit events.")}finally{setAuditLoading(false)}}
 async function loadMonitoring(){try{const [settingsResponse,historyResponse]=await Promise.all([apiFetch("/api/monitoring/settings"),apiFetch("/api/monitoring/history?limit=50")]);if(!settingsResponse.ok||!historyResponse.ok)throw Error();const settings=await settingsResponse.json() as MonitoringSettings;setSavedSettings(settings);setMonitoring(Boolean(settings.enabled));if(!monitorIntervalDirty.current)setMonitorInterval(Number(settings.interval_seconds)||300);setMonitorHistory(await historyResponse.json())}catch{setMonitorMessage("Could not load persistent monitoring state. Check the API and database.")}}
 useEffect(()=>{void load();void loadAudit();void loadMonitoring();const timer=window.setInterval(()=>{void load(true);void loadMonitoring()},30000);return ()=>window.clearInterval(timer)},[]);
 async function saveMonitoringInterval(){setMonitorBusy(true);setMonitorMessage("");try{const data=await apiJSON<MonitoringSettings>("/api/monitoring/settings","PUT",{enabled:monitoring,interval_seconds:monitorInterval},"Could not save monitoring interval");setMonitoring(Boolean(data.enabled));setMonitorInterval(Number(data.interval_seconds)||300);monitorIntervalDirty.current=false;setMonitorMessage("Monitoring interval saved.");void loadMonitoring()}catch(e){setMonitorMessage(e instanceof Error?e.message:"Could not save monitoring interval")}finally{setMonitorBusy(false)}}
 async function toggleMonitoring(){setMonitorBusy(true);setMonitorMessage("");try{const data=await apiJSON<MonitoringSettings>("/api/monitoring/settings","PUT",{enabled:!monitoring,interval_seconds:monitorInterval},"Could not update monitoring settings");setMonitoring(Boolean(data.enabled));setMonitorInterval(Number(data.interval_seconds)||300);monitorIntervalDirty.current=false;setMonitorMessage(data.enabled?"Persistent monitoring enabled. Checks continue server-side when the dashboard is closed.":"Persistent monitoring disabled.");void loadMonitoring()}catch(e){setMonitorMessage(e instanceof Error?e.message:"Could not update monitoring settings")}finally{setMonitorBusy(false)}}
 const filtered=devices.filter(d=>[d.name,d.address,d.model,d.firmware].join(" ").toLowerCase().includes(query.toLowerCase()));
 async function add(e:FormEvent){e.preventDefault();setSaving(true);setNotice("");try{const {radius,...body}=form;const data=await apiJSON<Device>("/api/devices","POST",body,"Could not add device");setDevices(prev=>[data,...prev]);setForm({name:"",address:"",model:"",firmware:""});setShowAdd(false);setNotice("Device added to inventory.");void loadAudit();if(radius){try{const sec=await apiJSON<{secret:string}>("/api/devices/"+data.id+"/radius-secret","POST",undefined,"Could not create the RADIUS secret");setRadiusShown({device:data,secret:sec.secret})}catch{setNotice("Added "+data.name+", but the RADIUS secret could not be created. Create it on the Configuration page.")}}}catch(e){setNotice(e instanceof Error?e.message:"Could not add device")}finally{setSaving(false)}}
 function openEnrollment(d:Device){setEnrollForm({username:"root",private_key:"",expected_fingerprint:""});setEnrollError(null);setEnrollingDevice(d);setNotice("")}
 function closeEnrollment(){setEnrollingDevice(null);setEnrollError(null);setEnrollForm({username:"root",private_key:"",expected_fingerprint:""})}
 async function enroll(e:FormEvent){e.preventDefault();if(!enrollingDevice)return;setEnrollSaving(true);setNotice("");setEnrollError(null);try{const r=await apiFetch("/api/devices/"+enrollingDevice.id+"/enroll","POST",enrollForm);const data=await r.json().catch(()=>({}));if(!r.ok){setEnrollError({message:data.error||"SSH enrollment failed",code:data.code});return}setDevices(prev=>prev.map(d=>d.id===enrollingDevice.id?{...d,status:"online",last_seen_at:data.updated_at,has_key:true}:d));setNotice("SSH authentication verified and credential stored for "+enrollingDevice.name+".");closeEnrollment();void loadAudit()}catch{setEnrollError({message:"Could not reach the OpenManage API. Check that the server is running."})}finally{setEnrollSaving(false);setEnrollForm(prev=>({...prev,private_key:""}))}}
 async function runHealthCheck(d:Device){setHealthDevice(d);setHealthResult(null);setHealthBusy(true);setNotice("");try{const data=await apiJSON<HealthResponse>("/api/devices/"+d.id+"/health-check","POST",undefined,"Health check failed");setHealthResult(data);setDevices(prev=>prev.map(item=>item.id===d.id?{...item,status:data.status as Device["status"],last_seen_at:data.checked_at}:item));void load(true);void loadAudit()}catch(e){setNotice(e instanceof Error?e.message:"Health check failed");setHealthDevice(null)}finally{setHealthBusy(false)}}
 async function remove(d:Device){if(!window.confirm("Remove "+d.name+" from inventory? Its stored configuration backups and snapshots are deleted with it."))return;const r=await apiFetch("/api/devices/"+d.id,"DELETE");if(r.ok){setDevices(prev=>prev.filter(x=>x.id!==d.id));setNotice("Device removed.");void loadAudit()}else setNotice("Could not remove device.")}
 const online=devices.filter(d=>d.status==="online").length,offline=devices.filter(d=>d.status==="offline").length,drifted=devices.filter(d=>d.config_drift).length;
 return <div className="shell"><a className="skip-link" href="#main-content">Skip to content</a><Sidebar deviceCount={devices.length} username={username} role={role}/>
 <main className="main"><header className="topbar"><div className="breadcrumb">{sectionOf(page).label}{sectionOf(page).pages[0]!==page&&<><span>/</span> <b>{pageInfo.label}</b></>}</div><div className="top-right"><CircleHelp size={18}/><span className="signed-in">{username}</span><button className="logout" onClick={()=>setChangingPassword(true)} title="Change your password" aria-label="Change your password"><KeyRound size={15}/><span className="logout-label"> Password</span></button><button className="logout" onClick={()=>void onLogout()} title="Sign out" aria-label="Sign out"><LogOut size={15}/><span className="logout-label"> Sign out</span></button></div></header><nav className="mobile-nav" aria-label="Sections">{sections.map(x=><a key={x.key} href={pathOf(x.pages[0])} className={x.key===sectionOf(page).key?"active":""} aria-current={x.key===sectionOf(page).key?"page":undefined} onClick={e=>{if(e.metaKey||e.ctrlKey||e.shiftKey||e.button!==0)return;e.preventDefault();navigate(pathOf(x.pages[0]))}}>{sectionIcons[x.key]}<span>{x.label}</span></a>)}</nav><section className="content" id="main-content" tabIndex={-1}><SectionTabs role={role}/>{!deviceRoute&&<div className="heading"><div><h1>{headings[page][0]}</h1><p>{headings[page][1]}</p></div>{(page==="devices"||(page==="overview"&&devices.length>0))&&<button className="primary" onClick={()=>{setWizardDevice(null);setShowWizard(true)}}><Plus size={16}/> Add device</button>}</div>}
 {notice&&<div className="notice">{notice}<button onClick={()=>setNotice("")}>Dismiss</button></div>}{error&&<div className="error"><AlertTriangle size={17}/>{error}<button onClick={()=>void load()}><RefreshCw size={15}/> Retry</button></div>}
 {page==="devices"&&<div className="section-head"><div><h2>All devices</h2></div><div className="tools"><div className="search"><Search size={16}/><input aria-label="Search devices" placeholder="Search devices..." value={query} onChange={e=>setQuery(e.target.value)}/></div><button className="secondary" onClick={()=>void load()}><RefreshCw size={15}/> Refresh</button></div></div>}
 {page==="monitoring"&&<div className="section-head"><div><h2>Scheduled checks</h2><p>OpenManage keeps checking your devices even when this page is closed.</p></div><div className="tools">{role==="admin"?<><select aria-label="Monitoring interval" className="secondary" value={monitorInterval} onChange={e=>{monitorIntervalDirty.current=true;setMonitorInterval(Number(e.target.value))}} disabled={monitorBusy}><option value={60}>Every 1 minute</option><option value={300}>Every 5 minutes</option><option value={600}>Every 10 minutes</option><option value={900}>Every 15 minutes</option><option value={1800}>Every 30 minutes</option><option value={3600}>Every 60 minutes</option></select><button className="secondary" onClick={()=>void saveMonitoringInterval()} disabled={monitorBusy}>Save interval</button><button className={monitoring?"primary":"secondary"} onClick={()=>void toggleMonitoring()} disabled={monitorBusy}>{monitorBusy?"Saving…":monitoring?"Disable monitoring":"Enable monitoring"}</button></>:<span className="muted">Only administrators can change monitoring settings.</span>}</div></div>}
 {page==="monitoring"&&monitorMessage&&<div className="notice">{monitorMessage}<button onClick={()=>setMonitorMessage("")}>Dismiss</button></div>}
 {page==="monitoring"&&<MonitoringHistory monitorHistory={monitorHistory} onRefresh={()=>void loadMonitoring()}/>}
  {deviceRoute&&<DevicePage device={devices.find(x=>x.id===deviceRoute.id)} loading={loading} tab={deviceRoute.tab} role={role as Role} devices={devices} savedSettings={savedSettings} healthBusy={healthBusy} onHealthCheck={d=>void runHealthCheck(d)} onEnroll={d=>{if(d.has_key){openEnrollment(d);return}setNotice("");setWizardDevice(d);setShowWizard(true)}} onRemove={d=>void remove(d)} onReviewChanges={d=>{setNotice("");setConfigDevice(d)}} onChanged={()=>void loadAudit()}/>}
  {page==="devices"&&!deviceRoute&&<DeviceTable devices={devices} filtered={filtered} loading={loading} query={query} role={role} healthBusy={healthBusy} onHealthCheck={d=>void runHealthCheck(d)} onEnroll={d=>{if(d.has_key){openEnrollment(d);return}setNotice("");setWizardDevice(d);setShowWizard(true)}} onRemove={d=>void remove(d)} onAdd={()=>{setWizardDevice(null);setShowWizard(true)}} onConfig={d=>{setNotice("");setConfigDevice(d)}}/>}
  {page==="settings"&&!deviceRoute&&(role==="admin"?<DeviceSettings devices={devices} role={role}/>:<div className="notice">Device settings are available to administrators.</div>)}
 {page==="people"&&(role==="admin"?<UsersSection currentUsername={username} onChanged={()=>void loadAudit()}/>:<div className="notice">Only administrators can manage people.</div>)}
 {page==="configuration"&&<div className="audit-section"><div className="section-head"><div><h2>Roaming advisor</h2><p>Where devices cling to a weak access point, bounce between two, or where the Wi-Fi is weak or crowded. This only suggests. Nothing is changed.</p></div></div><WifiAdvisor/></div>}
 {page==="configuration"&&(role==="admin"||role==="operator")&&<div className="audit-section"><div className="section-head"><div><h2>Learned roaming settings</h2><p>Waits until enough roaming data is collected, then suggests turning on fast roaming and later shows whether it helped. This only suggests. Nothing is changed.</p></div></div><LearnedRoaming/></div>}
 {page==="configuration"&&(role==="admin"||role==="operator")&&<div className="audit-section"><div className="section-head"><div><h2>Guest Wi-Fi QR</h2><p>Show a code visitors can scan to join your guest Wi-Fi. This only reads the saved configuration. Nothing is changed.</p></div></div><GuestWifiQR devices={devices} role={role}/></div>}
 {page==="configuration"&&role==="admin"&&<><div className="audit-section"><div className="section-head"><div><h2>Chat destinations</h2><p>Telegram or Discord chats a guest Wi-Fi QR can be sent to. Tokens are stored encrypted and never shown again.</p></div></div><ChatDestinations onChanged={()=>void loadAudit()}/></div><div className="audit-section"><div className="section-head"><div><h2>Home Assistant</h2><p>Optional. Sends how many tracked devices are in each room to Home Assistant over MQTT. Counts only: no names, addresses or IDs. Credentials are stored encrypted and never shown again.</p></div></div><HomeAssistantSettings onChanged={()=>void loadAudit()}/></div><div className="audit-section"><div className="section-head"><div><h2>Home Assistant room hints</h2><p>Optional and read-only. Home Assistant devices that have a room train the room map for you.</p></div></div><HomeAssistantPlacement onChanged={()=>void loadAudit()}/></div><div className="audit-section"><div className="section-head"><div><h2>Best-practice checks</h2><p>Spots risky or unusual settings on your devices. Simple problems have a Fix button: you see exactly what changes before anything is applied.</p></div></div><BestPractice onChanged={()=>void loadAudit()}/></div><div className="audit-section"><div className="section-head"><div><h2>Fleet settings</h2><p>Set the time zone and NTP servers once and apply them to every device, with a preview, a backup and one-click undo.</p></div></div><FleetSettings devices={devices} onChanged={()=>void loadAudit()}/></div><div className="audit-section"><div className="section-head"><div><h2>Wi-Fi roaming</h2><p>Do all your access points offer the same Wi-Fi, so phones can move between them? This only checks. Nothing is changed.</p></div></div><WifiRoaming/></div><div className="audit-section"><div className="section-head"><div><h2>Roaming profile</h2><p>Turn on the standard roaming helpers for one network on all your access points at once, with a backup and one-click undo.</p></div></div><RoamingProfile onChanged={()=>void loadAudit()}/></div><div className="audit-section"><div className="section-head"><div><h2>Auto channel</h2><p>Optional. Picks less crowded 5 GHz and 6 GHz channels every hour. Changing a channel briefly disconnects devices on that radio.</p></div></div><AutoChannel onChanged={()=>void loadAudit()}/></div><WifiSection devices={devices} onChanged={()=>void loadAudit()}/></>}
 {page==="ipam"&&<Ipam role={role as Role}/>}
 {page==="floorplan"&&<><FloorPlan devices={devices} role={role as Role} onChanged={()=>void loadAudit()}/><div className="audit-section"><div className="section-head"><div><h2>Time in rooms</h2><p>How long each tracked device was in each room, and how many times it came in. Read-only.</p></div></div><RoomPresence/></div></>}
 {page==="activity"&&<AuditLog audit={audit} auditLoading={auditLoading} auditError={auditError} onRefresh={()=>void loadAudit()}/>}
 {page==="overview"&&<Home devices={devices} monitoring={monitoring} history={monitorHistory} audit={audit} loading={loading} onAdd={()=>{setWizardDevice(null);setShowWizard(true)}} onReviewChanges={d=>{setNotice("");setConfigDevice(d)}}/>}
 {page==="firmware"&&<><DeviceFirmware view="update" devices={devices} role={role as Role} onChanged={()=>void loadAudit()}/><SoftwareSources devices={devices} role={role as Role}/></>}
 {page==="firmwareAdvanced"&&<><FirmwareRollouts devices={devices} role={role as Role} onChanged={()=>void loadAudit()}/><DeviceFirmware view="advanced" devices={devices} role={role as Role} onChanged={()=>void loadAudit()}/></>}
 {page==="backups"&&<DeviceBackups devices={devices} role={role as Role} settings={savedSettings} onChanged={()=>void loadAudit()}/>}
 {page==="backups"&&<div className="bottom-cards"><BackupSettingsCard settings={savedSettings} isAdmin={role==="admin"} onSaved={s=>{setSavedSettings(s);void loadAudit()}}/><SnapshotScheduleCard settings={savedSettings} isAdmin={role==="admin"} onSaved={s=>{setSavedSettings(s);void loadAudit()}}/></div>}
 {page==="configuration"&&role!=="admin"&&<div className="notice">Only administrators can change network configuration.</div>}
<div className="support support-mobile"><small>Free and open source</small><SupportLinks/></div><footer>OpenManage · Early development <span>Lightweight by design · <a href="https://github.com/NishantJh/OpenManage">GitHub repository ↗</a></span></footer></section></main>
 {healthDevice&&<HealthModal healthDevice={healthDevice} healthResult={healthResult} healthBusy={healthBusy} onClose={()=>{setHealthDevice(null);setHealthResult(null)}} onRunAgain={()=>void runHealthCheck(healthDevice)}/>}
 {enrollingDevice&&<EnrollModal enrollingDevice={enrollingDevice} enrollForm={enrollForm} setEnrollForm={setEnrollForm} enrollError={enrollError} enrollSaving={enrollSaving} enroll={enroll} closeEnrollment={closeEnrollment}/>}
 {configDevice&&<ConfigModal device={configDevice} onClose={()=>setConfigDevice(null)} onChanged={()=>{void load(true);void loadAudit()}}/>}
 {changingPassword&&<PasswordModal target={null} onClose={()=>setChangingPassword(false)} onDone={text=>{setChangingPassword(false);setNotice(text);if(role==="admin")void loadAudit()}}/>}
 {showWizard&&<AddApWizard existing={wizardDevice} onClose={()=>setShowWizard(false)} onAdvanced={()=>{setShowWizard(false);if(wizardDevice)openEnrollment(wizardDevice);else setShowAdd(true)}} onAdded={d=>{setShowWizard(false);setDevices(prev=>prev.some(x=>x.id===d.id)?prev.map(x=>x.id===d.id?d:x):[d,...prev]);void loadAudit();void runHealthCheck(d);setNotice((wizardDevice?"Set up ":"Added ")+d.name+". Key installed and connection verified.")}}/>}
 {radiusShown&&<div className="overlay"><div className="modal" style={wideModal}><div className="modal-head"><div><div className="eyebrow">WI-FI</div><h2>RADIUS secret for {radiusShown.device.name}</h2><p>Set up RADIUS on the device with the steps below.</p></div></div><RadiusSetupSteps deviceName={radiusShown.device.name} deviceAddress={radiusShown.device.address} secret={radiusShown.secret}/><div className="modal-actions"><button type="button" className="primary" onClick={()=>setRadiusShown(null)}>I have saved it</button></div></div></div>}
 {showAdd&&<AddDeviceModal form={form} setForm={setForm} saving={saving} add={add} onClose={()=>setShowAdd(false)}/>}</div>
}
