import { Antenna, Router, ArrowLeft, LayoutDashboard, SlidersHorizontal, DatabaseBackup, Download, Stethoscope, KeyRound, Trash2, GitCompareArrows, CircleCheck, ChevronRight, ChevronDown, Package, Eye, Wifi } from "lucide-react";
import type { ReactNode } from "react";
import { deviceTabPath, navigate } from "../nav";
import type { DeviceTab } from "../nav";
import type { Device, MonitoringSettings, Role } from "../types";
import ActivityWindow from "./ActivityWindow";
import DeviceBackups from "./DeviceBackups";
import DeviceFirmware from "./DeviceFirmware";
import DeviceSettings from "./DeviceSettings";
import MaintenanceCard from "./MaintenanceCard";
import WifiPackageUpgrade from "./WifiPackageUpgrade";

const tabs:{key:DeviceTab;label:string;icon:ReactNode}[]=[
 {key:"overview",label:"Overview",icon:<LayoutDashboard size={16}/>},
 {key:"settings",label:"Settings",icon:<SlidersHorizontal size={16}/>},
 {key:"backups",label:"Backups",icon:<DatabaseBackup size={16}/>},
 {key:"updates",label:"Firmware",icon:<Download size={16}/>},
];
const statusText:Record<Device["status"],string>={online:"Online",offline:"Offline",degraded:"Degraded",unknown:"Not checked yet"};
const statusTone:Record<Device["status"],string>={online:"ok",offline:"bad",degraded:"warn",unknown:"muted"};
function go(path:string){return (e:React.MouseEvent)=>{if(e.metaKey||e.ctrlKey||e.shiftKey||e.button!==0)return;e.preventDefault();navigate(path)}}
function when(iso:string){const t=new Date(iso).getTime();return Number.isFinite(t)&&t>0?new Date(t).toLocaleString():"Never"}

type Props={device:Device|undefined;loading:boolean;tab:DeviceTab;role:Role;devices:Device[];savedSettings:MonitoringSettings|null;healthBusy:boolean;onHealthCheck:(d:Device)=>void;onEnroll:(d:Device)=>void;onRemove:(d:Device)=>void;onReviewChanges:(d:Device)=>void;onSetWifiAbsent:(d:Device,absent:boolean)=>void;onChanged:()=>void};

