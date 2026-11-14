import { DataTable, Button, Callout, shortTime } from "./ui";
import { useEffect, useState } from "react";
import { AlertTriangle, Info, RefreshCw, Wrench, Ruler } from "lucide-react";
import { apiJSON } from "../api";
import type { AdvisorTypeStat, AdvisorReport, AdvisorSuggestion, Role } from "../types";
import OptimizePanel from "./optimize/OptimizePanel";

const when=(s:string)=>shortTime(s);

// Read-only roaming advisor: suggestions with their evidence, computed on the server from
// hourly signal summaries and roaming history. One action applies all of them: the standard
// roaming bundle for every network on every access point, a 3 dB transmit-power reduction on
// the access points the advisor flags, and a free non-overlapping channel for clashing radios.
// Each device is changed through the ordinary settings engine, one at a time, and the action
// stops at the first failure.
export default function WifiAdvisor({role}:{role:Role}){
 const [report,setReport]=useState<AdvisorReport|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true),[updated,setUpdated]=useState("");
 async function load(){
  setLoading(true);setError("");
  try{setReport(await apiJSON<AdvisorReport>("/api/wifi/advisor","GET",undefined,"Could not load roaming suggestions"));setUpdated(shortTime(new Date().toISOString()))}
  catch(e){setError(e instanceof Error?e.message:"Could not load roaming suggestions")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 return <div className="table-card wifi-advisor">
  <div className="table-meta"><span>{report?<>Based on the last 7 days ({report.hours_seen} hours of signal history). Suggestions only until you apply them.</>:"Suggestions only; nothing is changed."}</span><span className="tools"><small className="muted">{updated?"Updated "+updated:""}</small><Button variant="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14} className={loading?"spin":""}/> {loading?"Refreshing…":"Refresh"}</Button></span></div>
  {error&&<Callout tone="error">{error}</Callout>}
  {report?.notes.map(n=><Callout tone="info" key={n} icon={<Info size={14}/>}>{n}</Callout>)}
  {report&&report.suggestions.length===0&&report.notes.length===0&&!loading&&<Callout tone="info" icon={<Info size={14}/>}>No problems found in the recent signal history.</Callout>}
  {role!=="admin"&&report?.suggestions.some(s=>s.kind==="setting")&&<Callout tone="info" icon={<Info size={14}/>}>An administrator can apply these settings; this view is read-only.</Callout>}
  <OptimizePanel role={role}/>
  {report&&report.types.length>0&&<details className="roaming-details"><summary>Roaming by device type</summary>
   <small>Type is guessed from each device's name, so renaming a device fixes a wrong guess. "Clinging" means connected to a weak access point while a much stronger one was in range.</small>
   <DataTable<AdvisorTypeStat> rowKey={t=>t.type} rows={report.types} columns={[
    {key:"type",label:"Type",render:t=>t.label},
    {key:"clients",label:"Devices",render:t=>t.clients},
    {key:"roams",label:"Roams",render:t=>t.roams},
    {key:"bf",label:"Back and forth",render:t=>t.back_and_forth},
    {key:"sticky",label:"Clinging hours",render:t=>`${t.sticky_hours} of ${t.connected_hours} (${t.sticky_percent}%)`},
   ]}/>
  </details>}
  {report?.suggestions.map((s,i)=><Suggestion key={s.code+i+s.title} s={s}/>)}
 </div>;
}

function Suggestion({s}:{s:AdvisorSuggestion}){
 const ev=s.evidence;
 return <div className={"advisor-item "+(s.severity==="warning"?"adv-warn":"adv-note")}>
  <div className="roaming-head"><b>{s.title}</b>{s.severity==="warning"?<span className="status degraded"><AlertTriangle size={14}/> Worth fixing</span>:<span className="status online"><Info size={14}/> Worth a look</span>}{s.kind==="physical"?<span className="adv-tag"><Ruler size={12}/> PHYSICAL</span>:<span className="adv-tag"><Wrench size={12}/> SETTING</span>}</div>
  <p>{s.detail}</p>
  {s.kind==="setting"&&s.setting&&<Callout tone="info"><b>Suggested setting:</b> {s.setting}</Callout>}
  {s.kind==="physical"&&<small>Informational only: this needs a change in the building, so there is nothing to apply here.</small>}
  <details className="roaming-details"><summary>Evidence</summary>
   <small>{when(ev.from)} to {when(ev.to)}. Devices affected: {ev.client_count}{ev.clients.length>0&&<> ({ev.clients.map(c=>(c.label?c.label+" ":"")+c.mac_hint).join(", ")}{ev.client_count>ev.clients.length?", …":""})</>}. Access points: {s.devices.join(", ")}.</small>
   {ev.figures.length>0&&<small>{ev.figures.map(f=>f.label+": "+f.value+(f.unit?" "+f.unit:"")).join("  |  ")}</small>}
  </details>
 </div>;
}
