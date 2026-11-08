import type { ReactNode } from "react";
import { Antenna, Router, Wifi, WifiOff, GitCompareArrows, TriangleAlert, CircleCheck, ChevronRight, Plus, Eye, Stethoscope, History, Activity } from "lucide-react";
import { navigate } from "../nav";
import type { AuditEvent, Device, MonitoringCheck } from "../types";

function ago(iso:string){const s=Math.max(0,(Date.now()-new Date(iso).getTime())/1000);return s<60?"just now":s<3600?Math.floor(s/60)+" min ago":s<86400?Math.floor(s/3600)+" h ago":Math.floor(s/86400)+" d ago"}
const statusText:Record<Device["status"],string>={online:"Online",offline:"Offline",degraded:"Degraded",unknown:"Not checked yet"};
const statusTone:Record<Device["status"],string>={online:"ok",offline:"bad",degraded:"warn",unknown:"muted"};

function Tile({tone,children}:{tone:string;children:ReactNode}){return <span className={"tile tile-"+tone}>{children}</span>}
function Count({tone,icon,value,label}:{tone:string;icon:ReactNode;value:number|string;label:string}){return <div className="home-count"><Tile tone={tone}>{icon}</Tile><div><strong>{value}</strong><span>{label}</span></div></div>}
function go(path:string){return (e:React.MouseEvent)=>{e.preventDefault();navigate(path)}}
function Action({to,icon,children,primary}:{to:string;icon:ReactNode;children:ReactNode;primary?:boolean}){return <a href={to} className={primary?"primary":"secondary"} onClick={go(to)}>{icon}{children}</a>}

type Issue={id:string;tone:string;icon:ReactNode;title:string;detail:string;action:ReactNode};

export default function Home({devices,monitoring,history,audit,loading,loadError,onAdd,onReviewChanges}:{devices:Device[];monitoring:boolean;history:MonitoringCheck[];audit:AuditEvent[];loading:boolean;loadError?:string;onAdd:()=>void;onReviewChanges:(d:Device)=>void}){
 const online=devices.filter(d=>d.status==="online").length;
 const offline=devices.filter(d=>d.status==="offline").length;
 const changed=devices.filter(d=>d.config_drift).length;
 const issues:Issue[]=devices.flatMap(d=>{
  const out:Issue[]=[];
  if(d.status==="offline")out.push({id:d.id+"o",tone:"bad",icon:<WifiOff size={20}/>,title:d.name+" is offline",detail:d.last_seen_at?"Last seen "+ago(d.last_seen_at):"It has not been reached yet",action:<Action to="/devices" icon={<Stethoscope size={16}/>}>Check device</Action>});
  else if(d.status==="degraded")out.push({id:d.id+"g",tone:"warn",icon:<TriangleAlert size={20}/>,title:d.name+" is responding slowly or partly",detail:"Run a check to see which test failed",action:<Action to="/devices" icon={<Stethoscope size={16}/>}>Check device</Action>});
  if(d.config_drift)out.push({id:d.id+"d",tone:"warn",icon:<GitCompareArrows size={20}/>,title:d.name+" changed outside OpenManage",detail:"Its settings differ from the last saved snapshot",action:<button className="primary" onClick={()=>onReviewChanges(d)}><Eye size={16}/> Review changes</button>});
  return out});
 const last=history[0];
 if(!loading&&devices.length===0)return <div className="home-empty"><Tile tone="acc"><Router size={26}/></Tile><h2>Add your first device</h2><p>OpenManage watches your OpenWrt routers and access points, keeps backups, and shows what needs your attention. Adding a device takes one step.</p><button className="primary" onClick={onAdd}><Plus size={16}/> Add device</button></div>;
 return <div className="home">
  <div className="home-counts">
   <Count tone="acc" icon={<Router size={20}/>} value={loading||loadError?"—":devices.length} label={devices.length===1?"device":"devices"}/>
   <Count tone="ok" icon={<Wifi size={20}/>} value={loading||loadError?"—":online} label="online"/>
   <Count tone="bad" icon={<WifiOff size={20}/>} value={loading||loadError?"—":offline} label="offline"/>
   <Count tone="warn" icon={<GitCompareArrows size={20}/>} value={loading||loadError?"—":changed} label="unreviewed changes"/>
  </div>
  <section className="home-card" aria-label="Needs you">
   <h3><TriangleAlert size={18}/> Needs you</h3>
   {loading?<p className="home-muted">Loading…</p>:loadError?<div className="error"><TriangleAlert size={16}/> {loadError}</div>:issues.length===0?<div className="home-row"><Tile tone="ok"><CircleCheck size={20}/></Tile><div className="home-grow"><b>All clear</b><span>Every device is reachable and nothing changed outside OpenManage.</span></div></div>
   :issues.slice(0,6).map(i=><div className="home-row" key={i.id}><Tile tone={i.tone}>{i.icon}</Tile><div className="home-grow"><b>{i.title}</b><span>{i.detail}</span></div>{i.action}</div>)}
   {issues.length>6&&<p className="home-muted">and {issues.length-6} more</p>}
  </section>
  <section className="home-card" aria-label="Your devices">
   <h3><Router size={18}/> Your devices</h3>
   {devices.map(d=><a key={d.id} href="/devices" className="home-row home-link" onClick={go("/devices")}><Tile tone={statusTone[d.status]}>{d.role==="router"?<Router size={20}/>:<Antenna size={20}/>}</Tile><div className="home-grow"><b>{d.name}</b> <span className="pill">{d.role==="router"?"Router":"Access point"}</span><span>{[d.model,d.firmware].filter(Boolean).join(" · ")||d.address}</span></div><span className={"home-status "+statusTone[d.status]}>{statusText[d.status]}</span><ChevronRight size={18}/></a>)}
  </section>
  <div className="home-pair">
   <section className="home-card" aria-label="Checks">
    <h3><Activity size={18}/> Checks</h3>
    <p className="home-muted">{monitoring?"Automatic checks are on.":"Automatic checks are off."} {last?<>Last check: <b>{last.device_name}</b> was {last.status} {ago(last.finished_at)}.</>:"No checks recorded yet."}</p>
    <Action to="/monitoring" icon={<Activity size={16}/>}>{monitoring?"See history":"Set up checks"}</Action>
   </section>
   <section className="home-card" aria-label="Recent activity">
    <h3><History size={18}/> Recent activity</h3>
    {audit.length===0?<p className="home-muted">Nothing to show yet.</p>:<ul>{audit.slice(0,4).map(e=><li key={e.id}><code>{e.action}</code> by {e.username} · {ago(e.created_at)}</li>)}</ul>}
    <Action to="/activity" icon={<History size={16}/>}>Full history</Action>
   </section>
  </div>
 </div>;
}
