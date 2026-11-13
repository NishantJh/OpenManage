import { timeAgo, useConfirm } from "./ui";
import { useEffect, useState } from "react";
import { apiFetch, apiJSON } from "../api";
import type { ChatDestination, IpamAddress, IpamPlan, IpamPlanAuto, IpamPlanAutoChange, IpamPlanAutoRule, IpamRouter } from "../types";
import type { ReservationDraft } from "./IpamReservations";

// Address plan, Ask mode: ranges by role, and proposed reservations for tagged devices.
// A proposal changes nothing by itself. "Review" opens the normal reservation form, which
// previews the change and asks for the client-impact tickbox when a device would move.
export default function IpamPlanPanel({plan,routers,addresses,isAdmin,onDraft,onChanged}:{plan:IpamPlan|null;routers:IpamRouter[];addresses:IpamAddress[];isAdmin:boolean;onDraft:(d:ReservationDraft)=>void;onChanged:()=>void}){
 const [dev,setDev]=useState(""),[name,setName]=useState(""),[start,setStart]=useState(""),[end,setEnd]=useState(""),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const {confirm,dialog}=useConfirm();
 const device=dev||routers[0]?.device_id||"";
 async function save(){
  setBusy(true);setError("");
  try{
   await apiJSON(`/api/devices/${device}/ipam-plan/roles/${encodeURIComponent(name.trim().toLowerCase())}`,"PUT",{start:start.trim(),end:end.trim()},"Could not save the role");
   setName("");setStart("");setEnd("");onChanged();
  }catch(e){setError(e instanceof Error?e.message:"Could not save the role")}
  finally{setBusy(false)}
 }
 async function remove(d:string,n:string){
  setBusy(true);setError("");
  try{
   const r=await apiFetch(`/api/devices/${d}/ipam-plan/roles/${encodeURIComponent(n)}`,"DELETE");
   if(!r.ok)throw Error((await r.json().catch(()=>({}))).error||"Could not remove the role");
   onChanged();
  }catch(e){setError(e instanceof Error?e.message:"Could not remove the role")}
  finally{setBusy(false)}
 }
 const roles=plan?.roles??[],proposals=plan?.proposals??[];
 const hostname=(ip:string)=>addresses.find(a=>a.ip===ip)?.hostname??"";
 return <div className="ipam-plan">
  <div className="section-head" style={{marginTop:24}}><div><h2>Address plan</h2><p>Name a range for each kind of device, then tag devices in the address list. OpenManage proposes an address in the range. Nothing changes until you review and apply each one.</p></div></div>
  {error&&<div className="error">{error}</div>}
  <div className="table-card table-scroll"><table><thead><tr><th>ROLE</th><th>ROUTER</th><th>RANGE</th><th>TAGGED NOW</th>{isAdmin&&<th><span className="sr-only">Actions</span></th>}</tr></thead><tbody>
   {roles.map(r=><tr key={r.device_id+r.name}><td>{r.name}</td><td>{r.device_name}</td><td><code>{r.start} – {r.end}</code></td><td>{r.clients}</td>{isAdmin&&<td><button className="secondary" disabled={busy} onClick={async()=>{if(await confirm({title:"Remove role?",body:"Remove "+r.name+" on "+r.device_name+" ("+r.start+" – "+r.end+")? The range is deleted; tagged devices keep their tags.",confirmLabel:"Remove role",danger:true}))void remove(r.device_id,r.name)}}>Remove role</button></td>}</tr>)}
   {roles.length===0&&<tr><td colSpan={isAdmin?5:4} className="muted">No roles yet.</td></tr>}
  </tbody></table></div>
  {isAdmin&&routers.length>0&&<div className="ipam-free" style={{marginTop:8}}>
   {routers.length>1&&<select aria-label="Router" value={device} onChange={e=>setDev(e.target.value)}>{routers.map(r=><option key={r.device_id} value={r.device_id}>{r.name}</option>)}</select>}
   <input aria-label="Role name" placeholder="Role (servers)" maxLength={24} value={name} onChange={e=>setName(e.target.value)}/>
   <input aria-label="Range start" placeholder="Start (192.168.1.21)" value={start} onChange={e=>setStart(e.target.value)}/>
   <input aria-label="Range end" placeholder="End (192.168.1.50)" value={end} onChange={e=>setEnd(e.target.value)}/>
   <button className="secondary" disabled={busy||!name.trim()||!start.trim()||!end.trim()} onClick={()=>void save()}>Save role</button>
  </div>}
  <p className="field-help">A range must sit outside the DHCP pool and may not overlap another role.</p>
  {proposals.length>0&&<><div className="section-head" style={{marginTop:16}}><div><h3>Proposed reservations</h3><p>For tagged devices that have no reservation. A device already inside its range keeps its address.</p></div></div>
   <div className="table-card table-scroll"><table><thead><tr><th>DEVICE</th><th>ROLE</th><th>NOW</th><th>PROPOSED</th>{isAdmin&&<th><span className="sr-only">Actions</span></th>}</tr></thead><tbody>
    {proposals.map(p=><tr key={p.device_id+p.current_ip}>
     <td>{hostname(p.current_ip)||<span className="muted">no name</span>} <code>{p.mac_hint}</code></td><td>{p.role}</td><td><code>{p.current_ip}</code></td>
     <td>{p.ip?<><code>{p.ip}</code>{p.moves&&<span className="ipam-source" title="The device would get a new address when it renews. You are asked to confirm.">Moves device</span>}</>:<span className="muted">{p.reason}</span>}</td>
     {isAdmin&&<td>{p.ip&&<button className="secondary" onClick={()=>onDraft({op:"add",deviceId:p.device_id,fromIP:p.current_ip,ip:p.ip,name:hostname(p.current_ip),macs:""})}>Review reservation</button>}</td>}</tr>)}
   </tbody></table></div></>}
 {dialog}
 </div>;
}

