import { useCallback, useEffect, useState } from "react";
import { LockKeyhole, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, SharedWifiDriftItem, SharedWifiProfile, SharedWifiRun } from "../types";
import { Card, useConfirm } from "./ui";

const bandLabel:Record<string,string>={"2g":"2.4 GHz","5g":"5 GHz","6g":"6 GHz"};
const statusText:Record<string,string>={previewing:"Reading devices",previewed:"Previewed",applying:"Applying",applied:"Done",partial:"Stopped part way",failed:"Failed",expired:"Expired",ready:"Will change",skipped:"Skipped",not_attempted:"Not changed",in_sync:"In sync",drifted:"Differs",no_snapshot:"No snapshot"};

export default function SharedWifiSettings({devices,onChanged}:{devices:Device[];onChanged?:()=>void}){
 const [profiles,setProfiles]=useState<SharedWifiProfile[]>([]),[runs,setRuns]=useState<SharedWifiRun[]>([]),[drift,setDrift]=useState<SharedWifiDriftItem[]>([]);
 const [ssid,setSsid]=useState(""),[band,setBand]=useState("5g"),[encryption,setEncryption]=useState("psk2"),[passphrase,setPassphrase]=useState(""),[scope,setScope]=useState("all");
 const [preview,setPreview]=useState<SharedWifiRun|null>(null),[ack,setAck]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const {confirm,dialog}=useConfirm();
 const load=useCallback(async()=>{
  try{
   const [p,rs,d]=await Promise.all([
    apiJSON<{profiles:SharedWifiProfile[]}>("/api/shared-wifi","GET",undefined,"Could not load shared Wi-Fi networks"),
    apiJSON<SharedWifiRun[]>("/api/shared-wifi/runs","GET",undefined,"Could not load shared Wi-Fi history"),
    apiJSON<{devices:SharedWifiDriftItem[]}>("/api/shared-wifi/drift","GET",undefined,"Could not read shared Wi-Fi drift"),
   ]);
   setProfiles(p.profiles);setRuns(rs);setDrift(d.devices);
  }catch(e){setError(e instanceof Error?e.message:"Could not load shared Wi-Fi settings")}
 },[]);
 useEffect(()=>{void load()},[load]);
const refreshRuns=useCallback(async()=>{
  try{const rs=await apiJSON<SharedWifiRun[]>("/api/shared-wifi/runs","GET",undefined,"Could not load shared Wi-Fi history");setRuns(rs);return rs}
  catch(e){setError(e instanceof Error?e.message:"Could not load shared Wi-Fi history");return [] as SharedWifiRun[]}
 },[]);
 useEffect(()=>{
  if(!runs.some(r=>r.status==="applying"))return;
  const t=setInterval(()=>{
   void refreshRuns().then(rs=>{if(!rs.some(r=>r.status==="applying"))void load()});
  },3000);
  return()=>clearInterval(t);
 },[runs.map(r=>r.status).join(),refreshRuns,load]);
 const known=profiles.some(p=>p.ssid===ssid.trim()&&p.band===band&&p.has_secret);
 const needsPassphrase=scope==="all"||!known;
 const scopeBody=(s:string)=>s==="all"?{scope_kind:"all",scope_ref:""}:s==="router"||s==="ap"?{scope_kind:"role",scope_ref:s}:{scope_kind:"device",scope_ref:s};
 const scopeName=(p:SharedWifiProfile)=>p.scope_kind==="all"?"All devices":p.scope_kind==="role"?(p.scope_ref==="router"?"Router":"Access points"):(devices.find(d=>d.id===p.scope_ref)?.name??"One device");
 async function call(fn:()=>Promise<unknown>,fallback:string){setBusy(true);setError("");try{await fn();await load();onChanged?.()}catch(e){setError(e instanceof Error?e.message:fallback)}finally{setBusy(false)}}
 const save=()=>call(async()=>{await apiJSON("/api/shared-wifi","PUT",{ssid,band,encryption,passphrase,...scopeBody(scope)},"Could not save the shared Wi-Fi network");setPassphrase("");setPreview(null)},"Could not save the shared Wi-Fi network");
 const remove=(p:SharedWifiProfile)=>call(()=>apiJSON("/api/shared-wifi","DELETE",{key:p.key,scope_kind:p.scope_kind,scope_ref:p.scope_ref},"Could not remove the shared Wi-Fi network"),"Could not remove the shared Wi-Fi network");
 async function doPreview(key:string){
  setBusy(true);setError("");setPreview(null);setAck(false);
  try{
   const started=await apiJSON<SharedWifiRun>("/api/shared-wifi/preview","POST",{key},"Could not preview the shared Wi-Fi network");
   let run=started;
   if(started.status==="previewing"){
    const sleep=(ms:number)=>new Promise(res=>setTimeout(res,ms));
    for(let i=0;i<40&&run.status==="previewing";i++){await sleep(1500);run=(await refreshRuns()).find(r=>r.id===started.id)??run}
    if(run.status==="previewing")throw Error("The preview is still reading devices. Check History in a moment.");
   }
   if(run.status==="failed")throw Error(run.detail||"The preview could not read every device");
   setPreview(run);await load();
  }catch(e){setError(e instanceof Error?e.message:"Could not preview the shared Wi-Fi network")}finally{setBusy(false)}
 }
 async function doApply(){if(!preview)return;setBusy(true);setError("");try{await apiJSON("/api/shared-wifi/runs/"+preview.id+"/apply","POST",{acknowledge_disconnect:ack},"Could not apply the shared Wi-Fi network");setPreview(null);setAck(false);await load()}catch(e){setError(e instanceof Error?e.message:"Could not apply the shared Wi-Fi network")}finally{setBusy(false)}}
 return <Card icon={<Wifi size={16}/>} tone="violet" title="Shared Wi-Fi network" subtitle="One SSID and passphrase across every device that carries it. The passphrase is sealed and never returned.">
  {error&&<div className="error">{error}</div>}
  <div className="tools" style={{flexWrap:"wrap"}}>
   <input aria-label="SSID" placeholder="SSID" value={ssid} maxLength={32} onChange={e=>setSsid(e.target.value)} disabled={busy}/>
   <select aria-label="Band" className="secondary" value={band} onChange={e=>setBand(e.target.value)} disabled={busy}><option value="2g">2.4 GHz</option><option value="5g">5 GHz</option><option value="6g">6 GHz</option></select>
   <select aria-label="Encryption" className="secondary" value={encryption} onChange={e=>setEncryption(e.target.value)} disabled={busy}><option value="psk2">WPA2-PSK</option><option value="sae">WPA3-SAE</option><option value="sae-mixed">WPA2/WPA3 mixed</option></select>
   <input aria-label="Passphrase" type="password" autoComplete="new-password" placeholder={needsPassphrase?"Passphrase":"Blank keeps the saved passphrase"} value={passphrase} maxLength={63} onChange={e=>setPassphrase(e.target.value)} disabled={busy}/>
   <select aria-label="Applies to" className="secondary" value={scope} onChange={e=>setScope(e.target.value)} disabled={busy}><option value="all">All devices</option><option value="router">Router only</option><option value="ap">Access points only</option>{devices.map(d=><option key={d.id} value={d.id}>{d.name} only</option>)}</select>
   <button className="secondary" onClick={()=>void save()} disabled={busy||ssid===""||(needsPassphrase&&passphrase.length<8)}>Save network</button>
  </div>
  <small><LockKeyhole size={12}/> 8 to 63 printable characters. The passphrase is never shown again; change it on the all-devices entry. A router- or device-scoped entry can reuse the saved passphrase.</small>
  {profiles.length>0&&<ul>{profiles.map(p=><li key={p.key+p.scope_kind+p.scope_ref}>{p.ssid} ({bandLabel[p.band]}) · {p.encryption} · {scopeName(p)} <button className="secondary" disabled={busy} onClick={()=>void doPreview(p.key)}>Preview</button> <button className="secondary" disabled={busy} onClick={async()=>{if(await confirm({title:"Remove shared network?",body:"Remove "+p.ssid+" ("+bandLabel[p.band]+") for "+scopeName(p)+"? The saved passphrase is erased and cannot be recovered.",confirmLabel:"Remove network",danger:true}))void remove(p)}}>Remove</button></li>)}</ul>}
  {preview&&<div className="roaming-network">
   <div className="roaming-head"><b>{preview.status==="previewed"?"Preview":statusText[preview.status]??preview.status}</b></div>
   {preview.warnings.map(w=><div className="notice" key={w}>{w}</div>)}
   <ul>{preview.entries.map(e=><li key={e.device_id}>{e.device_name}: {statusText[e.status]??e.status}{e.reason?" — "+e.reason:""}</li>)}</ul>
   <label className="check"><input type="checkbox" checked={ack} onChange={e=>setAck(e.target.checked)}/> I understand these networks restart briefly and their clients disconnect.</label>
   <div className="tools"><button className="primary" onClick={()=>void doApply()} disabled={busy||!ack||!preview.entries.some(e=>e.status==="ready")}>Apply to devices</button></div>
  </div>}
  {drift.length>0&&<details className="ui-check-list" open><summary>Passphrase drift</summary><div className="table-scroll"><table><thead><tr><th>DEVICE</th><th>NETWORK</th><th>STATUS</th><th></th></tr></thead><tbody>
   {drift.map(d=><tr key={d.key+d.device_id}><td>{d.device_name}</td><td>{d.ssid} ({bandLabel[d.band]})</td><td>{statusText[d.status]??d.status}{d.reason?" — "+d.reason:""}</td><td>{d.status==="drifted"&&<button className="secondary" title="This preview covers every device carrying the network" onClick={()=>void doPreview(d.key)}>Preview correction</button>}</td></tr>)}
  </tbody></table></div></details>}
  {runs.length>0&&<details className="ui-check-list"><summary>History</summary><ul>{runs.slice(0,10).map(r=><li key={r.id}>#{r.id} · {statusText[r.status]??r.status} · {new Date(r.created_at).toLocaleString()}{r.detail?" — "+r.detail:""}</li>)}</ul></details>}
  {dialog}
 </Card>;
}
