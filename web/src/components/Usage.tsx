import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import type { ClientUsage, ClientUsageView, MonitoringSettings, Role, UsageInterface, UsageView } from "../types";

const ranges=[{hours:24,label:"24 hours"},{hours:168,label:"7 days"},{hours:720,label:"30 days"}];
const kindLabel:Record<string,string>={wan:"Internet (WAN)",wifi:"Wi-Fi",bridge:"Network bridge",port:"Port"};

type SortDir="asc"|"desc";
type SortState<K extends string>={key:K;dir:SortDir};
type PortKey="device"|"port"|"type"|"connected"|"down"|"up"|"total";
type ClientKey="name"|"ip"|"id"|"down"|"up"|"total";

// A header that sorts its column. The first click sorts descending for numbers (biggest
// first) and ascending for text; clicking the active column flips the direction.
function SortTh<K extends string>({label,k,sort,onSort,numeric}:{label:string;k:K;sort:SortState<K>;onSort:(k:K,numeric:boolean)=>void;numeric:boolean}){
 const active=sort.key===k,dir=sort.dir;
 return <th scope="col" aria-sort={active?(dir==="asc"?"ascending":"descending"):"none"}>
  <button type="button" className={"th-sort"+(active?" on":"")} onClick={()=>onSort(k,numeric)} title={"Sort by "+label.toLowerCase()}>
   {label}<span aria-hidden="true">{active?(dir==="asc"?"▲":"▼"):"↕"}</span>
  </button>
 </th>;
}

function nextSort<K extends string>(s:SortState<K>,k:K,numeric:boolean):SortState<K>{
 return s.key===k?{key:k,dir:s.dir==="asc"?"desc":"asc"}:{key:k,dir:numeric?"desc":"asc"};
}

function compareValues(a:string|number,b:string|number){
 if(typeof a==="number"&&typeof b==="number")return a-b;
 return String(a).localeCompare(String(b),undefined,{numeric:true,sensitivity:"base"});
}

function sortRows<T,K extends string>(rows:T[],sort:SortState<K>,value:(row:T,k:K)=>string|number,tie:(row:T)=>string){
 const dir=sort.dir==="asc"?1:-1;
 return [...rows].sort((a,b)=>compareValues(value(a,sort.key),value(b,sort.key))*dir||tie(a).localeCompare(tie(b),undefined,{numeric:true,sensitivity:"base"}));
}

function portValue(i:UsageInterface,k:PortKey):string|number{
 switch(k){
  case "device":return i.device_name;
  case "port":return i.name;
  case "type":return kindLabel[i.kind]??i.kind;
  case "connected":return i.clients?.length??0;
  case "down":return i.rx_bytes;
  case "up":return i.tx_bytes;
  case "total":return i.rx_bytes+i.tx_bytes;
 }
 return "";
}

function clientValue(c:ClientUsage,k:ClientKey):string|number{
 switch(k){
  case "name":return c.name||"Unnamed device";
  case "ip":return c.ip??"";
  case "id":return c.mac_hint;
  case "down":return c.down_bytes;
  case "up":return c.up_bytes;
  case "total":return c.down_bytes+c.up_bytes;
 }
 return "";
}

export function bytesText(n:number){
 if(n<1000)return n+" B";
 const u=["KB","MB","GB","TB"];let v=n/1000,i=0;
 while(v>=1000&&i<u.length-1){v/=1000;i++}
 return v.toFixed(v<10?2:v<100?1:0)+" "+u[i];
}

// Download/upload of all Internet (WAN) ports together. A day's range shows hourly
// buckets; 7 and 30 days show daily buckets, so the bars keep a readable width and
// cover the whole chart. Missing hours count as zero.
export function wanHours(list:UsageInterface[],hours:number,now=Date.now()){
 const byHour=new Map<number,{rx:number;tx:number}>();
 for(const i of list)if(i.kind==="wan")for(const p of i.series){const t=Date.parse(p.hour),e=byHour.get(t)??{rx:0,tx:0};e.rx+=p.rx_bytes;e.tx+=p.tx_bytes;byHour.set(t,e)}
 const step=hours<=24?1:24;
 const count=Math.ceil(hours/step);
 const end=Math.floor(now/3600000)*3600000;
 const start=end-(hours-1)*3600000;
 const out:{t:number;rx:number;tx:number}[]=[];
 for(let i=0;i<count;i++){
  const from=start+i*step*3600000,to=from+step*3600000;
  let rx=0,tx=0;
  for(const [t,v] of byHour)if(t>=from&&t<to){rx+=v.rx;tx+=v.tx}
  out.push({t:from,rx,tx});
 }
 return out;
}

// Devices last seen behind a wired port: names first, then the count of the rest.
export function portClients(i:UsageInterface){
 const c=i.clients??[];
 if(c.length===0)return "";
 const shown=c.slice(0,3).map(x=>(x.name||x.mac_hint)+(x.ip?" ("+x.ip+")":"")).join(", ");
 return c.length>3?shown+" +"+(c.length-3)+" more":shown;
}