// Auto mode (I5): a per-router opt-in that reserves a tagged client's current address when it
// is already inside the role range. A proposal that would move the client is never taken.
function AutoRuleCard({rule,destinations,dailyCap,onSaved}:{rule:IpamPlanAutoRule;destinations:ChatDestination[];dailyCap:number;onSaved:()=>void}){
 const [enabled,setEnabled]=useState(rule.enabled),[dest,setDest]=useState(rule.notify_destination_id??""),[busy,setBusy]=useState(false),[error,setError]=useState(""),[saved,setSaved]=useState(false);
 useEffect(()=>{setEnabled(rule.enabled);setDest(rule.notify_destination_id??"")},[rule]);
 async function save(){
  setBusy(true);setError("");setSaved(false);
  try{await apiJSON(`/api/devices/${rule.device_id}/ipam-plan/auto`,"PUT",{enabled,notify_destination_id:dest||null},"Could not save automatic reservations");setSaved(true);onSaved()}
  catch(e){setError(e instanceof Error?e.message:"Could not save automatic reservations")}
  finally{setBusy(false)}
 }
 return <div className="ipam-auto-rule table-card" style={{padding:16,marginBottom:12}}>
  <div className="section-head" style={{marginBottom:8}}><div><h3 style={{margin:0}}>{rule.name}</h3><p>{rule.enabled?"Automatic reservations are ON":"Automatic reservations are off"}</p></div></div>
  <label className="settings-risk-ack" style={{display:"block",marginBottom:10}}><input type="checkbox" checked={enabled} disabled={busy} onChange={e=>setEnabled(e.target.checked)}/> Reserve a tagged device's current address automatically on this router</label>
  <div className="warning" style={{display:"block",margin:"8px 0 12px"}}>
   Off by default. Only a tagged device already using an address inside its role range is reserved, so no connected device is moved. A device outside its range still waits for Review. Each change uses the normal 60 second rollback, is logged, and can be undone in the reservation history. At most one change per router per check and {dailyCap} per day, shared with the automatic conflict rule.
  </div>
  <div className="ipam-free">
   <select aria-label="Notify through" value={dest} disabled={busy} onChange={e=>setDest(e.target.value)}>
    <option value="">Notify in this page only</option>
    {destinations.filter(d=>!d.disabled).map(d=><option key={d.id} value={d.id}>Also send to {d.label} ({d.kind})</option>)}
   </select>
   <button className="primary" onClick={()=>void save()} disabled={busy}>{busy?"Saving…":"Save setting"}</button>
  </div>
  {error&&<div className="error">{error}</div>}
  {saved&&<div className="notice">Saved.</div>}
 </div>;
}

