import { useState } from "react";
import { apiFetch } from "../api";
import type { DhcpReservationRecord, IpamRouter } from "../types";

export type ReservationDraft={op:"add"|"edit"|"remove";deviceId:string;targetIP?:string;fromIP?:string;ip:string;name:string;macs:string};

const ackText="I understand this can move a connected device to a new address when it renews";

function Side({label,v}:{label:string;v:DhcpReservationRecord["old"]}){
 if(!v)return null;
 return <div><b>{label}</b><div><code>{v.ip}</code>{v.name&&<> · {v.name}</>}</div><div className="muted">{v.mac_hints.join(", ")}</div></div>;
}

// Add, edit or remove one DHCP reservation: preview, optional client-impact tickbox, apply.
// Administrators only (the parent does not render it for anyone else). Full MACs are never
// shown; a MAC typed here is sent once and not kept.
export default function IpamReservations({draft,routers,suggested,onChange,onClose,onDone}:{draft:ReservationDraft;routers:IpamRouter[];suggested?:string;onChange:(d:ReservationDraft)=>void;onClose:()=>void;onDone:()=>void}){
 const [record,setRecord]=useState<DhcpReservationRecord|null>(null),[impact,setImpact]=useState<string[]>([]),[ack,setAck]=useState(false),[dupName,setDupName]=useState(""),[dupAck,setDupAck]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState(""),[result,setResult]=useState<DhcpReservationRecord|null>(null);
 const set=(patch:Partial<ReservationDraft>)=>{onChange({...draft,...patch});setRecord(null);setImpact([]);setAck(false);setDupName("");setDupAck(false);setError("");setResult(null)};
 async function preview(acknowledge:boolean,dup=dupAck){
  setBusy(true);setError("");setRecord(null);setDupName("");
  const macs=draft.macs.split(/[\s,]+/).filter(Boolean);
  const body:Record<string,unknown>={op:draft.op,acknowledge_client_impact:acknowledge,acknowledge_duplicate_name:dup};
  if(draft.op!=="add")body.target_ip=draft.targetIP;
  if(draft.op!=="remove"){body.ip=draft.ip.trim();body.name=draft.name.trim();if(macs.length)body.macs=macs;else if(draft.fromIP)body.from_ip=draft.fromIP}
  try{
   const r=await apiFetch(`/api/devices/${draft.deviceId}/dhcp-reservations/preview`,"POST",body);
   const data=await r.json();
   if(r.status===409&&data.code==="client_impact_ack_required"){setImpact(data.client_impact??[]);setAck(false);return}
   if(r.status===409&&data.code==="duplicate_name_ack_required"){setDupName(data.error);setDupAck(false);return}
   if(!r.ok)throw Error(data.error||"Could not preview the change");
   setRecord(data as DhcpReservationRecord);setImpact((data as DhcpReservationRecord).client_impact);
  }catch(e){setError(e instanceof Error?e.message:"Could not preview the change")}
  finally{setBusy(false)}
 }
 async function apply(){
  if(!record)return;
  setBusy(true);setError("");
  try{
   const r=await apiFetch(`/api/dhcp-reservation-changes/${record.id}/apply`,"POST",{});
   const data=await r.json();
   if(!r.ok)throw Error(data.error||"Could not apply the change");
   setResult(data as DhcpReservationRecord);setRecord(null);onDone();
  }catch(e){setError(e instanceof Error?e.message:"Could not apply the change")}
  finally{setBusy(false)}
 }
 const title=draft.op==="add"?"Add reservation":draft.op==="edit"?"Edit reservation":"Remove reservation";
 const needsAck=impact.length>0;
 const canApply=record!==null&&(!needsAck||record.client_impact_acknowledged);
 return <div className="ipam-reservation">
  <div className="section-head"><div><h2>{title}</h2><p>Reservations are written to the router's DHCP settings with a 60 second rollback. Nothing happens until you press Apply.</p></div><button className="secondary" onClick={onClose} disabled={busy}>Close</button></div>
  {draft.op!=="remove"&&<div className="ipam-free">
   <select aria-label="Router" value={draft.deviceId} disabled={draft.op!=="add"} onChange={e=>set({deviceId:e.target.value})}>{routers.map(r=><option key={r.device_id} value={r.device_id}>{r.name}</option>)}</select>
   <input aria-label="IP address" placeholder="IP address" value={draft.ip} onChange={e=>set({ip:e.target.value})}/>
   {suggested&&draft.ip!==suggested&&<button className="secondary" type="button" onClick={()=>set({ip:suggested})}>Use suggested {suggested}</button>}
   <input aria-label="Name (optional)" placeholder="Name (optional)" value={draft.name} onChange={e=>set({name:e.target.value})}/>
   {draft.fromIP&&!draft.macs?<><span className="muted">MAC taken from the device at {draft.fromIP}</span>{error&&<button className="secondary" type="button" onClick={()=>set({fromIP:undefined})}>Type the MAC instead</button>}</>:<input aria-label="MAC address" placeholder={draft.op==="edit"?"MAC (blank keeps current)":"MAC address"} value={draft.macs} onChange={e=>set({macs:e.target.value})}/>}
  </div>}
  {draft.op==="remove"&&<p>Remove the reservation for <code>{draft.targetIP}</code>.</p>}
  <div className="tools"><button className="secondary" onClick={()=>void preview(false)} disabled={busy||(draft.op!=="remove"&&!draft.ip.trim())}>{busy&&!record?"Checking…":"Preview"}</button></div>
  {error&&<div className="error">{error}</div>}
  {dupName&&<div className="warning" style={{display:"block",margin:"12px 0"}}><b>Name already used</b><div>{dupName}.</div>
   <label className="settings-risk-ack"><input type="checkbox" checked={dupAck} disabled={busy} onChange={e=>{setDupAck(e.target.checked);if(e.target.checked)void preview(ack,true)}}/> Use this name anyway.</label></div>}
  {impact.length>0&&<div className="warning" style={{display:"block",margin:"12px 0"}}><b>This can move a connected device</b><ul>{impact.map(r=><li key={r}>{r}</li>)}</ul>
   <label className="settings-risk-ack"><input type="checkbox" checked={ack||(record?.client_impact_acknowledged??false)} disabled={busy||record!==null} onChange={e=>{setAck(e.target.checked);if(e.target.checked)void preview(true)}}/> {ackText}.</label></div>}
  {record&&<div className="ipam-diff">
   <div className="form-row"><Side label="Now" v={record.old}/><Side label="After" v={record.new}/></div>
   {record.warnings.map(w=><div className="warning" key={w} style={{margin:"8px 0"}}>{w}</div>)}
   <div className="tools" style={{marginTop:12}}><button className="primary" onClick={()=>void apply()} disabled={busy||!canApply}>{busy?"Applying…":"Apply"}</button><span className="muted">Preview expires {new Date(record.expires_at).toLocaleTimeString()}.</span></div>
  </div>}
  {result&&<div className={result.status==="applied"?"notice":"error"}><b>{result.status==="applied"?"Applied":result.status==="rolled_back"?"Rolled back":"Failed"}.</b> {result.detail}</div>}
 </div>;
}
