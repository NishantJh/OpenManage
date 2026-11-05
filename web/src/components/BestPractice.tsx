import { useEffect, useState } from "react";
import { CheckCircle2, AlertTriangle, Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { PracticeFinding, PracticeReport } from "../types";

// Read-only best-practice checks from each device's latest saved snapshot. Changes nothing;
// fixing a finding goes through the normal settings flow.
export default function BestPractice(){
 const [report,setReport]=useState<PracticeReport|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true);
 async function load(){
  setLoading(true);setError("");
  try{setReport(await apiJSON<PracticeReport>("/api/settings/best-practice","GET",undefined,"Could not run the checks"))}
  catch(e){setError(e instanceof Error?e.message:"Could not run the checks")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 async function setDismissed(x:PracticeFinding,dismiss:boolean){
  setError("");
  try{await apiJSON(`/api/settings/best-practice/dismissals`,dismiss?"POST":"DELETE",{device_id:x.device_id,code:x.code},"Could not save the change");await load()}
  catch(e){setError(e instanceof Error?e.message:"Could not save the change")}
 }
 const f=report?.findings??[],d=report?.dismissed??[];
 return <div className="table-card best-practice">
  <div className="table-meta"><span>Uses each device's latest saved snapshot{report?.oldest_snapshot_at&&<>, the oldest from {new Date(report.oldest_snapshot_at).toLocaleString()}</>}</span><button className="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14}/> Check again</button></div>
  {error&&<div className="error">{error}</div>}
  {report?.devices_without_snapshot.length?<div className="notice">No snapshot yet for: {report.devices_without_snapshot.join(", ")}.</div>:null}
  {report&&!loading&&report.devices_checked>0&&f.length===0&&<div className="notice"><CheckCircle2 size={14}/> Nothing to fix on {report.devices_checked} device{report.devices_checked===1?"":"s"}.</div>}
  {report&&report.devices_checked===0&&!loading&&<div className="notice">Take a snapshot of a device first.</div>}
  {f.map(x=><div key={x.device_id+x.code} className={x.severity==="problem"?"error":"notice"}>
   {x.severity==="problem"?<AlertTriangle size={14}/>:<Info size={14}/>} <b>{x.device_name}</b>: {x.title}
   <details><summary>Why it matters</summary><small>{x.reason}</small></details>
   <button className="secondary" onClick={()=>void setDismissed(x,true)} title="Hide this on this device only. Nothing is changed on the device.">Dismiss</button>
  </div>)}
  {d.length>0&&<details><summary>Dismissed ({d.length})</summary>
   {d.map(x=><div key={x.device_id+x.code} className="notice"><b>{x.device_name}</b>: {x.title} <button className="secondary" onClick={()=>void setDismissed(x,false)}>Show again</button></div>)}
  </details>}
 </div>;
}