const autoStatusLabel:Record<string,string>={applying:"Applying",applied:"Applied",failed:"Failed",rolled_back:"Rolled back"};

export function PlanAutoRules({routers,hostname,onDraft,onChanged}:{routers:IpamRouter[];hostname:(ip:string)=>string;onDraft:(d:ReservationDraft)=>void;onChanged:()=>void}){
 const [data,setData]=useState<IpamPlanAuto|null>(null),[dests,setDests]=useState<ChatDestination[]>([]),[error,setError]=useState("");
 const {confirm,dialog}=useConfirm();
 async function load(){
  setError("");
  try{setData(await apiJSON<IpamPlanAuto>("/api/ipam/plan/auto","GET",undefined,"Could not load automatic reservations"))}
  catch(e){setError(e instanceof Error?e.message:"Could not load automatic reservations")}
  try{setDests(await apiJSON<ChatDestination[]>("/api/chat-destinations","GET",undefined,"Could not load chat destinations"))}catch{setDests([])}
 }
 useEffect(()=>{void load()},[]);
 if(!routers.length)return null;
 const changed=()=>{void load();onChanged()};
 async function forget(id:number){
  setError("");
  try{const r=await apiFetch(`/api/ipam/plan/auto-changes/${id}`,"DELETE");if(!r.ok)throw Error((await r.json().catch(()=>({}))).error||"Could not clear the change");changed()}
  catch(e){setError(e instanceof Error?e.message:"Could not clear the change")}
 }
 return <div className="ipam-plan-auto" style={{marginTop:16}}>
  <div className="section-head"><div><h2>Automatic reservations</h2><p>Optional and off by default. Reserves a tagged device's current address when it is already inside its role range. Nothing that would move a device is ever done automatically.</p></div></div>
  {error&&<div className="error">{error}</div>}
  {data&&data.rules.map(r=><AutoRuleCard key={r.device_id} rule={r} destinations={dests} dailyCap={data.daily_cap} onSaved={changed}/>)}
  {data&&data.changes.length>0&&<>
   <div className="section-head" style={{marginTop:12}}><div><h3 style={{margin:0}}>Automatic reservations</h3><p>What Auto mode did. Undo a change from the reservation history. A failed change is never retried; clear it to let Auto try that device again.</p></div></div>
   <div className="table-card table-scroll"><table><thead><tr><th>ROUTER</th><th>ADDRESS</th><th>DEVICE</th><th>ROLE</th><th>STATUS</th><th>WHEN</th><th><span className="sr-only">Actions</span></th></tr></thead><tbody>
    {data.changes.map((c:IpamPlanAutoChange)=><tr key={c.id}><td>{c.device_name}</td><td><code>{c.ip}</code></td><td><code>{c.mac_hint}</code></td><td>{c.role}</td><td><b>{autoStatusLabel[c.status]??c.status}</b><small>{c.detail}</small></td><td title={new Date(c.created_at).toLocaleString()}>{timeAgo(c.created_at)}</td><td>{c.status==="applied"&&<button className="secondary" onClick={()=>onDraft({op:"edit",deviceId:c.device_id,targetIP:c.ip,ip:c.ip,name:hostname(c.ip),macs:""})}>Name…</button>} {(c.status==="failed"||c.status==="rolled_back")&&<button className="secondary" onClick={async()=>{if(await confirm({title:"Clear failed change?",body:"Clear this failed change so Auto can try the device again?",confirmLabel:"Clear & retry"}))void forget(c.id)}}>Clear &amp; retry</button>}</td></tr>)}
   </tbody></table></div></>}
 {dialog}
 </div>;
}