function Chart({data,unit}:{data:{t:number;rx:number;tx:number}[];unit:"hour"|"day"}){
 const max=Math.max(1,...data.map(d=>d.rx+d.tx)),w=720,h=140,bw=w/data.length;
 return <svg className="usage-chart" viewBox={`0 0 ${w} ${h}`} role="img" aria-label={"Internet traffic per "+unit} preserveAspectRatio="none" style={{width:"100%",height:140}}>
  {data.map((d,i)=>{const hd=(d.rx/max)*(h-4),hu=(d.tx/max)*(h-4);return <g key={d.t}><title>{(unit==="day"?new Date(d.t).toLocaleDateString():new Date(d.t).toLocaleString())}: down {bytesText(d.rx)}, up {bytesText(d.tx)}</title>
   <rect x={i*bw+.5} y={h-hd} width={Math.max(bw-1,1)} height={hd} fill="var(--primary)"/>
   <rect x={i*bw+.5} y={h-hd-hu} width={Math.max(bw-1,1)} height={hu} fill="var(--violet)"/></g>})}
 </svg>;
}

// Opt-in traffic totals from the devices' interface counters and per-client Wi-Fi byte counters. View only.
export default function Usage({role}:{role:Role}){
 const [hours,setHours]=useState(24),[usage,setUsage]=useState<UsageView|null>(null),[clients,setClients]=useState<ClientUsageView|null>(null);
 const [error,setError]=useState(""),[notice,setNotice]=useState(""),[loading,setLoading]=useState(true),[busy,setBusy]=useState(false);
 const [portSort,setPortSort]=useState<SortState<PortKey>>({key:"total",dir:"desc"});
 const [clientSort,setClientSort]=useState<SortState<ClientKey>>({key:"total",dir:"desc"});
 const isAdmin=role==="admin",canView=role==="admin"||role==="operator";
 async function load(h=hours){
  if(!canView){setLoading(false);return}
  setLoading(true);setError("");
  try{
   const [u,c]=await Promise.all([apiJSON<UsageView>("/api/usage?hours="+h,"GET",undefined,"Could not load usage"),apiJSON<ClientUsageView>("/api/usage/clients?hours="+h,"GET",undefined,"Could not load client usage")]);
   setUsage(u);setClients(c);
  }catch(e){setError(e instanceof Error?e.message:"Could not load usage")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load(hours)},[hours,canView]);
 async function setTracking(on:boolean){
  setBusy(true);setError("");setNotice("");
  try{
   const cur=await apiJSON<MonitoringSettings>("/api/monitoring/settings","GET",undefined,"Could not read settings");
   await apiJSON<MonitoringSettings>("/api/monitoring/settings","PUT",{enabled:cur.enabled,interval_seconds:cur.interval_seconds,usage_tracking_enabled:on},"Could not save the usage setting");
   setNotice(on?"Usage tracking is on. Numbers appear after the next few readings (every 5 minutes).":"Usage tracking is off. Data already collected stays until it expires after 30 days or you delete it.");
   await load();
  }catch(e){setError(e instanceof Error?e.message:"Could not save the usage setting")}
  finally{setBusy(false)}
 }
 async function clearAll(){
  if(!window.confirm("Delete all stored usage data? This cannot be undone."))return;
  setBusy(true);setError("");setNotice("");
  try{await apiJSON("/api/usage","DELETE",undefined,"Could not delete usage data");setNotice("Usage data deleted.");await load()}
  catch(e){setError(e instanceof Error?e.message:"Could not delete usage data")}
  finally{setBusy(false)}
 }
 if(!canView)return <div className="usage"><div className="notice">Only administrators and operators can see traffic usage.</div></div>;
 const list=usage?.interfaces??[],enabled=Boolean(usage?.enabled);
 const wan=wanHours(list,hours),wanRx=wan.reduce((s,d)=>s+d.rx,0),wanTx=wan.reduce((s,d)=>s+d.tx,0);
 const hasWan=list.some(i=>i.kind==="wan"),hasData=list.length>0;
 const portRows=sortRows(list,portSort,portValue,i=>i.device_name+"\u0000"+i.name);
 const clientRows=sortRows(clients?.clients??[],clientSort,clientValue,c=>(c.name||"")+"\u0000"+c.mac_hint);
 const portSortBy=(k:PortKey,n:boolean)=>setPortSort(s=>nextSort(s,k,n));
 const clientSortBy=(k:ClientKey,n:boolean)=>setClientSort(s=>nextSort(s,k,n));
 return <div className="usage">
  {error&&<div className="error">{error}</div>}
  {notice&&<div className="notice">{notice}</div>}
  <div className="section-head"><div><h2>Tracking</h2><p>{enabled?"On. Each device is read every 5 minutes (counters only, nothing is changed) and hourly totals are kept for 30 days.":"Off. Turn it on to count bytes per port and per Wi-Fi device. Nothing is collected until then."}</p></div>
   <div className="tools">{isAdmin&&<button className={enabled?"secondary":"primary"} disabled={busy||!usage} onClick={()=>void setTracking(!enabled)}>{enabled?"Turn off":"Turn on"}</button>}
    {isAdmin&&<button className="secondary" disabled={busy||!usage} onClick={()=>void clearAll()}>Delete data</button>}</div></div>
  {usage&&!enabled&&!isAdmin&&<div className="notice">Usage tracking is off. An administrator can turn it on.</div>}
  {enabled&&!hasData&&!loading&&<div className="notice">No readings yet. The first reading only sets a starting point, so numbers appear after the second.</div>}
  <div className="section-head" style={{marginTop:24}}><div><h2>Internet traffic</h2><p>Download and upload on the Internet (WAN) port, per {hours<=24?"hour":"day"}. With hardware offload on, counters may read low.</p></div>
   <div className="tools" role="group" aria-label="Time range">{ranges.map(r=><button key={r.hours} className={r.hours===hours?"primary":"secondary"} aria-pressed={r.hours===hours} onClick={()=>setHours(r.hours)}>{r.label}</button>)}</div></div>
  {hasWan?<div className="table-card" style={{padding:16}}>
   <div style={{display:"flex",gap:24,marginBottom:10,flexWrap:"wrap"}}><span>Downloaded <b>{bytesText(wanRx)}</b></span><span>Uploaded <b>{bytesText(wanTx)}</b></span></div>
   <Chart data={wan} unit={hours<=24?"hour":"day"}/>
   <div className="muted" style={{marginTop:6}}><span style={{color:"var(--primary)"}}>■</span> Download <span style={{color:"var(--violet)",marginLeft:12}}>■</span> Upload (stacked)</div></div>
   :<div className="muted">{enabled?(loading?"Loading...":"No Internet port seen yet."):"Nothing to show."}</div>}
  <div className="section-head" style={{marginTop:24}}><div><h2>By port</h2><p>Bytes received (down) and sent (up) by each device port over the same period.</p></div></div>
  <div className="table-card table-scroll"><table><thead><tr>
   <SortTh label="Device" k="device" sort={portSort} onSort={portSortBy} numeric={false}/>
   <SortTh label="Port" k="port" sort={portSort} onSort={portSortBy} numeric={false}/>
   <SortTh label="Type" k="type" sort={portSort} onSort={portSortBy} numeric={false}/>
   <SortTh label="Connected" k="connected" sort={portSort} onSort={portSortBy} numeric/>
   <SortTh label="Down" k="down" sort={portSort} onSort={portSortBy} numeric/>
   <SortTh label="Up" k="up" sort={portSort} onSort={portSortBy} numeric/>
   <SortTh label="Total" k="total" sort={portSort} onSort={portSortBy} numeric/>
  </tr></thead><tbody>
   {portRows.map(i=><tr key={i.device_id+i.name}><td>{i.device_name}</td><td><code>{i.name}</code></td><td>{kindLabel[i.kind]??i.kind}</td><td>{portClients(i)}</td><td>{bytesText(i.rx_bytes)}</td><td>{bytesText(i.tx_bytes)}</td><td>{bytesText(i.rx_bytes+i.tx_bytes)}</td></tr>)}
   {portRows.length===0&&<tr><td colSpan={7} className="muted">{loading?"Loading...":"No data."}</td></tr>}
  </tbody></table></div>
  <div className="section-head" style={{marginTop:24}}><div><h2>Top Wi-Fi devices</h2><p>Biggest users over the same period. Needs device tracking (Map page) on too. Hidden devices are left out.</p></div></div>
  <div className="table-card table-scroll"><table><thead><tr>
   <SortTh label="Device" k="name" sort={clientSort} onSort={clientSortBy} numeric={false}/>
   <SortTh label="IP" k="ip" sort={clientSort} onSort={clientSortBy} numeric={false}/>
   <SortTh label="ID" k="id" sort={clientSort} onSort={clientSortBy} numeric={false}/>
   <SortTh label="Downloaded" k="down" sort={clientSort} onSort={clientSortBy} numeric/>
   <SortTh label="Uploaded" k="up" sort={clientSort} onSort={clientSortBy} numeric/>
   <SortTh label="Total" k="total" sort={clientSort} onSort={clientSortBy} numeric/>
  </tr></thead><tbody>
   {clientRows.map(c=><tr key={c.id}><td>{c.name||"Unnamed device"}</td><td>{c.ip?<code>{c.ip}</code>:<span className="muted">unknown</span>}</td><td><code>{c.mac_hint}</code></td><td>{bytesText(c.down_bytes)}</td><td>{bytesText(c.up_bytes)}</td><td>{bytesText(c.down_bytes+c.up_bytes)}</td></tr>)}
   {clientRows.length===0&&<tr><td colSpan={6} className="muted">{loading?"Loading...":"No data."}</td></tr>}
  </tbody></table></div>
 </div>;
}
