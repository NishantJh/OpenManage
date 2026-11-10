import { useEffect, useState } from "react";
import { Antenna, ArrowLeft, ChevronDown, ChevronRight, CircleCheck, DatabaseBackup, Download, Eye, GitCompareArrows, KeyRound, LayoutDashboard, Package, Router, SlidersHorizontal, Stethoscope, Trash2, Users, Wifi } from "lucide-react";
import type { ReactNode } from "react";
import { apiJSON } from "../api";
import { deviceTabPath, navigate } from "../nav";
import type { DeviceTab } from "../nav";
import type { Device, MonitoringCheck, MonitoringSettings, Role, WifiClient } from "../types";
import ActivityWindow from "./ActivityWindow";
import DeviceBackups from "./DeviceBackups";
import DeviceFirmware from "./DeviceFirmware";
import DeviceSettings from "./DeviceSettings";
import MaintenanceCard from "./MaintenanceCard";
import DeviceWiringCard from "./DeviceWiringCard";
import DevicePortsCard from "./DevicePortsCard";
import WifiPackageUpgrade from "./WifiPackageUpgrade";
import { BarStrip, Button, Card, DataTable, EmptyState, KpiTile, StatusPill, timeAgo, wifiLabel } from "./ui";

const tabs:{key:DeviceTab;label:string;icon:ReactNode}[]=[
 {key:"overview",label:"Overview",icon:<LayoutDashboard size={16}/>},
 {key:"settings",label:"Settings",icon:<SlidersHorizontal size={16}/>},
 {key:"backups",label:"Backups",icon:<DatabaseBackup size={16}/>},
 {key:"updates",label:"Firmware",icon:<Download size={16}/>},
];
const statusText:Record<Device["status"],string>={online:"Online",offline:"Offline",degraded:"Degraded",unknown:"Not checked yet"};
const statusTone:Record<Device["status"],"ok"|"bad"|"warn"|"mute">={online:"ok",offline:"bad",degraded:"warn",unknown:"mute"};
function go(path:string){return (e:React.MouseEvent)=>{if(e.metaKey||e.ctrlKey||e.shiftKey||e.button!==0)return;e.preventDefault();navigate(path)}}

type Props={device:Device|undefined;loading:boolean;tab:DeviceTab;role:Role;devices:Device[];savedSettings:MonitoringSettings|null;healthBusy:boolean;onHealthCheck:(d:Device)=>void;onEnroll:(d:Device)=>void;onRemove:(d:Device)=>void;onReviewChanges:(d:Device)=>void;onSetWifiAbsent:(d:Device,absent:boolean)=>void;onChanged:()=>void};