export default function DevicePage({device,loading,tab,role,savedSettings,healthBusy,onHealthCheck,onEnroll,onRemove,onReviewChanges,onSetWifiAbsent,onChanged}:Props){
 const back=<a className="device-back" href="/devices" onClick={go("/devices")}><ArrowLeft size={16}/> All devices</a>;
 if(!device)return <div className="device-page">{back}<div className="home-empty"><h2>{loading?"Loading device…":"This device is not in your inventory"}</h2>{!loading&&<p>It may have been removed. Go back to the device list to pick another one.</p>}</div></div>;
 const single=[device];
 const canWrite=role==="admin"||role==="operator";
 return <div className="device-page">
  {back}
  <div className="device-head">
   <span className={"tile tile-"+statusTone[device.status]}>{device.role==="router"?<Router size={22}/>:<Antenna size={22}/>}</span>
   <div className="home-grow"><h1>{device.name} <span className="pill">{device.role==="router"?"Router":"Access point"}</span></h1><p>{[device.model,device.firmware,device.address].filter(Boolean).join(" · ")} · <span className={"home-status "+statusTone[device.status]}>{statusText[device.status]}</span></p></div>
   <div className="device-actions">
    {device.has_key?<button className="secondary" disabled={healthBusy} onClick={()=>onHealthCheck(device)}><Stethoscope size={16}/> Check device</button>:<button className="primary" disabled={!device.enrollable||!canWrite} onClick={()=>onEnroll(device)}><KeyRound size={16}/> Connect device</button>}
    {role==="admin"&&<button className="secondary" onClick={()=>onRemove(device)}><Trash2 size={16}/> Remove</button>}
   </div>
  </div>
  <div role="navigation" className="section-tabs" aria-label="Device pages">{tabs.map(t=><a key={t.key} href={deviceTabPath(device.id,t.key)} className={t.key===tab?"active":""} aria-current={t.key===tab?"page":undefined} onClick={go(deviceTabPath(device.id,t.key))}>{t.icon} {t.label}</a>)}</div>
  {tab==="overview"&&<div className="home">
   {device.config_drift&&<section className="home-card"><div className="home-row"><span className="tile tile-warn"><GitCompareArrows size={20}/></span><div className="home-grow"><b>Changed outside OpenManage</b><span>Its settings differ from the last saved snapshot.</span></div><button className="primary" onClick={()=>onReviewChanges(device)}><Eye size={16}/> Review changes</button></div></section>}
   {role==="admin"&&<section className="home-card"><div className="home-row"><span className="tile tile-acc"><Wifi size={20}/></span><div className="home-grow"><b>Wi-Fi radios</b><span>{device.wifi_absent?"No Wi-Fi radios: the Wi-Fi checks and poll warnings skip this device.":"If this device has no Wi-Fi radios, acknowledge it once and stop the Wi-Fi warnings."}</span></div><button className="secondary" onClick={()=>onSetWifiAbsent(device,!device.wifi_absent)}>{device.wifi_absent?"Show Wi-Fi warnings":"This device has no Wi-Fi"}</button></div></section>}
   <section className="home-card"><h3><Router size={18}/> Details</h3><dl className="device-facts"><div><dt>Address</dt><dd>{device.address}</dd></div><div><dt>Model</dt><dd>{device.model||"Not set"}</dd></div><div><dt>Software</dt><dd>{device.firmware||"Not set"}</dd></div><div><dt>Last seen</dt><dd>{device.has_key?when(device.last_seen_at):"Never"}</dd></div><div><dt>Connection</dt><dd>{device.has_key?"Connected by SSH key":"Not connected yet"}</dd></div></dl></section>
   {canWrite&&<MaintenanceCard device={device}/>}
   {device.has_key?<div className="home-pair device-links">
    {tabs.filter(t=>t.key!=="overview").map(t=><a key={t.key} className="home-card device-link-card" href={deviceTabPath(device.id,t.key)} onClick={go(deviceTabPath(device.id,t.key))}><span className="tile tile-acc">{t.icon}</span><div className="home-grow"><b>{t.label}</b><span>{t.key==="settings"?"View and change this device's settings.":t.key==="backups"?"Back up and restore its configuration.":"See its software and plan an update."}</span></div><ChevronRight size={18}/></a>)}
   </div>:<section className="home-card"><div className="home-row"><span className="tile tile-ok"><CircleCheck size={20}/></span><div className="home-grow"><b>Connect this device to manage it</b><span>Once connected you can see its settings, back it up and update it.</span></div></div></section>}
  </div>}
  {tab==="settings"&&(role==="admin"?<DeviceSettings devices={single} role={role}/>:<div className="notice">Device settings are available to administrators.</div>)}
  {tab==="backups"&&<DeviceBackups devices={single} role={role} settings={savedSettings} onChanged={onChanged}/>}
  {tab==="updates"&&<><DeviceFirmware view="update" devices={single} role={role} onChanged={onChanged}/>{role==="admin"&&device.has_key&&device.role!=="router"&&<WifiPackageUpgrade device={device} onChanged={onChanged}/>}<details className="table-card plan-details"><summary className="table-meta"><span className="plan-details-title"><Package size={15}/> Advanced: installed software</span><span className="plan-details-hint"><span className="plan-details-copy">Packages, feeds and the desired package set</span><ChevronDown size={16} className="plan-details-chevron"/></span></summary><DeviceFirmware view="advanced" devices={single} role={role} onChanged={onChanged}/></details></>}
  <ActivityWindow device={device}/>
 </div>;
}
