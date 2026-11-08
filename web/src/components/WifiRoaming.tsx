import { useEffect, useState } from "react";
import { CheckCircle2, AlertTriangle, Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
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

// Read-only roaming check: compares the Wi-Fi setup across access points from their latest
// stored snapshots. Self-contained so it can sit on any page; it changes nothing.
export default function WifiRoaming(){
 const [report,setReport]=useState<RoamingReport|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true);
 async function load(){
  setLoading(true);setError("");
  try{setReport(await apiJSON<RoamingReport>("/api/wifi/roaming-check","GET",undefined,"Could not run the roaming check"))}
  catch(e){setError(e instanceof Error?e.message:"Could not run the roaming check")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 return <div className="table-card wifi-roaming">
  <div className="table-meta"><span>Uses each device's latest saved snapshot{report?.oldest_snapshot_at&&<>, the oldest from {new Date(report.oldest_snapshot_at).toLocaleString()}</>}</span><button className="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14}/> Check again</button></div>
  {error&&<div className="error">{error}</div>}
  {report&&report.networks.length===0&&!loading&&<div className="notice">No Wi-Fi networks found yet. Take a snapshot of each access point first.</div>}
  {report?.devices_without_snapshot.length?<div className="notice">No snapshot yet for: {report.devices_without_snapshot.join(", ")}.</div>:null}
  {report?.networks.map(n=><div className="roaming-network" key={n.ssid}>
   <div className="roaming-head"><b>{n.ssid}</b>{n.uniform?<span className="status online"><CheckCircle2 size={14}/> Same everywhere</span>:<span className="status degraded"><AlertTriangle size={14}/> Differs</span>}</div>
   {(n.issues??[]).map(i=><div key={i.code} className={i.level==="problem"?"error":"notice"}>{i.level==="problem"?<AlertTriangle size={14}/>:<Info size={14}/>} {i.text}{fixHint[i.code]&&<small className="field-help"><b>What to do:</b> {fixHint[i.code]}</small>}</div>)}
   <details className="roaming-details"><summary>Per-access-point details (advanced)</summary><small>{(n.members??[]).map(m=>m.device_name+(m.band?" · "+(bandLabel[m.band]??m.band):"")+" · "+(m.encryption||"open")+(m.fast_roaming?" · 802.11r":"")).join("  |  ")}</small></details>
  </div>)}
 </div>;
}
