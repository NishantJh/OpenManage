import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { HAPlacement } from "../types";

const when=(s:string|null)=>s?new Date(s).toLocaleString([],{month:"short",day:"numeric",hour:"2-digit",minute:"2-digit"}):"never";
const path="/api/home-assistant/api";

// Administrator-only. Read-only link to the Home Assistant API: areas and devices are read, and
// Home Assistant devices with a room that are on Wi-Fi become fixed anchors for room placement.
// Nothing is written to Home Assistant. The token is write-only: erased from this form after
// saving, and the server only says whether it is set.
export default function HomeAssistantPlacement({onChanged}:{onChanged:()=>void}){
 const [s,setS]=useState<HAPlacement|null>(null),[error,setError]=useState(""),[busy,setBusy]=useState(""),[notice,setNotice]=useState("");
 const [form,setForm]=useState({enabled:false,url:"",ca_pem:"",token:"",clear:false});
 function fill(v:HAPlacement){setS(v);setForm({enabled:!!v.enabled,url:v.url??"",ca_pem:v.ca_pem??"",token:"",clear:false})}
 async function run(key:string,fn:()=>Promise<HAPlacement>,ok:string,fallback:string,keepDraft=false){
  setBusy(key);setError("");setNotice("");
  try{const v=await fn();if(keepDraft)setS(v);else fill(v);if(ok)setNotice(ok);onChanged()}catch(e){setError(e instanceof Error?e.message:fallback);if(!keepDraft)setForm(f=>({...f,token:""}))}finally{setBusy("")}
 }
 useEffect(()=>{void run("load",()=>apiJSON<HAPlacement>(path,"GET",undefined,"Could not load the Home Assistant placement settings"),"","Could not load the Home Assistant placement settings")},[]);
 function save(e:FormEvent){
  e.preventDefault();
  const body:Record<string,unknown>={enabled:form.enabled,url:form.url.trim(),ca_pem:form.ca_pem};
  if(form.clear)body.clear_token=true;else if(form.token!=="")body.token=form.token;
  void run("save",()=>apiJSON<HAPlacement>(path,"PUT",body,"Could not save the settings"),"Saved.","Could not save the settings");
 }
 const sync=()=>void run("sync",()=>apiJSON<HAPlacement>(path+"/sync","POST",{},"Could not read Home Assistant"),"","Could not read Home Assistant",true);
 const mapArea=(id:string,room:string)=>void run("area",()=>apiJSON<HAPlacement>(path+"/areas/"+encodeURIComponent(id),"PUT",{room_id:room},"Could not save the mapping"),"","Could not save the mapping",true);
 const exclude=(id:string,excluded:boolean)=>void run("anchor",()=>apiJSON<HAPlacement>(path+"/anchors/"+id,"PUT",{excluded},"Could not save the change"),"","Could not save the change",true);
 const set=(k:string)=>(e:{target:{value:string}})=>setForm(f=>({...f,[k]:e.target.value}));
 const areaName=new Map((s?.areas??[]).map(a=>[a.area_id,a.name]));
 return <form className="table-card settings-form" onSubmit={save}>
  <details className="ha-guide" open={!s?.token_set}>
   <summary>How to connect Home Assistant (3 steps)</summary>
   <ol>
    <li>In Home Assistant, click your profile picture, then <b>Security</b>, then <b>Long-lived access tokens</b>, and create a token named <code>OpenManage</code>.</li>
    <li>Copy it immediately (Home Assistant shows it once). Paste it below with your Home Assistant address, then press <b>Save</b>.</li>
    <li>Press <b>Read areas now</b>, then match each Home Assistant area to a room on your floor plan.</li>
   </ol>
   <small>The token belongs to the user who created it. Use an administrator account so OpenManage can list areas and devices. Need help? <a href="https://www.home-assistant.io/docs/authentication/" target="_blank" rel="noopener noreferrer">Home Assistant authentication guide</a>.</small>
  </details>
  <div className="table-meta"><span>Read-only: OpenManage reads your Home Assistant areas and devices and never writes to it. A device on Wi-Fi that has an area (a smart plug, a TV) trains that room by itself, so you do not have to walk around. Needs device tracking turned on and rooms on the floor plan.</span></div>
  {error&&<div className="error">{error}</div>}{notice&&<div className="notice">{notice}</div>}
  {s&&s.status!==""&&<div className={s.status==="ok"?"notice":"error"} role="status">{s.status==="ok"?"Last read worked":"Last read failed"}: {s.message} <small>(last success {when(s.last_sync_at)})</small></div>}
  <label><input type="checkbox" checked={form.enabled} onChange={e=>setForm(f=>({...f,enabled:e.target.checked}))}/> Use Home Assistant devices to place Wi-Fi devices in rooms</label>
  <div className="form-grid">
   <label>Home Assistant address<input aria-label="Home Assistant address" value={form.url} onChange={set("url")} placeholder="http://192.168.1.11:8123" maxLength={300}/></label>
   {/^http:/i.test(form.url.trim())&&<small className="field-help">Not encrypted: the access token crosses your network in plain text. Use https if Home Assistant offers it.</small>}
   <label><span>Access token{s?.token_set&&<small> (set)</small>}</span><input aria-label="Home Assistant access token" type="password" autoComplete="new-password" value={form.token} onChange={set("token")} placeholder={s?.token_set?"leave empty to keep":"long-lived access token"} disabled={form.clear}/></label>
  </div>
  {s?.token_set&&<label><input type="checkbox" checked={form.clear} onChange={e=>setForm(f=>({...f,clear:e.target.checked}))}/> Remove the saved token</label>}
  {form.url.trim().startsWith("http://")&&<div className="notice">Without https the token crosses your network in clear text. Use it only on a trusted network.</div>}
  <details><summary>Private CA certificate (optional)</summary>
   <textarea aria-label="Home Assistant CA certificate" rows={4} value={form.ca_pem} onChange={set("ca_pem")} placeholder="-----BEGIN CERTIFICATE-----" spellCheck={false}/>
   <small>For an https address whose certificate comes from your own authority. Certificates are always checked.</small></details>
  <div className="row-actions"><button type="submit" disabled={busy!==""}>Save</button>
   <button type="button" className="secondary" disabled={busy!==""||!s?.url||!s?.token_set} onClick={sync}><RefreshCw size={14}/> Read areas now</button></div>
  <p className="field-help">Create the token in Home Assistant under your profile, Security, Long-lived access tokens. It must belong to an administrator, because only administrators can list areas and devices. Areas and devices are read again about every hour.</p>
  {s&&(s.areas??[]).length>0&&<>
   <h3 className="ha-block-title">Match Home Assistant areas to rooms</h3>
   <p className="ha-block-help">Pick the floor plan room for each Home Assistant area. Devices in a matched area that OpenManage also sees on Wi-Fi train that room's Wi-Fi signature. Areas left on <b>Not used</b> are ignored.</p>
   {(s.rooms??[]).length===0&&<p className="ha-block-help">Add rooms to the floor plan first.</p>}
   <ul className="fp-cal-list">{(s.areas??[]).map(a=><li key={a.area_id}><span>{a.name}</span><small>{a.devices} device{a.devices===1?"":"s"}</small>
    <select className="secondary" aria-label={"Room for "+a.name} disabled={busy!==""} value={a.room_id??""} onChange={e=>mapArea(a.area_id,e.target.value)}><option value="">Not used</option>{(s.rooms??[]).map(r=><option key={r.id} value={r.id}>{r.name}</option>)}</select></li>)}</ul></>}
  {s&&(s.anchors??[]).length>0&&<>
   <h3 className="ha-block-title">Devices used to train rooms</h3>
   <p className="ha-block-help">These Home Assistant devices can train a room. Only ones OpenManage also sees on Wi-Fi are used. Untick a device that moves around, such as a phone or a laptop.</p>
   <ul className="fp-cal-list">{(s.anchors??[]).map(n=><li key={n.id}><label><input type="checkbox" disabled={busy!==""} checked={!n.excluded} onChange={e=>exclude(n.id,!e.target.checked)}/> {n.name}</label><small>{areaName.get(n.area_id)??""}{n.matched?"":" · not seen on Wi-Fi"}</small></li>)}</ul></>}
 </form>;
}
