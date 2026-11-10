import { useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, Info, RefreshCw, Wrench, Ruler } from "lucide-react";
import { apiJSON } from "../api";
import type { AdvisorReport, AdvisorSuggestion, RoamingReport, RoamingRun } from "../types";

const when=(s:string)=>new Date(s).toLocaleString([],{month:"short",day:"numeric",hour:"2-digit",minute:"2-digit"});
const sleep=(ms:number)=>new Promise(r=>setTimeout(r,ms));

// Read-only roaming advisor: suggestions with their evidence, computed on the server from
// hourly signal summaries and roaming history. The one apply action turns on the standard
// roaming bundle (802.11r/k/v) for every network on every access point; channel and
// transmit-power advice still needs a human choice because the target value is not fixed.
export default function WifiAdvisor(){
 const [report,setReport]=useState<AdvisorReport|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true),[updated,setUpdated]=useState("");
 const [phase,setPhase]=useState<""|"previewing"|"previewed"|"applying"|"done">("");
 const [runs,setRuns]=useState<RoamingRun[]>([]),[ack,setAck]=useState(false);
 async function load(){
  setLoading(true);setError("");
  try{setReport(await apiJSON<AdvisorReport>("/api/wifi/advisor","GET",undefined,"Could not load roaming suggestions"));setUpdated(new Date().toLocaleTimeString())}
  catch(e){setError(e instanceof Error?e.message:"Could not load roaming suggestions")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 async function previewAll(){
  setPhase("previewing");setError("");setRuns([]);setAck(false);
  try{
   const roaming=await apiJSON<RoamingReport>("/api/wifi/roaming-check","GET",undefined,"Could not list Wi-Fi networks");
   const ssids=[...new Set(roaming.networks.map(n=>n.ssid).filter(Boolean))];
   if(ssids.length===0)throw Error("No Wi-Fi networks were found in the saved snapshots.");
   const ids:number[]=[];
   for(const ssid of ssids){const run=await apiJSON<RoamingRun>("/api/wifi/roaming-profile/preview","POST",{ssid},"Could not preview the roaming settings");ids.push(run.id)}
   for(let i=0;i<40;i++){
    await sleep(1500);
    const all=await apiJSON<RoamingRun[]>("/api/wifi/roaming-profile/runs","GET",undefined,"Could not read the roaming preview");
    const found=ids.map(id=>all.find(r=>r.id===id)).filter((r):r is RoamingRun=>!!r);
    if(found.length===ids.length&&found.every(r=>r.status!=="previewing"&&r.status!=="preparing")){
     if(found.some(r=>r.status==="failed"))throw Error(found.find(r=>r.status==="failed")?.detail||"Could not read every access point.");
     setRuns(found);setPhase("previewed");return;
    }
   }
   throw Error("Still reading access points. Try again in a moment.");
  }catch(e){setPhase("");setError(e instanceof Error?e.message:"Could not preview the roaming settings")}
 }
 async function applyAll(){
  setPhase("applying");setError("");
  try{
   for(const run of runs){
    if(run.status!=="previewed")continue;
    await apiJSON<RoamingRun>(`/api/wifi/roaming-profile/${run.id}/apply`,"POST",{acknowledge_reconnect:true},"Could not apply the roaming settings");
   }
   setPhase("done");setRuns([]);setAck(false);await load();
  }catch(e){setPhase("");setError(e instanceof Error?e.message:"Could not apply the roaming settings")}
 }
 const ready=runs.reduce((n,r)=>n+r.entries.filter(e=>e.status==="ready").length,0);
 const skipped=runs.reduce((n,r)=>n+r.entries.filter(e=>e.status==="skipped").length,0);
 return <div className="table-card wifi-advisor">
  <div className="table-meta"><span>{report?<>Based on the last 7 days ({report.hours_seen} hours of signal history). Suggestions only until you apply the roaming settings.</>:"Suggestions only; nothing is changed."}</span><span className="tools"><small className="muted">{updated?"Updated "+updated:""}</small><button className="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14} className={loading?"spin":""}/> {loading?"Refreshing…":"Refresh"}</button></span></div>
  {error&&<div className="error">{error}</div>}
  {report?.notes.map(n=><div className="notice" key={n}><Info size={14}/> {n}</div>)}
  {report&&report.suggestions.length===0&&report.notes.length===0&&!loading&&<div className="notice"><Info size={14}/> No problems found in the recent signal history.</div>}
  {report&&report.suggestions.some(s=>s.kind==="setting")&&<div className="advisor-all">
   <div><b>Apply all suggested roaming settings</b><p>Turns on fast roaming (802.11r), neighbour reports (802.11k) and steering (802.11v where supported) for every network on every access point. Preview first; one confirmation; each access point takes a backup and can be undone.</p></div>
   {phase===""&&<button className="primary" onClick={()=>void previewAll()}>Preview all changes</button>}
   {phase==="previewing"&&<button className="secondary" disabled><RefreshCw size={14} className="spin"/> Reading access points…</button>}
   {phase==="done"&&<div className="notice"><CheckCircle2 size={14}/> Applied. The access points were changed one at a time.</div>}
  </div>}
  {(phase==="previewed"||phase==="applying")&&runs.length>0&&<div className="advisor-preview">
   <div className="roaming-head"><b>{runs.length} network{runs.length===1?"":"s"} · {ready} access point{ready===1?"":"s"} will change</b>{skipped>0&&<small>{skipped} skipped</small>}</div>
   <ul>{runs.map(r=><li key={r.id}><b>{r.ssid}</b>: {r.entries.filter(e=>e.status==="ready").length} ready, {r.entries.filter(e=>e.status==="skipped").length} skipped{r.warnings.length>0?" · "+r.warnings.join(" "):""}</li>)}</ul>
   <small>Channel and transmit-power advice in the list below is not changed automatically: those need a target value a person must choose.</small>
   <label className="check"><input type="checkbox" checked={ack} onChange={e=>setAck(e.target.checked)}/> I understand each access point's Wi-Fi restarts briefly and devices reconnect.</label>
   <div className="tools"><button className="primary" onClick={()=>void applyAll()} disabled={!ack||phase==="applying"}>{phase==="applying"?"Applying…":"Apply all"}</button><button className="secondary" onClick={()=>{setPhase("");setRuns([]);setAck(false)}} disabled={phase==="applying"}>Cancel</button></div>
  </div>}
  {report&&report.types.length>0&&<details className="roaming-details"><summary>Roaming by device type</summary>
   <small>Type is guessed from each device's name, so renaming a device fixes a wrong guess. "Clinging" means connected to a weak access point while a much stronger one was in range.</small>
   <table><thead><tr><th>Type</th><th>Devices</th><th>Roams</th><th>Back and forth</th><th>Clinging hours</th></tr></thead>
   <tbody>{report.types.map(t=><tr key={t.type}><td>{t.label}</td><td>{t.clients}</td><td>{t.roams}</td><td>{t.back_and_forth}</td><td>{t.sticky_hours} of {t.connected_hours} ({t.sticky_percent}%)</td></tr>)}</tbody></table>
  </details>}
  {report?.suggestions.map((s,i)=><Suggestion key={s.code+i+s.title} s={s}/>)}
 </div>;
}

function Suggestion({s}:{s:AdvisorSuggestion}){
 const ev=s.evidence;
 return <div className={"advisor-item "+(s.severity==="warning"?"adv-warn":"adv-note")}>
  <div className="roaming-head"><b>{s.title}</b>{s.severity==="warning"?<span className="status degraded"><AlertTriangle size={14}/> Worth fixing</span>:<span className="status online"><Info size={14}/> Worth a look</span>}{s.kind==="physical"?<span className="adv-tag"><Ruler size={12}/> PHYSICAL</span>:<span className="adv-tag"><Wrench size={12}/> SETTING</span>}</div>
  <p>{s.detail}</p>
  {s.kind==="setting"&&s.setting&&<div className="notice"><div><b>Suggested setting:</b> {s.setting}<br/><small>Use “Apply all suggested roaming settings” above for the roaming bundle. Anything about channels or transmit power needs a manual choice on the device page.</small></div></div>}
  {s.kind==="physical"&&<small>Informational only: this needs a change in the building, so there is nothing to apply here.</small>}
  <details className="roaming-details"><summary>Evidence</summary>
   <small>{when(ev.from)} to {when(ev.to)}. Devices affected: {ev.client_count}{ev.clients.length>0&&<> ({ev.clients.map(c=>(c.label?c.label+" ":"")+c.mac_hint).join(", ")}{ev.client_count>ev.clients.length?", …":""})</>}. Access points: {s.devices.join(", ")}.</small>
   {ev.figures.length>0&&<small>{ev.figures.map(f=>f.label+": "+f.value+(f.unit?" "+f.unit:"")).join("  |  ")}</small>}
  </details>
 </div>;
}
