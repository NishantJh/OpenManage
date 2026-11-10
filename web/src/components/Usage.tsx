import { useEffect, useState } from "react";
import { Cable, Router as RouterIcon, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import type { ClientUsage, ClientUsageView, Device, MonitoringSettings, Role, UsageInterface, UsageView } from "../types";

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

const uplinkLabel=(kind:string,name:string)=>kind==="router"?"Router":kind==="switch"?(name?"Switch · "+name:"Switch"):"Uplink";

const friendlyIface=(row:UsageInterface)=>{
 if(row.label)return row.label;
 if(row.kind==="wifi")return "Wi-Fi";
 if(row.kind==="wan")return "Internet (WAN)";
 if(row.kind==="bridge")return row.name==="br-lan"?"LAN bridge":row.name.startsWith("br-")?row.name.slice(3)+" bridge":row.name;
 return row.name;
};

const wifiName=(row:UsageInterface)=>{
 if(!row.label)return "Wi-Fi";
 const [ssid,band]=row.label.split(" · ");
 return band?`${ssid} (${band})`:row.label;
};

function PortTile({row,localPort}:{row:UsageInterface;localPort?:string}){
 const live=(row.clients?.length??0)>0||row.rx_bytes+row.tx_bytes>0;
 const label=row.kind==="wifi"?"WI-FI":row.kind==="wan"?"WAN":"PORT";
 const name=row.kind==="wifi"?wifiName(row):row.kind==="wan"&&localPort?localPort:friendlyIface(row);
 const sub=row.kind==="wifi"?(row.clients?.length??0)+(row.clients?.length===1?" client":" clients"):row.clients?.length?row.clients.length+(row.clients.length===1?" client":" clients"):bytesText(row.rx_bytes+row.tx_bytes);
 return <div className={"usage-port"+(row.kind==="wan"?" wan":"")+(row.kind==="wifi"?" wifi":"")+(live?"":" idle")} title={row.name}>
  <span className={"usage-led "+(live?"on":"idle")}/>
  {row.kind==="wifi"?<Wifi size={18}/>:row.kind==="wan"?<Cable size={18}/>:<span className="usage-rj45"/>}
  <small>{label}</small><em className={row.kind==="wifi"?"wifi-name":undefined}>{name}</em><span className="usage-port-sub">{sub}</span>
 </div>;
}

function DeviceUsageCard({rows,device,onOpen,onWiring,fleetPeak}:{rows:UsageInterface[];device?:Device;onOpen:()=>void;onWiring:()=>void;fleetPeak:number}){
 const physical=rows.filter(r=>r.kind!=="wifi"&&r.kind!=="wan"&&r.kind!=="bridge");
 const radios=rows.filter(r=>r.kind==="wifi");
 const wan=rows.filter(r=>r.kind==="wan");
 const bridge=rows.find(r=>r.kind==="bridge");
 const isAP=wan.length===0;
 const uplinkBridge=isAP?bridge:undefined;
 const portCount=rows[0]?.port_count??0;
 const unknown=Math.max(0,portCount-physical.length);
 const rx=rows.reduce((s,r)=>s+r.rx_bytes,0),tx=rows.reduce((s,r)=>s+r.tx_bytes,0);
 const clientKeys=new Set(rows.flatMap(r=>(r.clients??[]).map(c=>c.mac_hint))).size;
 const meta=rows[0];
 const bridgeTiles=isAP?[]:rows.filter(r=>r.kind==="bridge");
 return <section className="usage-device-card">
  <header className="usage-device-head">
   <span className={"ui-tile "+(device?.role==="router"?"ui-tile-blue":"ui-tile-violet")}>{device?.role==="router"?<RouterIcon size={20}/>:<Wifi size={20}/>}</span>
   <div className="usage-device-title">
    <button type="button" className="usage-device-name" onClick={onOpen} title="Show on the map">{rows[0]?.device_name??device?.name??"Device"}</button>
    <span className="usage-device-meta">{device?.address||""}{device?.model?" · "+device.model:""}{device?.role?" · "+(device.role==="router"?"router":"access point"):""}</span>
   </div>
   <span className={"ui-pill "+(device?.status==="online"?"ui-pill-ok":"ui-pill-mute")}>{device?.status==="online"?"Online":device?.status??"Unknown"}</span>
  </header>
  <div className="usage-device-stats">
   <div><b>{bytesText(rx)}</b><span>Downloaded</span></div>
   <div><b>{bytesText(tx)}</b><span>Uploaded</span></div>
   <div><b>{clientKeys}</b><span>Clients</span></div>
  </div>
  <div className="usage-bay">
   <div className="usage-bay-head"><span>{radios.length?"Radios and ports":"Ports"}</span><span className="usage-bay-badge"><b>{physical.length+wan.length+radios.length+(isAP?1:bridgeTiles.length)}</b> live{portCount?` · ${portCount} total`:" · auto"}</span></div>
   <div className="usage-ports">
    {[...wan,...bridgeTiles,...physical,...radios].map(r=><PortTile key={r.name} row={r} localPort={r.kind==="wan"?meta?.uplink_local_port:undefined}/>)}
    {isAP&&<div className="usage-port uplink">
     <span className={"usage-led "+(uplinkBridge||meta?.uplink_kind!=="auto"?"on":"idle")}/><Cable size={18}/>
     <small>UPLINK</small>
     <em>{uplinkBridge?"LAN bridge":meta?uplinkLabel(meta.uplink_kind,meta.uplink_name):"Not set"}</em>
     <span className="usage-port-sub">{(()=>{const local=meta?.uplink_local_port;const far=meta?.uplink_kind==="switch"?(meta.uplink_name?"Switch · "+meta.uplink_name:"Switch"):meta?.uplink_kind==="router"?"Router":"";const parts=[local,far].filter(Boolean);return parts.length?parts.join(" → "):uplinkBridge?"LAN bridge":"not seen"})()}</span>
    </div>}
    {Array.from({length:Math.min(unknown,12)}).map((_,i)=><div className="usage-port unknown" key={"u"+i}><span className="usage-led unknown"/><span className="usage-rj45"/><small>PORT</small><em>not read</em></div>)}
   </div>
   <div className="usage-bay-foot">
    <span>{portCount?`${physical.length} of ${portCount} ports readable.`:"Only readable ports are shown."}</span>
    <button type="button" className="usage-link" onClick={onWiring}>Edit wiring</button>
   </div>
  </div>
  <div className="usage-meter"><div className="usage-meter-bar"><i style={{width:Math.max(2,Math.round((rx+tx)/Math.max(1,fleetPeak)*100))+"%"}}/></div><span>{Math.round((rx+tx)/Math.max(1,fleetPeak)*100)}% of the busiest device</span></div>
 </section>;
}

// Opt-in traffic totals from the devices' interface counters and per-client Wi-Fi byte counters. View only.
export default function Usage({role,devices}:{role:Role;devices:Device[]}){
 const [hours,setHours]=useState(24),[usage,setUsage]=useState<UsageView|null>(null),[clients,setClients]=useState<ClientUsageView|null>(null);
 const [error,setError]=useState(""),[notice,setNotice]=useState(""),[loading,setLoading]=useState(true),[busy,setBusy]=useState(false);
 const [portSort,setPortSort]=useState<SortState<PortKey>>({key:"total",dir:"desc"});
 const [clientSort,setClientSort]=useState<SortState<ClientKey>>({key:"total",dir:"desc"});
 const [view,setView]=useState<"cards"|"table">("cards");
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
 const deviceMap=new Map(devices.map(d=>[d.id,d]));
 const grouped=new Map<string,UsageInterface[]>();
 for(const i of portRows)grouped.set(i.device_id,[...(grouped.get(i.device_id)??[]),i]);
 const cards=[...grouped.entries()].map(([id,rows])=>({id,rows,device:deviceMap.get(id)})).sort((a,b)=>(a.rows[0]?.device_name??"").localeCompare(b.rows[0]?.device_name??""));
 const fleetPeak=Math.max(1,...cards.map(c=>c.rows.reduce((s,r)=>s+r.rx_bytes+r.tx_bytes,0)));
 const openMap=(id:string)=>navigate("/floor-plan?device="+encodeURIComponent(id));
 const openWiring=(id:string)=>navigate("/devices/"+encodeURIComponent(id));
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
  <div className="section-head" style={{marginTop:24}}><div><h2>By device and port</h2><p>Bytes received (down) and sent (up) by each device and port over the same period. Click a device name to show it on the map.</p></div>
   <div className="tools" role="group" aria-label="Usage view"><button className={view==="cards"?"primary":"secondary"} aria-pressed={view==="cards"} onClick={()=>setView("cards")}>Cards</button><button className={view==="table"?"primary":"secondary"} aria-pressed={view==="table"} onClick={()=>setView("table")}>Table</button></div></div>
  {view==="cards"?<div className="usage-devices">
   {cards.map(c=><DeviceUsageCard key={c.id} rows={c.rows} device={c.device} fleetPeak={fleetPeak} onOpen={()=>openMap(c.id)} onWiring={()=>openWiring(c.id)}/>)}
   {cards.length===0&&<div className="muted">{loading?"Loading...":"No data."}</div>}
  </div>:<div className="table-card table-scroll"><table><thead><tr>
   <SortTh label="Device" k="device" sort={portSort} onSort={portSortBy} numeric={false}/>
   <SortTh label="Port" k="port" sort={portSort} onSort={portSortBy} numeric={false}/>
   <SortTh label="Type" k="type" sort={portSort} onSort={portSortBy} numeric={false}/>
   <SortTh label="Connected" k="connected" sort={portSort} onSort={portSortBy} numeric/>
   <SortTh label="Down" k="down" sort={portSort} onSort={portSortBy} numeric/>
   <SortTh label="Up" k="up" sort={portSort} onSort={portSortBy} numeric/>
   <SortTh label="Total" k="total" sort={portSort} onSort={portSortBy} numeric/>
  </tr></thead><tbody>
   {portRows.map(i=><tr key={i.device_id+i.name}><td><button type="button" className="usage-link" onClick={()=>openMap(i.device_id)}>{i.device_name}</button></td><td title={i.name}>{i.kind==="wifi"?wifiName(i):(i.label||i.name)}</td><td>{kindLabel[i.kind]??i.kind}</td><td>{portClients(i)}</td><td>{bytesText(i.rx_bytes)}</td><td>{bytesText(i.tx_bytes)}</td><td>{bytesText(i.rx_bytes+i.tx_bytes)}</td></tr>)}
   {portRows.length===0&&<tr><td colSpan={7} className="muted">{loading?"Loading...":"No data."}</td></tr>}
  </tbody></table></div>}
  <div className="section-head" style={{marginTop:24}}><div><h2>Top Wi-Fi devices</h2><p>Biggest users over the same period. Needs device tracking (Map page) on too. Hidden devices are left out. Click a device name to show it on the map.</p></div></div>
  <div className="table-card table-scroll"><table><thead><tr>
   <SortTh label="Device" k="name" sort={clientSort} onSort={clientSortBy} numeric={false}/>
   <SortTh label="IP" k="ip" sort={clientSort} onSort={clientSortBy} numeric={false}/>
   <SortTh label="ID" k="id" sort={clientSort} onSort={clientSortBy} numeric={false}/>
   <SortTh label="Downloaded" k="down" sort={clientSort} onSort={clientSortBy} numeric/>
   <SortTh label="Uploaded" k="up" sort={clientSort} onSort={clientSortBy} numeric/>
   <SortTh label="Total" k="total" sort={clientSort} onSort={clientSortBy} numeric/>
  </tr></thead><tbody>
   {clientRows.map(c=><tr key={c.id}><td><button type="button" className="usage-link" onClick={()=>openMap(c.id)} title="Show on the map">{c.name||"Unnamed device"}</button></td><td>{c.ip?<code>{c.ip}</code>:<span className="muted">unknown</span>}</td><td><code>{c.mac_hint}</code></td><td>{bytesText(c.down_bytes)}</td><td>{bytesText(c.up_bytes)}</td><td>{bytesText(c.down_bytes+c.up_bytes)}</td></tr>)}
   {clientRows.length===0&&<tr><td colSpan={6} className="muted">{loading?"Loading...":"No data."}</td></tr>}
  </tbody></table></div>
 </div>;
}
