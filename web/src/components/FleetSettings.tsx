import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, Info, Undo2 } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, SharedDriftEntry, SharedEntry, SharedKey, SharedResolution, SharedRun, SharedRunEntry } from "../types";
import TimezoneInput from "./TimezoneInput";
import WifiFleetSettings from "./WifiFleetSettings";
import { normalizeTimezone } from "../timezone";
import { useConfirm } from "./ui";

const statusText:Record<string,string>={ready:"Will change",unchanged:"Already matches",skipped:"Skipped",applied:"Done",failed:"Failed",rolled_back:"Rolled back",not_attempted:"Not changed",previewed:"Previewed",previewing:"Reading devices…",preparing:"Reading devices…",unreadable:"Could not be read",applying:"Applying…",partial:"Stopped part way",expired:"Expired",nothing_to_do:"Nothing to change"};
const val=(v:string|null)=>v===null?"(not set)":v===""?"(empty)":v.replace(/\n/g,", ");

function EntryCard({e}:{e:SharedRunEntry}){
 return <div className="roaming-network">
  <div className="roaming-head"><b>{e.device_name}</b><span className="status"><i/>{statusText[e.status]??e.status}</span></div>
  {e.reason&&<div className="notice"><Info size={14}/> {e.reason}</div>}
  {e.warnings?.map(w=><div className="notice" key={w}><AlertTriangle size={14}/> {w}</div>)}
  {!!e.items?.length&&<ul>{e.items.map(i=><li key={i.setting}>{i.label}: <span className="config-value">{val(i.before)}</span> → <span className="config-value">{i.after===null?"removed":val(i.after)}</span></li>)}</ul>}
  {e.detail&&<small>{e.detail}</small>}
 </div>;
}

