import { useCallback, useEffect, useState } from "react";
import { KeyRound, Trash2 } from "lucide-react";
import { apiJSON } from "../api";
import type { GuestPassKey } from "../types";
import { StatusPill } from "./ui";

// Lists the temporary guest pass keys (E3c) for the devices that carry a guest network and
// removes one now. No key material is shown here; keys are created through the API or bot.
// The API answers 404 while OPENMANAGE_GUEST_PASS_KEYS is off, so the section stays hidden.
export default function GuestPassKeys({devices}:{devices:{id:string;name:string}[]}){
 const ids=devices.map(d=>d.id).join();
 const [keys,setKeys]=useState<(GuestPassKey&{device:string})[]|null>(null),[off,setOff]=useState(false),[error,setError]=useState(""),[busy,setBusy]=useState("");
 const load=useCallback(async()=>{
  const out:(GuestPassKey&{device:string})[]=[];
  try{
   for(const d of devices){
    const r=await apiJSON<{keys:GuestPassKey[]}>("/api/devices/"+encodeURIComponent(d.id)+"/guest-pass-keys","GET",undefined,"Could not load guest pass keys");
    out.push(...r.keys.map(k=>({...k,device:d.name})));
   }
   setKeys(out);setError("");
  }catch(e){
   const m=e instanceof Error?e.message:"";
   if(m==="not found")setOff(true);else setError(m||"Could not load guest pass keys");
  }
 },[ids]);
 useEffect(()=>{setKeys(null);setOff(false);if(devices.length)void load()},[load]);
 async function remove(k:GuestPassKey){
  setBusy(k.id);setError("");
  try{await apiJSON("/api/devices/"+encodeURIComponent(k.device_id)+"/guest-pass-keys/"+encodeURIComponent(k.id),"DELETE",undefined,"Could not remove the guest pass");await load()}
  catch(e){setError(e instanceof Error?e.message:"Could not remove the guest pass")}
  finally{setBusy("")}
 }
 if(off||!devices.length)return null;
 return <div className="guest-pass-keys">
  <h3><KeyRound size={14}/> Guest pass keys</h3>
  <small>Temporary visitor keys on the guest network. Removing one stops new joins with it; a guest already connected may stay until they reconnect.</small>
  {error&&<div className="error">{error}</div>}
  {keys===null&&!error&&<small>Loading...</small>}
  {keys!==null&&keys.length===0&&<p className="guest-wifi-empty">No guest pass keys yet.</p>}
  {keys!==null&&keys.length>0&&<table><thead><tr><th>Network</th><th>Device</th><th>Created</th><th>Expires</th><th>Status</th><th/></tr></thead><tbody>
   {keys.map(k=><tr key={k.id}>
    <td>{k.ssid||"(no name)"}</td><td>{k.device}</td>
    <td>{new Date(k.created_at).toLocaleString()}{k.source!=="ui"?" · "+k.source:""}</td>
    <td>{new Date(k.expires_at).toLocaleString()}</td>
    <td><StatusPill tone={k.status==="active"?"ok":"warn"}>{k.status}</StatusPill></td>
    <td>{k.status==="active"&&<button className="secondary" disabled={busy!==""} onClick={()=>void remove(k)}><Trash2 size={14}/> {busy===k.id?"Removing...":"Remove now"}</button>}</td>
   </tr>)}
  </tbody></table>}
 </div>;
}
