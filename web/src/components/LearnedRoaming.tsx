import { useEffect, useState } from "react";
import { Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { LearnedReport } from "../types";

// Learned roaming settings (R8). Advice only: shows how much data has been collected, then a
// suggestion to use the roaming profile below, and after a profile was applied a before/after
// comparison. Nothing here changes a device; applying goes through the Roaming profile panel.
export default function LearnedRoaming(){
 const [r,setR]=useState<LearnedReport|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true);
 async function load(){
  setLoading(true);setError("");
  try{setR(await apiJSON<LearnedReport>("/api/wifi/roaming-learned","GET",undefined,"Could not load learned roaming settings"))}
  catch(e){setError(e instanceof Error?e.message:"Could not load learned roaming settings")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 const p=r?.progress;
 return <div className="table-card wifi-advisor">
  <div className="table-meta"><span>Learned from the last 30 days of signal and roaming history. Suggestions only; nothing is changed.</span><button className="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14}/> Refresh</button></div>
  {error&&<div className="error">{error}</div>}
  {p&&!p.ready&&<div className="notice"><Info size={14}/> Collecting data. Needs {p.need_days} days of history ({p.days} so far), {p.need_roams} roams ({p.roams} so far) and {p.need_clients} devices that roamed ({p.clients} so far). Turn on device tracking in the monitoring settings.</div>}
  {r?.notes.map(n=><div className="notice" key={n}><Info size={14}/> {n}</div>)}
  {r?.suggestions.map(s=><div className="advisor-item" key={s.ssid}>
   <div className="roaming-head"><b>{s.title}</b></div>
   <p>{s.detail}</p>
   <small>Suggested: {s.setting}. Access points: {s.access_points.join(", ")}. Nothing has been changed: choose {s.ssid} in the Roaming profile panel below, which shows a preview, asks for one confirmation, takes a backup and can be undone.</small>
   <small>{s.evidence.map(f=>f.label+": "+f.value+(f.unit?" "+f.unit:"")).join("  |  ")}</small>
  </div>)}
  {r?.comparisons.map(c=><div className="advisor-item" key={c.run_id}>
   <div className="roaming-head"><b>{c.ssid}: roaming profile applied {new Date(c.applied_at).toLocaleDateString()}</b><span className={"status "+(c.status==="better"?"online":c.status==="worse"?"degraded":"")}>{c.status==="waiting"?"Collecting":c.status==="better"?"Better":c.status==="worse"?"Worse":"About the same"}</span></div>
   <p>{c.detail}</p>
   <small>Before: {c.before.trouble_per_day}/day trouble over {c.before.days} days ({c.before.bounces} back-and-forth roams, {c.before.sticky_hours} client-hours on a weak access point). After: {c.after.trouble_per_day}/day over {c.after_days} days ({c.after.bounces} and {c.after.sticky_hours}). Covers all networks, not only {c.ssid}.</small>
  </div>)}
 </div>;
}