export default function DevicePage({device,loading,tab,role,devices,savedSettings,healthBusy,onHealthCheck,onEnroll,onRemove,onReviewChanges,onSetWifiAbsent,onChanged}:Props){
 const [clients,setClients]=useState<WifiClient[]>([]);
 const [checks,setChecks]=useState<MonitoringCheck[]>([]);
 const [portsRefresh,setPortsRefresh]=useState(0);
 const [confirmRemove,setConfirmRemove]=useState(false);
 useEffect(()=>{
  if(!device)return;
  let live=true;
  void (async()=>{
   try{const list=await apiJSON<WifiClient[]>("/api/wifi-clients","GET",undefined,"Could not load clients");if(live)setClients(list.filter(c=>c.device_id===device.id&&c.connected))}catch{/* the page works without live clients */}
   try{const history=await apiJSON<MonitoringCheck[]>("/api/monitoring/history?limit=50","GET",undefined,"Could not load checks");if(live)setChecks(history.filter(c=>c.device_id===device.id))}catch{/* checks are optional */}
  })();
  return()=>{live=false};
 },[device?.id]);
 const back=<a className="device-back" href="/devices" onClick={go("/devices")}><ArrowLeft size={16}/> All devices</a>;
 if(!device)return <div className="device-page">{back}<div className="home-empty"><h2>{loading?"Loading device.":"This device is not in your inventory"}</h2>{!loading&&<p>It may have been removed. Go back to the device list to pick another one.</p>}</div></div>;
 const single=[device];
 const canWrite=role==="admin"||role==="operator";
 const recent=checks.slice(0,24).reverse();
 return <div className="device-page">
  {back}
  <div className="ui-device-header">
   <span className={"ui-tile ui-tile-lg "+(device.role==="router"?"ui-tile-blue":"ui-tile-violet")}>{device.role==="router"?<Router size={26}/>:<Antenna size={26}/>}</span>
   <div className="ui-device-title">
    <div className="ui-device-name"><h1>{device.name}</h1><StatusPill tone={statusTone[device.status]}>{statusText[device.status]}</StatusPill>{device.config_drift&&<StatusPill tone="warn">Changed</StatusPill>}<StatusPill tone={device.role==="router"?"info":"mute"} dot={false}>{device.role==="router"?"Main router":"Access point"}</StatusPill></div>
    <p>{[device.model,device.address,device.firmware].filter(Boolean).join(" · ")} · Last seen {device.has_key?timeAgo(device.last_seen_at):"never"}</p>
   </div>
   <div className="ui-page-actions">
    {device.has_key?<Button icon={<Stethoscope size={16}/>} disabled={healthBusy} onClick={()=>onHealthCheck(device)}>Run check</Button>:<Button variant="primary" icon={<KeyRound size={16}/>} disabled={!device.enrollable||!canWrite} onClick={()=>onEnroll(device)}>Connect device</Button>}
    {device.has_key&&<Button icon={<DatabaseBackup size={16}/>} onClick={()=>navigate(deviceTabPath(device.id,"backups"))}>Back up now</Button>}
    {role==="admin"&&<Button variant="danger" icon={<Trash2 size={16}/>} onClick={()=>setConfirmRemove(true)}>Remove</Button>}
   </div>
  </div>

  {confirmRemove&&<div className="danger-confirm" role="alertdialog" aria-label="Confirm device removal">
   <div><b>Remove {device.name}?</b><p>This deletes the device, its stored credentials, configuration backups and snapshots. It does not change the router itself. This cannot be undone.</p></div>
   <div className="tools"><Button variant="danger" icon={<Trash2 size={16}/>} onClick={()=>{setConfirmRemove(false);onRemove(device)}}>Remove permanently</Button><Button variant="ghost" onClick={()=>setConfirmRemove(false)}>Cancel</Button></div>
  </div>}

  <div role="navigation" className="section-tabs" aria-label="Device pages">{tabs.map(t=><a key={t.key} href={deviceTabPath(device.id,t.key)} className={t.key===tab?"active":""} aria-current={t.key===tab?"page":undefined} onClick={go(deviceTabPath(device.id,t.key))}>{t.icon} {t.label}</a>)}</div>

  {tab==="overview"&&<div className="ui-device-overview">
   {device.config_drift&&<Card icon={<GitCompareArrows size={17}/>} tone="amber" title="Changed outside OpenManage" subtitle="Its settings differ from the last saved snapshot." action={<Button size="sm" variant="primary" icon={<Eye size={14}/>} onClick={()=>onReviewChanges(device)}>Review changes</Button>}>
    <p className="muted">Review the diff before the next change, or restore a known backup.</p>
   </Card>}
   <div className="ui-home-kpis">
    <KpiTile compact label="Clients" value={clients.length} icon={<Users size={16}/>} tone="green" footer={<span>{clients.length?"Connected now":"No connected clients"}</span>}/>
    <KpiTile compact label="Status" value={statusText[device.status]} icon={<CircleCheck size={16}/>} tone={statusTone[device.status]==="ok"?"green":statusTone[device.status]==="bad"?"red":"amber"} footer={<span>{device.has_key?"SSH key installed":"Not connected yet"}</span>}/>
    <KpiTile compact label="Role" value={device.role==="router"?"Router":"Access point"} icon={device.role==="router"?<Router size={16}/>:<Wifi size={16}/>} tone={device.role==="router"?"blue":"violet"} footer={<span>{device.dhcp_host?"DHCP host":"Not the DHCP host"}</span>}/>
    <KpiTile compact label="Last check" value={checks[0]?timeAgo(checks[0].finished_at):"Never"} icon={<Stethoscope size={16}/>} tone="cyan" footer={<span>{checks[0]?checks[0].status:"Run the first check"}</span>}/>
   </div>

   <div className="ui-home-split">
    <Card icon={<Users size={16}/>} tone="green" title="Connected clients" subtitle={clients.length?"Live from the last poll":"Client tracking may be off"} action={<Button size="sm" variant="ghost" onClick={()=>navigate("/configuration")}>Open Wi-Fi</Button>}>
     <DataTable rows={clients} rowKey={c=>c.id} empty={<EmptyState icon={<Users size={20}/>} tone="green" title={device.wifi_absent?"This device has no Wi-Fi radios.":"No connected clients in the last poll."}/>} columns={[
      {key:"client",label:"Client",render:c=><div><b>{c.name||c.label||"Unnamed device"}</b><small className="muted mono">{c.mac_hint}</small></div>},
      {key:"interface",label:"Interface",render:c=>c.interface_label?<div><b>{wifiLabel(c.interface_label)}</b><small className="muted mono">{c.interface||"-"}</small></div>:<span className="mono">{c.interface||"-"}</span>},
      {key:"signal",label:"Signal",render:c=>c.signal_dbm===null?"-":<span className="ui-signal"><BarStrip values={[Math.max(0,Math.min(100,100-(Math.abs(c.signal_dbm)-30)*2))]} tone="green"/><span>{c.signal_dbm} dBm</span></span>},
      {key:"seen",label:"Last seen",render:c=>timeAgo(c.last_seen)},
     ]}/>
    </Card>
    <Card icon={<Router size={16}/>} tone="indigo" title="Details">
     <dl className="ui-facts">
      <div><dt>Address</dt><dd className="mono">{device.address}</dd></div>
      <div><dt>Model</dt><dd>{device.model||"Not set"}</dd></div>
      <div><dt>Software</dt><dd>{device.firmware||"Not set"}</dd></div>
      <div><dt>Last seen</dt><dd>{device.has_key?timeAgo(device.last_seen_at):"Never"}</dd></div>
      <div><dt>Connection</dt><dd>{device.has_key?"SSH key":"Not connected"}</dd></div>
     </dl>
    </Card>
   </div>

   <div className="ui-home-split">
    <Card icon={<Stethoscope size={16}/>} tone="teal" title="Checks, last 24" subtitle={checks.length?checks.filter(c=>c.status==="online").length+" of "+checks.length+" passed":"No checks recorded yet"}>
     {recent.length?<><BarStrip values={recent.map(c=>c.status==="online"?1:c.status==="degraded"?0.55:0.15)} tone="teal"/><div className="ui-home-legend"><StatusPill tone="ok">Passed</StatusPill><StatusPill tone="warn">Warning</StatusPill><StatusPill tone="bad">Failed</StatusPill></div></>:<EmptyState icon={<Stethoscope size={20}/>} tone="teal" title="Run a check to start this device's history." action={<Button onClick={()=>onHealthCheck(device)}>Run check</Button>}/>}
    </Card>
    {role==="admin"&&<Card icon={<Wifi size={16}/>} tone="violet" title="Wi-Fi radios" subtitle={device.wifi_absent?"Wi-Fi checks skip this device":"Acknowledge a device without Wi-Fi once"}>
     <p className="muted">If this device has no Wi-Fi radios, hide its Wi-Fi warnings. You can turn them back on at any time.</p>
     <Button size="sm" onClick={()=>onSetWifiAbsent(device,!device.wifi_absent)}>{device.wifi_absent?"Show Wi-Fi warnings":"This device has no Wi-Fi"}</Button>
    </Card>}
   </div>

   {canWrite&&<MaintenanceCard device={device}/>}
   {(role==="admin"||role==="operator")&&<DevicePortsCard device={device} role={role} refreshKey={portsRefresh}/>}
   {role==="admin"&&<DeviceWiringCard device={device} onSaved={()=>setPortsRefresh(n=>n+1)}/>}
   {device.has_key?<div className="ui-device-links">
    {tabs.filter(t=>t.key!=="overview").map(t=><a key={t.key} className="ui-device-link" href={deviceTabPath(device.id,t.key)} onClick={go(deviceTabPath(device.id,t.key))}><span className="ui-tile ui-tile-blue">{t.icon}</span><div><b>{t.label}</b><small>{t.key==="settings"?"View and change this device's settings.":t.key==="backups"?"Back up and restore its configuration.":"See its software and plan an update."}</small></div><ChevronRight size={16}/></a>)}
   </div>:<Card icon={<CircleCheck size={16}/>} tone="green" title="Connect this device to manage it" subtitle="Once connected you can see its settings, back it up and update it."><Button variant="primary" icon={<KeyRound size={16}/>} onClick={()=>onEnroll(device)}>Connect device</Button></Card>}
  </div>}

  {tab==="settings"&&(role==="admin"?<DeviceSettings devices={devices} role={role}/>:<div className="notice">Device settings are available to administrators.</div>)}
  {tab==="backups"&&<DeviceBackups devices={single} role={role} settings={savedSettings} onChanged={onChanged}/>}
  {tab==="updates"&&<><DeviceFirmware view="update" devices={single} role={role} onChanged={onChanged}/>{role==="admin"&&device.has_key&&device.role!=="router"&&<WifiPackageUpgrade device={device} onChanged={onChanged}/>}<details className="table-card plan-details"><summary className="table-meta"><span className="plan-details-title"><Package size={15}/> Advanced: installed software</span><span className="plan-details-hint"><span className="plan-details-copy">Packages, feeds and the desired package set</span><ChevronDown size={16} className="plan-details-chevron"/></span></summary><DeviceFirmware view="advanced" devices={single} role={role} onChanged={onChanged}/></details></>}
  <ActivityWindow device={device}/>
 </div>;
}
