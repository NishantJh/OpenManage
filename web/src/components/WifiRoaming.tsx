<<<<<<< HEAD
import { shortTime } from "./ui";
import { useEffect, useState } from "react";
=======
>>>>>>> 95004f5 (UI: make the Wi-Fi page show networks first (review S5))
import { CheckCircle2, AlertTriangle, Info, RefreshCw } from "lucide-react";
import type { RoamingReport } from "../types";

const bandLabel:Record<string,string>={"2g":"2.4 GHz","5g":"5 GHz","6g":"6 GHz"};

// What the user can actually do about each finding. The check is read-only and the
// roaming profile is the supported way to align the radios; "differs" is not an error.
const fixHint:Record<string,string>={
 disabled:"If this is intentional, turn the network off on the same band on the other access points too; otherwise enable it on this radio.",
 mobility_domain_differs:"Use the roaming profile in this tab to set one mobility domain for this network on every access point.",
 fast_roaming_mixed:"Use the roaming profile to turn 802.11r on everywhere (or off everywhere) for this network.",
 encryption_differs:"Use the same security mode on every radio for this SSID.",
 passphrase_differs:"Set the same passphrase on every radio for this SSID (the roaming profile leaves it untouched).",
 neighbor_reports_mixed:"Use the roaming profile to turn 802.11k on everywhere or off everywhere.",
 bss_transition_mixed:"Use the roaming profile to turn 802.11v on everywhere or off everywhere.",
 missing_on_device:"Enable the network on that device if it should serve it.",
 band_missing:"If this is intentional, disable the SSID on that band on the other access points too; otherwise enable it on the missing band.",
};

<<<<<<< HEAD
// Read-only roaming check. The first load compares each device's latest saved snapshot.
// "Check again" reads the wireless configuration live from every device, so it reflects a
// network that was deleted or changed since the last snapshot; nothing is stored.
export default function WifiRoaming(){
 const [report,setReport]=useState<RoamingReport|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true);
 async function load(live=false){
  setLoading(true);setError("");
  try{
   const path=live?"/api/wifi/roaming-check/refresh":"/api/wifi/roaming-check";
   setReport(await apiJSON<RoamingReport>(path,live?"POST":"GET",undefined,"Could not run the roaming check"));
  }
  catch(e){setError(e instanceof Error?e.message:"Could not run the roaming check")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 const stale=(report?.stale_devices??[]).map(s=>s.captured_at?s.device_name+" (snapshot "+shortTime(s.captured_at)+")":s.device_name+" (no snapshot)");
 return <div className="table-card wifi-roaming">
  <div className="table-meta"><span>{report?.live?<>Read live from {report.live_devices} device{report.live_devices===1?"":"s"} at {report.checked_at?shortTime(report.checked_at):"just now"}; nothing was saved.</>:<>Uses each device's latest saved snapshot{report?.oldest_snapshot_at&&<>, the oldest from {shortTime(report.oldest_snapshot_at)}</>}</>}</span><button className="secondary" onClick={()=>void load(true)} disabled={loading}><RefreshCw size={14}/> {loading?"Checking…":"Check again"}</button></div>
=======
// Read-only roaming check. The report is loaded once by the Wi-Fi page so the Networks
// and Roaming tabs agree; "Check again" reads the live wireless configuration from every
// device, so it reflects a network changed since the last snapshot. Nothing is stored.
export default function WifiRoaming({report,error,loading,onRefresh}:{report:RoamingReport|null;error:string;loading:boolean;onRefresh:()=>void}){
 const stale=(report?.stale_devices??[]).map(s=>s.captured_at?s.device_name+" (snapshot "+new Date(s.captured_at).toLocaleString()+")":s.device_name+" (no snapshot)");
 return <div className="table-card wifi-roaming">
  <div className="table-meta"><span>{report?.live?<>Read live from {report.live_devices} device{report.live_devices===1?"":"s"} at {report.checked_at?new Date(report.checked_at).toLocaleString():"just now"}; nothing was saved.</>:<>Uses each device's latest saved snapshot{report?.oldest_snapshot_at&&<>, the oldest from {new Date(report.oldest_snapshot_at).toLocaleString()}</>}</>}</span><button className="secondary" onClick={onRefresh} disabled={loading}><RefreshCw size={14}/> {loading?"Checking…":"Check again"}</button></div>
>>>>>>> 95004f5 (UI: make the Wi-Fi page show networks first (review S5))
  {error&&<div className="error">{error}</div>}
  {report?.live&&stale.length>0?<div className="notice"><Info size={14}/> Could not read live: {stale.join(", ")}. Using the last saved snapshot where one exists.</div>:null}
  {report&&report.networks.length===0&&!loading&&<div className="notice">No Wi-Fi networks found yet. {report.live?"The devices returned no Wi-Fi configuration.":"Take a snapshot of each access point first."}</div>}
  {report?.networks.map(n=><div className="roaming-network" key={n.ssid}>
   <div className="roaming-head"><b>{n.ssid}</b>{n.uniform?<span className="status online"><CheckCircle2 size={14}/> Same everywhere</span>:<span className="status degraded"><AlertTriangle size={14}/> Differs</span>}</div>
   {(n.issues??[]).map(i=><div key={i.code} className={i.level==="problem"?"error":"notice"}>{i.level==="problem"?<AlertTriangle size={14}/>:<Info size={14}/>} {i.text}{fixHint[i.code]&&<small className="field-help"><b>What to do:</b> {fixHint[i.code]}</small>}</div>)}
   <details className="roaming-details"><summary>Per-access-point details (advanced)</summary><small>{(n.members??[]).map(m=>m.device_name+(m.band?" · "+(bandLabel[m.band]??m.band):"")+" · "+(m.encryption||"open")+(m.fast_roaming?" · 802.11r":"")).join("  |  ")}</small></details>
  </div>)}
 </div>;
}
