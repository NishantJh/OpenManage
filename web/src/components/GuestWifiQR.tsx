import { useEffect, useState } from "react";
import { QrCode, EyeOff, AlertTriangle } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { Device, GuestWifiAP, GuestWifiList } from "../types";

// Shows a join-Wi-Fi QR for an existing guest network, from the device's latest stored
// snapshot. Nothing is sent to the device. The image is held only as a blob URL in memory
// while shown; the passphrase is inside the image and is never displayed as text.
export default function GuestWifiQR({devices}:{devices:Device[]}){
 const [deviceID,setDeviceID]=useState(""),[list,setList]=useState<GuestWifiList|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(false);
 const [shown,setShown]=useState<{section:string;url:string}|null>(null),[busy,setBusy]=useState("");
 const choices=devices.filter(d=>d.has_key);

 function hide(){setShown(null)}
 // Revoke the blob URL whenever it is replaced, hidden, or the panel unmounts.
 useEffect(()=>{const url=shown?.url;return()=>{if(url)URL.revokeObjectURL(url)}},[shown]);

 async function pick(id:string){
  hide();setDeviceID(id);setList(null);setError("");
  if(!id)return;
  setLoading(true);
  try{setList(await apiJSON<GuestWifiList>("/api/devices/"+encodeURIComponent(id)+"/guest-wifi","GET",undefined,"Could not load guest networks"))}
  catch(e){setError(e instanceof Error?e.message:"Could not load guest networks")}
  finally{setLoading(false)}
 }
 async function show(ap:GuestWifiAP){
  hide();setBusy(ap.section);setError("");
  try{
   const r=await apiFetch("/api/devices/"+encodeURIComponent(deviceID)+"/guest-wifi/"+encodeURIComponent(ap.section)+"/qr.svg");
   if(!r.ok){let m="Could not make the QR code";try{m=(await r.json()).error||m}catch{/* keep default */}throw Error(m)}
   const blob=await r.blob();
   setShown({section:ap.section,url:URL.createObjectURL(blob)});
  }catch(e){setError(e instanceof Error?e.message:"Could not make the QR code")}
  finally{setBusy("")}
 }
 return <div className="table-card guest-wifi-qr">
  <div className="table-meta"><span>Pick a device, then show the code for one of its guest networks.</span></div>
  <div className="notice"><AlertTriangle size={14}/> Anyone who scans this code gets the Wi-Fi password.</div>
  <label>Device <select value={deviceID} onChange={e=>void pick(e.target.value)}><option value="">Choose a device</option>{choices.map(d=><option key={d.id} value={d.id}>{d.name}</option>)}</select></label>
  {error&&<div className="error">{error}</div>}
  {loading&&<small>Loading...</small>}
  {list&&<>
   <small>Built from the latest stored snapshot{list.snapshot_captured_at&&<> ({new Date(list.snapshot_captured_at).toLocaleString()})</>}, not read from the device now. If the guest Wi-Fi changed since, capture a new snapshot first.</small>
   {list.note&&<div className="notice">{list.note}</div>}
   {list.networks.map(ap=><div className="roaming-network" key={ap.section}>
    <div className="roaming-head"><b>{ap.ssid||"(no name)"}</b><small>{ap.network} · {ap.security}{ap.hidden?" · hidden":""}{ap.disabled?" · turned off":""}</small></div>
    {ap.qr_supported
     ?(shown?.section===ap.section
       ?<div><img src={shown.url} alt={"Wi-Fi QR code for "+ap.ssid} width={256} height={256}/><div><button className="secondary" onClick={hide}><EyeOff size={14}/> Hide QR</button></div></div>
       :<button disabled={busy!==""} onClick={()=>void show(ap)}><QrCode size={14}/> {busy===ap.section?"Making...":"Show QR"}</button>)
     :<div className="notice">{ap.qr_unsupported_reason||"A QR code is not available for this network."}</div>}
   </div>)}
  </>}
 </div>;
}