// Admin-only: set a value once and apply it to every device that should follow it, access points
// first and the router last, one device at a time, with a backup and one-click undo.
export default function FleetSettings({devices,onChanged}:{devices:Device[];onChanged?:()=>void}){
 const [keys,setKeys]=useState<SharedKey[]>([]),[entries,setEntries]=useState<SharedEntry[]>([]),[runs,setRuns]=useState<SharedRun[]>([]),[drift,setDrift]=useState<SharedDriftEntry[]>([]),[resolutions,setResolutions]=useState<SharedResolution[]>([]);
 const [key,setKey]=useState(""),[scope,setScope]=useState("all"),[value,setValue]=useState("");
 const [preview,setPreview]=useState<SharedRun|null>(null),[previewId,setPreviewId]=useState<number|null>(null);
 const [busy,setBusy]=useState(false),[error,setError]=useState(""),[ack,setAck]=useState(false),[selected,setSelected]=useState<string[]>([]);
 const {confirm,dialog}=useConfirm();
  // A preview is tied to the device set it read. Changing the set must not leave an
  // Apply button for devices the person no longer has selected.
  useEffect(()=>{setPreview(null);setPreviewId(null);setAck(false)},[selected.join(",")]);
 const load=useCallback(async()=>{
  try{
   const s=await apiJSON<{entries:SharedEntry[];keys:SharedKey[];resolutions?:SharedResolution[]}>("/api/shared-settings","GET",undefined,"Could not load shared settings");
   setEntries(s.entries);setKeys(s.keys);setResolutions(s.resolutions??[]);setKey(k=>k||s.keys[0]?.key||"");
   setRuns(await apiJSON<SharedRun[]>("/api/shared-settings/runs","GET",undefined,"Could not load shared settings history"));
   const d=await apiJSON<{devices:SharedDriftEntry[]}>("/api/shared-settings/drift","GET",undefined,"Could not read shared-setting drift");
   setDrift(d.devices);
  }catch(e){setError(e instanceof Error?e.message:"Could not load shared settings")}
 },[]);
 useEffect(()=>{void load()},[load]);
 useEffect(()=>{setSelected(devices.map(d=>d.id))},[devices.map(d=>d.id).join()]);
 const running=runs.find(r=>r.status==="applying"||r.status==="preparing");
 const reading=runs.some(r=>r.status==="previewing"||r.status==="preparing");
 useEffect(()=>{
  if(!running&&!reading&&previewId===null)return;
  const t=setInterval(()=>void load(),3000);
  return()=>clearInterval(t);
 },[running?.id,reading,previewId,load]);
 useEffect(()=>{
  if(previewId===null)return;
  const r=runs.find(x=>x.id===previewId);
  if(!r||r.status==="previewing")return;
  setPreviewId(null);
  if(r.status==="failed")setError(r.detail||"Could not preview");else setPreview(r);
 },[runs,previewId]);
 const wasRunning=running?.id;
 useEffect(()=>{if(wasRunning===undefined)onChanged?.()},[wasRunning]);// eslint-disable-line react-hooks/exhaustive-deps

 const info=keys.find(k=>k.key===key);
 const isTimezone=info?.key==="system.timezone";
 const scopeBody=(s:string)=>s==="all"?{scope_kind:"all",scope_ref:""}:s==="router"||s==="ap"?{scope_kind:"role",scope_ref:s}:{scope_kind:"device",scope_ref:s};
 const scopeName=(e:SharedEntry)=>e.scope_kind==="all"?"All devices":e.scope_kind==="role"?(e.scope_ref==="router"?"Router":"Access points"):(devices.find(d=>d.id===e.scope_ref)?.name??"One device");
 const entryLabel=(e:SharedEntry)=>e.key.startsWith("wifi:")?"Wi-Fi management frame protection (802.11w)":(keys.find(k=>k.key===e.key)?.label??e.key);
 async function call(fn:()=>Promise<unknown>,fallback:string){
  setBusy(true);setError("");
  try{await fn();await load()}catch(e){setError(e instanceof Error?e.message:fallback)}finally{setBusy(false)}
 }
 const save=()=>call(async()=>{let next=value;if(isTimezone){const tz=normalizeTimezone(value);if(tz.error)throw Error(tz.error);next=tz.value}await apiJSON("/api/shared-settings","PUT",{key,...scopeBody(scope),value:next},"Could not save the setting");setValue("");setPreview(null)},"Could not save the setting");
 const remove=(e:SharedEntry)=>call(async()=>{await apiJSON("/api/shared-settings","DELETE",{key:e.key,scope_kind:e.scope_kind,scope_ref:e.scope_ref},"Could not remove the setting");setPreview(null)},"Could not remove the setting");
 const doPreview=(deviceID?:string)=>call(async()=>{setPreview(null);setAck(false);const ids=deviceID?[]:selected.length===devices.length?[]:selected;const r=await apiJSON<SharedRun>("/api/shared-settings/preview","POST",{device_id:deviceID??"",device_ids:ids},"Could not preview");setPreviewId(r.id)},"Could not preview");
 const doAdopt=(deviceID:string,key:string)=>call(async()=>{await apiJSON("/api/shared-settings/adopt","POST",{device_id:deviceID,key},"Could not adopt the device value");setPreview(null)},"Could not adopt the device value");
 const doApply=()=>call(async()=>{await apiJSON(`/api/shared-settings/runs/${preview?.id}/apply`,"POST",{acknowledge_disruption:ack},"Could not apply");setPreview(null);setAck(false)},"Could not apply");
 const doUndo=(id:number)=>call(()=>apiJSON(`/api/shared-settings/runs/${id}/undo`,"POST",{},"Could not undo"),"Could not undo");
 const blocked=!!preview&&preview.entries.some(e=>e.status==="unreadable");
 const canApply=!!preview&&preview.status==="previewed"&&!blocked&&preview.entries.some(e=>e.status==="ready")&&(!preview.disruptive||ack);
 const valueInput=!info?null:info.kind==="bool"
  ?<select aria-label="Value" className="secondary" value={value} onChange={e=>setValue(e.target.value)}><option value="">Choose…</option><option value="1">On</option><option value="0">Off</option></select>
  :info.kind==="list"?<textarea aria-label="Value" rows={3} value={value} placeholder="One per line" onChange={e=>setValue(e.target.value)}/>
  :isTimezone?<TimezoneInput value={value} onChange={setValue} disabled={busy}/>
  :<input aria-label="Value" value={value} onChange={e=>setValue(e.target.value)}/>;
 return <div className="ui-stack"><div className="table-card wifi-roaming">
  <div className="table-meta"><span>Set a value once and apply it to every device. The narrowest scope wins: one device, then access points or router, then all devices. Only safe settings (time zone and NTP) can be shared. Wi-Fi names and passwords are never touched.</span></div>
  {error&&<div className="error">{error}</div>}
  {drift.length>0&&<div className="roaming-network">
   <b>Drift from profile</b>
   <small>Compared with each device's latest saved snapshot. Adopt keeps this device's value as its own profile entry; Revert applies the profile again.</small>
   {drift.map(d=><div className="roaming-network" key={d.device_id}>
    <div className="roaming-head"><b>{d.device_name}</b><span className={"status "+(d.status==="in_sync"?"online":d.status==="drifted"?"degraded":"unknown")}><i/>{d.status==="in_sync"?"In sync":d.status==="drifted"?"Differs":d.status==="no_profile"?"No profile":d.status==="unreadable"?"Could not read":"No snapshot"}</span></div>
    {d.reason&&<div className="notice"><Info size={14}/> {d.reason}</div>}
    {d.items.filter(i=>i.current!==i.profile).length>0&&<ul>{d.items.filter(i=>i.current!==i.profile).map(i=><li key={i.key}>{i.label}: profile <span className="config-value">{val(i.profile)}</span>, device <span className="config-value">{val(i.current)}</span> <button className="secondary" disabled={busy||i.current===null} onClick={()=>void doAdopt(d.device_id,i.key)}>Adopt device value</button></li>)}</ul>}
    {d.status==="drifted"&&<div className="tools"><button className="secondary" disabled={busy||!!running||previewId!==null} onClick={()=>doPreview(d.device_id)}>Revert to profile</button></div>}
   </div>)}
  </div>}
  <div className="roaming-network">
   <div className="tools">
    <select aria-label="Setting" className="secondary" value={key} onChange={e=>setKey(e.target.value)} disabled={busy}>{keys.map(k=><option key={k.key} value={k.key}>{k.label}</option>)}</select>
    <select aria-label="Applies to" className="secondary" value={scope} onChange={e=>setScope(e.target.value)} disabled={busy}>
     <option value="all">All devices</option><option value="router">Router only</option><option value="ap">Access points only</option>
     {devices.map(d=><option key={d.id} value={d.id}>{d.name} only</option>)}
    </select>
    {valueInput}
    <button className="secondary" onClick={()=>void save()} disabled={busy||!key||value===""}>Save setting</button>
   </div>
   {info&&<small>{isTimezone?"POSIX TZ string, a common city such as Asia/Kolkata, or a UTC offset such as UTC+5:30.":info.help}</small>}
  </div>
  {entries.length>0&&<div className="roaming-network"><b>Shared settings</b>
   <ul>{entries.map(e=><li key={e.key+e.scope_kind+e.scope_ref}>{entryLabel(e)} ({scopeName(e)}): <span className="config-value">{val(e.value)}</span> <button className="secondary" onClick={async()=>{if(await confirm({title:"Remove setting?",body:"Remove the "+entryLabel(e)+" setting for "+scopeName(e)+"? Devices keep their current value.",confirmLabel:"Remove setting",danger:true}))void remove(e)}} disabled={busy}>Remove</button></li>)}</ul>
   {resolutions.length>0&&<details className="ui-check-list"><summary>Which value wins on each device</summary>
    <div className="table-scroll"><table><thead><tr><th>DEVICE</th><th>SETTING</th><th>VALUE</th><th>WHY</th></tr></thead><tbody>
     {resolutions.map(r=><tr key={r.device_id+r.key}><td>{r.device_name}</td><td>{r.label}</td><td className="config-value">{val(r.value)}</td><td>{r.reason}</td></tr>)}
    </tbody></table></div>
   </details>}
   <details className="ui-check-list"><summary>Devices ({selected.length} of {devices.length})</summary>
    <label><input type="checkbox" disabled={busy} checked={selected.length===devices.length} onChange={e=>setSelected(e.target.checked?devices.map(d=>d.id):[])}/> All devices</label>
    {devices.map(d=><label key={d.id}><input type="checkbox" disabled={busy} checked={selected.includes(d.id)} onChange={e=>setSelected(prev=>e.target.checked?[d.id,...prev.filter(x=>x!==d.id)]:prev.filter(x=>x!==d.id))}/> {d.name}</label>)}
   </details>
   <div className="tools"><button className="secondary" onClick={()=>void doPreview()} disabled={busy||!!running||previewId!==null||selected.length===0}>{previewId!==null?"Reading devices…":selected.length===devices.length?"Preview on all devices":"Preview on "+selected.length+" "+(selected.length===1?"device":"devices")}</button></div>
   <small>Preview reads each device and changes nothing. Devices are changed one at a time, access points first and the router last, each with an automatic 60 second rollback.</small>
  </div>}
  {preview&&<div className="roaming-network">
   <div className="roaming-head"><b>{preview.summary}</b></div>
   {preview.warnings.map(w=><div className="notice" key={w}><AlertTriangle size={14}/> {w}</div>)}
   {preview.entries.map(e=><EntryCard key={e.device_id} e={e}/>)}
   {preview.disruptive&&<label className="check"><input type="checkbox" checked={ack} onChange={e=>setAck(e.target.checked)}/> I understand the Wi-Fi radios restart briefly and clients reconnect.</label>}
   {canApply?<div className="tools"><button className="primary" onClick={()=>void doApply()} disabled={busy}>Apply to devices</button></div>
    :<div className="notice"><Info size={14}/> {blocked?"Some devices could not be read. Fix their connection and preview again; applying is blocked until then.":"Nothing to apply."}</div>}
  </div>}
  {runs.some(r=>!["previewed","expired","previewing","nothing_to_do"].includes(r.status))&&<div className="roaming-network">
   <b>History</b>
   {runs.filter(r=>!["previewed","expired","previewing","nothing_to_do"].includes(r.status)).map(r=><div className="roaming-network" key={r.id}>
    <div className="roaming-head"><b>{r.kind==="undo"?"Undo":"Apply"}</b><span className={"status "+(r.status==="applied"?"online":r.status==="applying"?"degraded":"offline")}><i/>{statusText[r.status]??r.status}</span><small>{new Date(r.finished_at??r.started_at??r.created_at).toLocaleString()}</small></div>
    {r.detail&&<small>{r.detail}</small>}
    {r.warnings.map(w=><div className="notice" key={w}><Info size={14}/> {w}</div>)}
    <details open={r.status==="applying"}><summary>Devices</summary>{r.entries.map(e=><EntryCard key={e.device_id} e={e}/>)}</details>
    {r.kind==="apply"&&r.can_undo&&<div className="tools"><button className="secondary" onClick={()=>void doUndo(r.id)} disabled={busy||!!running}><Undo2 size={14}/> Undo</button></div>}
    {r.kind==="apply"&&!r.can_undo&&r.undo_blocked_reason&&<small>{r.undo_blocked_reason}</small>}
   </div>)}
  </div>}
 {dialog}
 </div><WifiFleetSettings devices={devices} onChanged={onChanged}/></div>;
}
