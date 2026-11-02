import { useEffect, useState } from "react";
import { CheckCircle2, AlertTriangle, Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { RoamingReport } from "../types";

const bandLabel:Record<string,string>={"2g":"2.4 GHz","5g":"5 GHz","6g":"6 GHz"};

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
  <div className="table-meta"><span>Roaming check</span><button className="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14}/> Check again</button></div>
  <p className="field-help">For roaming, every access point and radio should offer the same network with the same security. This uses each device's latest saved snapshot and changes nothing.{report?.oldest_snapshot_at&&<> Oldest snapshot: {new Date(report.oldest_snapshot_at).toLocaleString()}.</>}</p>
  {error&&<div className="error">{error}</div>}
  {report&&report.networks.length===0&&!loading&&<div className="notice">No Wi-Fi networks found yet. Take a snapshot of each access point first.</div>}
  {report?.devices_without_snapshot.length?<div className="notice">No snapshot yet for: {report.devices_without_snapshot.join(", ")}.</div>:null}
  {report?.networks.map(n=><div className="roaming-network" key={n.ssid}>
   <div className="roaming-head"><b>{n.ssid}</b>{n.uniform?<span className="status online"><CheckCircle2 size={14}/> Same everywhere</span>:<span className="status degraded"><AlertTriangle size={14}/> Differs</span>}</div>
   {n.issues.map(i=><div key={i.code} className={i.level==="problem"?"error":"notice"}>{i.level==="problem"?<AlertTriangle size={14}/>:<Info size={14}/>} {i.text}</div>)}
   <small>{n.members.map(m=>m.device_name+(m.band?" · "+(bandLabel[m.band]??m.band):"")+" · "+(m.encryption||"open")+(m.fast_roaming?" · 802.11r":"")).join("  |  ")}</small>
  </div>)}
 </div>;
}
