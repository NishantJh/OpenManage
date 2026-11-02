import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { Plus, RefreshCw, Search, Wifi, Activity, ShieldCheck, CircleHelp, AlertTriangle, LogOut, Router, KeyRound } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { AuditEvent, Device, HealthResponse, MonitoringCheck, MonitoringSettings, Role } from "../types";
import { navigate, pages, usePage } from "../nav";
import type { PageKey } from "../nav";
import Sidebar from "./Sidebar";
import Stat from "./Stat";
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
import WifiSection from "./WifiSection";
import Attention from "./Attention";
import FloorPlan from "./FloorPlan";
import PasswordModal from "./PasswordModal";
import DeviceSettings from "./DeviceSettings";

const headings:Record<PageKey,[string,string]>={
 overview:["Your network, at a glance.","Manage your OpenWrt infrastructure from one lightweight control plane."],
 devices:["Devices","Your managed routers and access points."],
 floorplan:["Floor plan","Where your access points and devices sit, room by room."],
 configuration:["Configuration","Network-wide settings applied to your devices."],
 monitoring:["Monitoring","Scheduled health checks and their history."],
 access:["Access & security","Users, roles and the audit trail."],
 backups:["Backups","Device backups, restore, and configuration drift detection."],
 firmware:["Firmware","Releases and packages on each device, ahead of upgrades."],
 settings:["Device settings","View and edit enrolled-device settings in a LuCI-like interface."],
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
 return <div className="shell"><Sidebar deviceCount={devices.length} username={username} role={role}/>
 <main className="main"><header className="topbar"><div className="breadcrumb">Workspace <span>/</span> <b>{pageInfo.label}</b></div><div className="top-right"><span className="env"><i/> Development</span><CircleHelp size={18}/><span className="signed-in">{username}</span><button className="logout" onClick={()=>setChangingPassword(true)} title="Change your password"><KeyRound size={15}/> Password</button><button className="logout" onClick={()=>void onLogout()} title="Sign out"><LogOut size={15}/> Sign out</button></div></header><nav className="mobile-nav" aria-label="Pages">{pages.map(x=><a key={x.key} href={x.path} className={x.key===page?"active":""} aria-current={x.key===page?"page":undefined} onClick={e=>{if(e.metaKey||e.ctrlKey||e.shiftKey||e.button!==0)return;e.preventDefault();navigate(x.path)}}>{x.label}</a>)}</nav><section className="content"><div className="heading"><div><div className="eyebrow">NETWORK OPERATIONS / {pageInfo.label.toUpperCase()}</div><h1>{headings[page][0]}</h1><p>{headings[page][1]}</p></div>{(page==="overview"||page==="devices")&&<button className="primary" onClick={()=>{setWizardDevice(null);setShowWizard(true)}}><Plus size={16}/> Add device</button>}</div>
 {notice&&<div className="notice">{notice}<button onClick={()=>setNotice("")}>Dismiss</button></div>}{error&&<div className="error"><AlertTriangle size={17}/>{error}<button onClick={()=>void load()}><RefreshCw size={15}/> Retry</button></div>}
 {page==="overview"&&<div className="stats"><Stat title="Total devices" value={loading?"—":String(devices.length).padStart(2,"0")} note="Registered in inventory" tone="violet" icon={<Router size={18}/>}/><Stat title="Online" value={loading?"—":String(online).padStart(2,"0")} note="Reporting status" tone="green" icon={<Wifi size={18}/>}/><Stat title="Offline" value={loading?"—":String(offline).padStart(2,"0")} note="Need attention" tone="orange" icon={<Activity size={18}/>}/><Stat title="Configuration drift" value={loading?"—":String(drifted).padStart(2,"0")} note={drifted?"Unreviewed configuration changes":"No unreviewed changes"} tone="blue" icon={<ShieldCheck size={18}/>}/></div>}
 {page==="devices"&&<div className="section-head"><div><h2>Device inventory</h2><p>Your managed routers and access points.</p></div><div className="tools"><div className="search"><Search size={16}/><input aria-label="Search devices" placeholder="Search devices..." value={query} onChange={e=>setQuery(e.target.value)}/></div><button className="secondary" onClick={()=>void load()}><RefreshCw size={15}/> Refresh</button></div></div>}
 {page==="monitoring"&&<div className="section-head"><div><h2>Persistent monitoring</h2><p>Server-side checks that continue when the dashboard is closed.</p></div><div className="tools">{role==="admin"?<><select aria-label="Monitoring interval" className="secondary" value={monitorInterval} onChange={e=>{monitorIntervalDirty.current=true;setMonitorInterval(Number(e.target.value))}} disabled={monitorBusy}><option value={60}>Every 1 minute</option><option value={300}>Every 5 minutes</option><option value={600}>Every 10 minutes</option><option value={900}>Every 15 minutes</option><option value={1800}>Every 30 minutes</option><option value={3600}>Every 60 minutes</option></select><button className="secondary" onClick={()=>void saveMonitoringInterval()} disabled={monitorBusy}>Save interval</button><button className={monitoring?"primary":"secondary"} onClick={()=>void toggleMonitoring()} disabled={monitorBusy}>{monitorBusy?"Saving…":monitoring?"Disable monitoring":"Enable monitoring"}</button></>:<span className="muted">Only administrators can change monitoring settings.</span>}</div></div>}
 {page==="monitoring"&&monitorMessage&&<div className="notice">{monitorMessage}<button onClick={()=>setMonitorMessage("")}>Dismiss</button></div>}
 {page==="monitoring"&&<MonitoringHistory monitorHistory={monitorHistory} onRefresh={()=>void loadMonitoring()}/>}
  {page==="devices"&&<DeviceTable devices={devices} filtered={filtered} loading={loading} query={query} role={role} healthBusy={healthBusy} onHealthCheck={d=>void runHealthCheck(d)} onEnroll={d=>{if(d.has_key){openEnrollment(d);return}setNotice("");setWizardDevice(d);setShowWizard(true)}} onRemove={d=>void remove(d)} onAdd={()=>{setWizardDevice(null);setShowWizard(true)}} onConfig={d=>{setNotice("");setConfigDevice(d)}}/>}
  {page==="settings"&&(role==="admin"?<DeviceSettings devices={devices} role={role}/>:<div className="notice">Device settings are available to administrators.</div>)}
 {page==="access"&&role==="admin"&&<UsersSection currentUsername={username} onChanged={()=>void loadAudit()}/>}
 {page==="configuration"&&role==="admin"&&<WifiSection devices={devices} onChanged={()=>void loadAudit()}/>}
 {page==="floorplan"&&<FloorPlan devices={devices} role={role as Role} onChanged={()=>void loadAudit()}/>}
 {page==="access"&&<AuditLog audit={audit} auditLoading={auditLoading} auditError={auditError} onRefresh={()=>void loadAudit()}/>}
 {page==="overview"&&<Attention devices={devices} monitoring={monitoring} history={monitorHistory} audit={audit} loading={loading}/>}
 {page==="overview"&&<div className="bottom-cards"><div className="info-card"><ShieldCheck size={20}/><div><b>Security first</b><p>SSH enrollment pins the router host key and encrypts stored credentials. Configuration changes are previewed, applied with automatic rollback, and audited.</p><span>SECURITY ROADMAP</span></div></div><div className="info-card blue"><Activity size={20}/><div><b>Persistent monitoring</b><p>{monitoring?"Server-side checks are enabled and continue independently of this browser.":"Monitoring is disabled. Enable it to begin scheduled, read-only SSH health checks."} Each cycle is bounded to five enrolled devices; check history is stored in PostgreSQL.</p><span>{monitoring?"SERVER MONITORING ON":"OPT-IN · READ-ONLY"}</span></div></div></div>}
 {page==="firmware"&&<><FirmwareRollouts devices={devices} role={role as Role} onChanged={()=>void loadAudit()}/><DeviceFirmware devices={devices} role={role as Role} onChanged={()=>void loadAudit()}/><SoftwareSources devices={devices} role={role as Role}/></>}
 {page==="backups"&&<DeviceBackups devices={devices} role={role as Role} settings={savedSettings} onChanged={()=>void loadAudit()}/>}
 {page==="backups"&&<div className="bottom-cards"><BackupSettingsCard settings={savedSettings} isAdmin={role==="admin"} onSaved={s=>{setSavedSettings(s);void loadAudit()}}/><SnapshotScheduleCard settings={savedSettings} isAdmin={role==="admin"} onSaved={s=>{setSavedSettings(s);void loadAudit()}}/></div>}
 {page==="configuration"&&role!=="admin"&&<div className="notice">Only administrators can change network configuration.</div>}
<footer>OpenManage · Early development <span>Lightweight by design · <a href="https://github.com/NishantJh/OpenManage">GitHub repository ↗</a></span></footer></section></main>
 {healthDevice&&<HealthModal healthDevice={healthDevice} healthResult={healthResult} healthBusy={healthBusy} onClose={()=>{setHealthDevice(null);setHealthResult(null)}} onRunAgain={()=>void runHealthCheck(healthDevice)}/>}
 {enrollingDevice&&<EnrollModal enrollingDevice={enrollingDevice} enrollForm={enrollForm} setEnrollForm={setEnrollForm} enrollError={enrollError} enrollSaving={enrollSaving} enroll={enroll} closeEnrollment={closeEnrollment}/>}
 {configDevice&&<ConfigModal device={configDevice} onClose={()=>setConfigDevice(null)} onChanged={()=>{void load(true);void loadAudit()}}/>}
 {changingPassword&&<PasswordModal target={null} onClose={()=>setChangingPassword(false)} onDone={text=>{setChangingPassword(false);setNotice(text);if(role==="admin")void loadAudit()}}/>}
 {showWizard&&<AddApWizard existing={wizardDevice} onClose={()=>setShowWizard(false)} onAdvanced={()=>{setShowWizard(false);if(wizardDevice)openEnrollment(wizardDevice);else setShowAdd(true)}} onAdded={d=>{setShowWizard(false);setDevices(prev=>prev.some(x=>x.id===d.id)?prev.map(x=>x.id===d.id?d:x):[d,...prev]);void loadAudit();void runHealthCheck(d);setNotice((wizardDevice?"Set up ":"Added ")+d.name+". Key installed and connection verified.")}}/>}
 {radiusShown&&<div className="overlay"><div className="modal" style={wideModal}><div className="modal-head"><div><div className="eyebrow">WI-FI</div><h2>RADIUS secret for {radiusShown.device.name}</h2><p>Set up RADIUS on the device with the steps below.</p></div></div><RadiusSetupSteps deviceName={radiusShown.device.name} deviceAddress={radiusShown.device.address} secret={radiusShown.secret}/><div className="modal-actions"><button type="button" className="primary" onClick={()=>setRadiusShown(null)}>I have saved it</button></div></div></div>}
 {showAdd&&<AddDeviceModal form={form} setForm={setForm} saving={saving} add={add} onClose={()=>setShowAdd(false)}/>}</div>
}
