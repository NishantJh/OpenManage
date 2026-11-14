import { DataTable, Button, Callout, Checkbox, Disclosure, shortTime } from "./ui";
import { useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, Info, RefreshCw, Wrench, Ruler, XCircle } from "lucide-react";
import { apiJSON } from "../api";
import type { AdvisorTypeStat, AdvisorRadioPlan, AdvisorReport, AdvisorSuggestion, RoamingReport, RoamingRun, Role } from "../types";
import { radioRestartOutcome } from "../outcomes";

const when=(s:string)=>shortTime(s);
const sleep=(ms:number)=>new Promise(r=>setTimeout(r,ms));
const busyRun=(r:RoamingRun)=>r.status==="previewing"||r.status==="preparing"||r.status==="applying";
const finalRun=(r:RoamingRun)=>!busyRun(r);

type ApplyResult={name:string;status:"applied"|"skipped"|"failed";detail:string};

// Read-only roaming advisor: suggestions with their evidence, computed on the server from
// hourly signal summaries and roaming history. One action applies all of them: the standard
// roaming bundle for every network on every access point, a 3 dB transmit-power reduction on
// the access points the advisor flags, and a free non-overlapping channel for clashing radios.
// Each device is changed through the ordinary settings engine, one at a time, and the action
// stops at the first failure.
export default function WifiAdvisor({role}:{role:Role}){
 const [report,setReport]=useState<AdvisorReport|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true),[updated,setUpdated]=useState("");
 const [phase,setPhase]=useState<""|"previewing"|"previewed"|"applying"|"done"|"failed">("");
 const [runs,setRuns]=useState<RoamingRun[]>([]),[radioPlan,setRadioPlan]=useState<AdvisorRadioPlan|null>(null);
 const [ack,setAck]=useState(false),[results,setResults]=useState<ApplyResult[]>([]),[stopReason,setStopReason]=useState("");
 async function load(){
  setLoading(true);setError("");
  try{setReport(await apiJSON<AdvisorReport>("/api/wifi/advisor","GET",undefined,"Could not load roaming suggestions"));setUpdated(shortTime(new Date().toISOString()))}
  catch(e){setError(e instanceof Error?e.message:"Could not load roaming suggestions")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 async function loadRun(id:number):Promise<RoamingRun>{
  for(let i=0;i<160;i++){
   const all=await apiJSON<RoamingRun[]>("/api/wifi/roaming-profile/runs","GET",undefined,"Could not read the roaming progress");
   const run=all.find(r=>r.id===id);
   if(!run)throw Error("The roaming run disappeared. Preview it again.");
   if(finalRun(run))return run;
   await sleep(1500);
  }
  throw Error("The access points are taking too long to answer. Check the Wi-Fi page in a moment.");
 }
 async function previewAll(){
  setPhase("previewing");setError("");setRuns([]);setRadioPlan(null);setAck(false);setResults([]);setStopReason("");
  try{
   const roaming=await apiJSON<RoamingReport>("/api/wifi/roaming-check","GET",undefined,"Could not list Wi-Fi networks");
   const ssids=[...new Set(roaming.networks.map(n=>n.ssid).filter(Boolean))];
   const ids:number[]=[];
   for(const ssid of ssids){const run=await apiJSON<RoamingRun>("/api/wifi/roaming-profile/preview","POST",{ssid},"Could not preview the roaming settings");ids.push(run.id)}
   const found:RoamingRun[]=[];
   for(const id of ids){
    const run=await loadRun(id);
    if(run.status==="failed")throw Error(run.detail||"Could not read every access point.");
    found.push(run);
   }
   const plan=await apiJSON<AdvisorRadioPlan>("/api/wifi/advisor/radio-plan","GET",undefined,"Could not plan the radio changes");
   setRuns(found);setRadioPlan(plan);setPhase("previewed");
  }catch(e){setPhase("");setError(e instanceof Error?e.message:"Could not preview the suggestions")}
 }
 async function applyAll(){
  setPhase("applying");setError("");setResults([]);setStopReason("");
  const done:ApplyResult[]=[];
  let failed=false;
  for(const run of runs){
   if(run.status==="nothing_to_do"){
    done.push({name:"Wi-Fi "+run.ssid,status:"skipped",detail:"Nothing needed changing."});
    setResults([...done]);
    continue;
   }
   if(run.status!=="previewed")continue;
   try{
    await apiJSON<RoamingRun>(`/api/wifi/roaming-profile/${run.id}/apply`,"POST",{acknowledge_reconnect:true},"Could not apply the roaming settings");
    const final=await loadRun(run.id);
    if(final.status!=="applied"){
     done.push({name:"Wi-Fi "+run.ssid,status:"failed",detail:final.detail||final.status});
     failed=true;
    }else{
     const changed=final.entries.filter(e=>e.status==="applied").map(e=>e.device_name);
     done.push({name:"Wi-Fi "+run.ssid,status:"applied",detail:changed.length?changed.join(", ")+" changed.":"Nothing needed changing."});
    }
   }catch(e){
    done.push({name:"Wi-Fi "+run.ssid,status:"failed",detail:e instanceof Error?e.message:"Could not apply the roaming settings"});
    failed=true;
   }
   setResults([...done]);
   if(failed)break;
  }
  if(!failed&&radioPlan){
   for(const batch of radioPlan.batches){
    try{
     const settings=await apiJSON<{packages:Record<string,{version:string}>;fields:{key:string;value?:string}[]}>(`/api/devices/${batch.device_id}/settings`,"GET",undefined,"Could not read the current radio settings");
     const base_versions=Object.fromEntries(Object.entries(settings.packages??{}).map(([name,pkg])=>[name,pkg.version]));
     const live=Object.fromEntries((settings.fields??[]).map(f=>[f.key,f.value??""]));
     const changes=batch.changes.flatMap(c=>{
      if(!c.setting.endsWith(".txpower"))return [c];
      const current=Number(live[c.setting]);
      if(!Number.isFinite(current)||current<=0)return []; // the radio moved to automatic power
      const target=Math.max(6,current-3);
      return target>=current?[]:[{...c,value:String(target)}];
     });
     if(changes.length===0){
      done.push({name:batch.device_name,status:"skipped",detail:"The live radio already uses automatic power or is at the safe minimum."});
      setResults([...done]);
      continue;
     }
     const preview=await apiJSON<{id:number;changes:{label:string;old_value:string;new_value:string}[]}>(`/api/devices/${batch.device_id}/config-change-batches`,"POST",{base_versions,changes,acknowledge_disruption:true},"Could not preview the radio changes");
     const applied=await apiJSON<{status:string;detail:string}>(`/api/devices/${batch.device_id}/config-change-batches/${preview.id}/apply`,"POST",undefined,"Could not apply the radio changes");
     if(applied.status!=="applied"){
      done.push({name:batch.device_name,status:"failed",detail:applied.detail||applied.status});
      failed=true;
     }else{
      const detail=(preview.changes??[]).filter(c=>c?.label).map(c=>c.label+" "+c.old_value+" → "+c.new_value).join("; ")||batch.items.map(i=>i.label+" "+i.old_value+" → "+i.new_value).join("; ");
      done.push({name:batch.device_name,status:"applied",detail});
     }
    }catch(e){
     done.push({name:batch.device_name,status:"failed",detail:e instanceof Error?e.message:"Could not apply the radio changes"});
     failed=true;
    }
    setResults([...done]);
    if(failed)break;
   }
  }
  setResults(done);
  if(failed){
   setPhase("failed");
   setStopReason("Stopped at the first failure. Changes already applied stay in place and each has its own undo.");
  }else{
   setPhase("done");setAck(false);await load();
  }
 }
 const ready=runs.reduce((n,r)=>n+r.entries.filter(e=>e.status==="ready").length,0);
 const radioCount=radioPlan?.batches.reduce((n,b)=>n+b.items.length,0)??0;
 const changedAPs=[...new Set([...runs.flatMap(r=>r.entries.filter(e=>e.status==="ready").map(e=>e.device_name)),...(radioPlan?.batches.map(b=>b.device_name)??[])])];
 const outcome=radioRestartOutcome(changedAPs);
 const nothingToChange=ready===0&&radioCount===0;
 const canApply=role==="admin"&&(report?.suggestions.some(s=>s.kind==="setting")??false);
 return <div className="table-card wifi-advisor">
  <div className="table-meta"><span>{report?<>Based on the last 7 days ({report.hours_seen} hours of signal history). Suggestions only until you apply them.</>:"Suggestions only; nothing is changed."}</span><span className="tools"><small className="muted">{updated?"Updated "+updated:""}</small><Button variant="secondary" onClick={()=>void load()} disabled={loading||phase==="previewing"||phase==="applying"}><RefreshCw size={14} className={loading?"spin":""}/> {loading?"Refreshing…":"Refresh"}</Button></span></div>
  {error&&<Callout tone="error">{error}</Callout>}
  {report?.notes.map(n=><Callout tone="info" key={n} icon={<Info size={14}/>}>{n}</Callout>)}
  {report&&report.suggestions.length===0&&report.notes.length===0&&!loading&&<Callout tone="info" icon={<Info size={14}/>}>No problems found in the recent signal history.</Callout>}
  {role!=="admin"&&report?.suggestions.some(s=>s.kind==="setting")&&<Callout tone="info" icon={<Info size={14}/>}>An administrator can apply these settings; this view is read-only.</Callout>}
  {canApply&&<div className="advisor-all">
   <div><b>Apply all suggestions</b><p>Turns on fast roaming (802.11r), neighbour reports (802.11k) and steering (802.11v where supported) for every network on every access point. Lowers transmit power by 3 dB on the access points the advisor flags, never below 6 dBm, and moves a clashing radio to a free channel. Preview first; one confirmation; each device takes a backup and can be undone.</p></div>
   {phase===""&&<Button variant="primary" onClick={()=>void previewAll()}>Preview all changes</Button>}
   {phase==="previewing"&&<Button variant="secondary" disabled><RefreshCw size={14} className="spin"/> Reading access points…</Button>}
   {phase==="done"&&<Callout tone="info" icon={<CheckCircle2 size={14}/>}>Applied. The access points were changed one at a time.</Callout>}
  </div>}
  {(phase==="previewed"||phase==="applying")&&<div className="advisor-preview">
   <div className="roaming-head"><b>{nothingToChange?"Nothing to change":"Ready to apply"}</b><small>{nothingToChange?"The access points already have the suggested roaming settings.":<>{ready} access point{ready===1?"":"s"} in the roaming bundle · {radioCount} radio setting{radioCount===1?"":"s"}</>}</small></div>
   {runs.length>0&&<section>
    <h4>Wi-Fi roaming</h4>
    <ul>{runs.map(r=>{const readyNames=r.entries.filter(e=>e.status==="ready").map(e=>e.device_name);const unchanged=r.entries.filter(e=>e.status==="unchanged").length;const skippedRuns=r.entries.filter(e=>e.status==="skipped").length;return <li key={r.id}><b>{r.ssid}</b>: {readyNames.length?readyNames.join(", "):"nothing to change"}{unchanged>0?" · "+unchanged+" already set":""}{skippedRuns>0?" · "+skippedRuns+" skipped":""}{r.warnings.length>0?" · "+r.warnings.join(" "):""}</li>})}</ul>
   </section>}
   {radioPlan&&radioPlan.batches.length>0&&<section>
    <h4>Signal strength and channels</h4>
    <ul>{radioPlan.batches.map(b=><li key={b.device_id}><b>{b.device_name}</b>: {b.items.map(i=>i.label+" "+(i.old_value||"auto")+" → "+i.new_value).join("; ")}</li>)}</ul>
   </section>}
   {radioPlan&&radioPlan.skipped.length>0&&<section>
    <h4>Not changed</h4>
    <ul>{radioPlan.skipped.map((s,i)=><li key={i}><b>{s.device_name}</b> · {s.item}: {s.reason}</li>)}</ul>
   </section>}
   {radioPlan&&radioPlan.physical.length>0&&<section>
    <h4>Needs a physical change</h4>
    <ul>{radioPlan.physical.map((p,i)=><li key={i}>{p}. OpenManage cannot apply this.</li>)}</ul>
   </section>}
   {nothingToChange
    ? <Callout tone="info" icon={<CheckCircle2 size={14}/>}>Nothing to change. Every network on these access points already has the suggested roaming settings, and no radio changes are needed.</Callout>
    : <><Checkbox checked={ack} onChange={setAck} label={outcome.notice}/><Disclosure title="Technical details">{outcome.technical}</Disclosure></>}
   <div className="tools">{!nothingToChange&&<Button variant="primary" onClick={()=>void applyAll()} disabled={!ack||phase==="applying"}>{phase==="applying"?"Applying…":"Apply all suggestions"}</Button>}<Button variant="secondary" onClick={()=>{setPhase("");setRuns([]);setRadioPlan(null);setAck(false)}} disabled={phase==="applying"}>{nothingToChange?"Close":"Cancel"}</Button></div>
  </div>}
  {(phase==="applying"||phase==="done"||phase==="failed")&&results.length>0&&<div className="advisor-results">
   <h4>Results</h4>
   <ul>{results.map((r,i)=><li key={i} className={r.status}><b>{r.name}</b>: {r.detail}{r.status==="failed"&&<XCircle size={13}/>}{r.status==="applied"&&<CheckCircle2 size={13}/>}</li>)}</ul>
   {stopReason&&<small>{stopReason}</small>}
   {phase==="failed"&&<div className="tools"><Button variant="secondary" onClick={()=>setPhase("")}>Close</Button></div>}
  </div>}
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
