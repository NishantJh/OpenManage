import { useEffect, useState } from "react";
import { AlertTriangle, Info, RefreshCw, Wrench, Ruler } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import type { AdvisorReport, AdvisorSuggestion, Device } from "../types";

const when=(s:string)=>new Date(s).toLocaleString([],{month:"short",day:"numeric",hour:"2-digit",minute:"2-digit"});

// Read-only roaming advisor: suggestions with their evidence, computed on the server from
// hourly signal summaries and roaming history. Nothing here changes a device. A suggestion that
// needs a settings change shows the setting as text and points at the settings preview; a
// physical one is information only and has no controls.
export default function WifiAdvisor({devices}:{devices:Device[]}){
 const [report,setReport]=useState<AdvisorReport|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true),[updated,setUpdated]=useState("");
 async function load(){
  setLoading(true);setError("");
  try{setReport(await apiJSON<AdvisorReport>("/api/wifi/advisor","GET",undefined,"Could not load roaming suggestions"));setUpdated(new Date().toLocaleTimeString())}
  catch(e){setError(e instanceof Error?e.message:"Could not load roaming suggestions")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 return <div className="table-card wifi-advisor">
  <div className="table-meta"><span>{report?<>Based on the last 7 days ({report.hours_seen} hours of signal history). Suggestions only until you open a device's settings.</>:"Suggestions only; nothing is changed."}</span><span className="tools"><small className="muted">{updated?"Updated "+updated:""}</small><button className="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14} className={loading?"spin":""}/> {loading?"Refreshing…":"Refresh"}</button></span></div>
  {error&&<div className="error">{error}</div>}
  {report?.notes.map(n=><div className="notice" key={n}><Info size={14}/> {n}</div>)}
  {report&&report.suggestions.length===0&&report.notes.length===0&&!loading&&<div className="notice"><Info size={14}/> No problems found in the recent signal history.</div>}
  {report&&report.types.length>0&&<details className="roaming-details"><summary>Roaming by device type</summary>
   <small>Type is guessed from each device's name, so renaming a device fixes a wrong guess. "Clinging" means connected to a weak access point while a much stronger one was in range.</small>
   <table><thead><tr><th>Type</th><th>Devices</th><th>Roams</th><th>Back and forth</th><th>Clinging hours</th></tr></thead>
   <tbody>{report.types.map(t=><tr key={t.type}><td>{t.label}</td><td>{t.clients}</td><td>{t.roams}</td><td>{t.back_and_forth}</td><td>{t.sticky_hours} of {t.connected_hours} ({t.sticky_percent}%)</td></tr>)}</tbody></table>
  </details>}
  {report?.suggestions.map((s,i)=><Suggestion key={s.code+i+s.title} s={s} devices={devices}/>)}
 </div>;
}

function Suggestion({s,devices}:{s:AdvisorSuggestion;devices:Device[]}){
 const ev=s.evidence;
 const targets=s.devices.map(name=>({name,id:devices.find(d=>d.name===name)?.id})).filter((t):t is {name:string;id:string}=>!!t.id);
 return <div className={"advisor-item "+(s.severity==="warning"?"adv-warn":"adv-note")}>
  <div className="roaming-head"><b>{s.title}</b>{s.severity==="warning"?<span className="status degraded"><AlertTriangle size={14}/> Worth fixing</span>:<span className="status online"><Info size={14}/> Worth a look</span>}{s.kind==="physical"?<span className="adv-tag"><Ruler size={12}/> PHYSICAL</span>:<span className="adv-tag"><Wrench size={12}/> SETTING</span>}</div>
  <p>{s.detail}</p>
  {s.kind==="setting"&&s.setting&&<div className="notice"><div><b>Suggested setting:</b> {s.setting}<br/><small>Nothing has been changed. Open the device settings to preview the change; it asks for one confirmation, takes a backup and can be undone.</small></div>{targets.length>0?<div className="tools">{targets.map(t=><button className="secondary" key={t.id} onClick={()=>navigate("/settings/"+encodeURIComponent(t.id))}>Open {t.name}</button>)}</div>:<button className="secondary" onClick={()=>navigate("/settings")}>Open device settings</button>}</div>}
  {s.kind==="physical"&&<small>Informational only: this needs a change in the building, so there is nothing to apply here.</small>}
  <details className="roaming-details"><summary>Evidence</summary>
   <small>{when(ev.from)} to {when(ev.to)}. Devices affected: {ev.client_count}{ev.clients.length>0&&<> ({ev.clients.map(c=>(c.label?c.label+" ":"")+c.mac_hint).join(", ")}{ev.client_count>ev.clients.length?", …":""})</>}. Access points: {s.devices.join(", ")}.</small>
   {ev.figures.length>0&&<small>{ev.figures.map(f=>f.label+": "+f.value+(f.unit?" "+f.unit:"")).join("  |  ")}</small>}
  </details>
 </div>;
}
