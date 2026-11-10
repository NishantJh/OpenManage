import { timeAgo } from "./ui";
import { useEffect, useState } from "react";
import { apiFetch, apiJSON } from "../api";
import type { ChatDestination, IpamAuto, IpamAutoChange, IpamAutoRule, IpamStaleRule, Role } from "../types";

const ruleLabel:Record<string,string>={reservation:"Added a reservation",pool_exclusion:"Excluded from the pool",stale_removal:"Removed an unused reservation"};
const statusLabel:Record<string,string>={confirming:"Checking",waiting:"Waiting for you",applying:"Applying",applied:"Applied",rolled_back:"Rolled back",failed:"Failed",undoing:"Undoing",undone:"Undone"};
const ackText="I understand this can move a connected device to a new address when it renews";


function RuleCard({rule,destinations,isAdmin,dailyCap,onSaved}:{rule:IpamAutoRule;destinations:ChatDestination[];isAdmin:boolean;dailyCap:number;onSaved:()=>void}){
 const [enabled,setEnabled]=useState(rule.enabled),[action,setAction]=useState(rule.action),[dest,setDest]=useState(rule.notify_destination_id??""),[busy,setBusy]=useState(false),[error,setError]=useState(""),[saved,setSaved]=useState(false);
 useEffect(()=>{setEnabled(rule.enabled);setAction(rule.action);setDest(rule.notify_destination_id??"")},[rule]);
 async function save(){
  setBusy(true);setError("");setSaved(false);
  try{await apiJSON(`/api/devices/${rule.device_id}/ipam-auto-rule`,"PUT",{enabled,action,notify_destination_id:dest||null},"Could not save the rule");setSaved(true);onSaved()}
  catch(e){setError(e instanceof Error?e.message:"Could not save the rule")}
  finally{setBusy(false)}
 }
 return <div className="ipam-auto-rule table-card" style={{padding:16,marginBottom:12}}>
  <div className="section-head" style={{marginBottom:8}}><div><h2 style={{fontSize:14}}>{rule.name}</h2><p>{rule.enabled?"Automatic rule is ON":"Automatic rule is off"}</p></div></div>
  {isAdmin?<>
   <label className="settings-risk-ack" style={{display:"block",marginBottom:10}}><input type="checkbox" checked={enabled} disabled={busy} onChange={e=>setEnabled(e.target.checked)}/> Resolve fixed-address clashes automatically on this router</label>
   <div className="warning" style={{display:"block",margin:"8px 0 12px"}}>
    Off by default. When on, OpenManage may change this router's DHCP settings without you pressing Apply, but only when a device with a fixed address sits inside the DHCP pool and no live lease holds that address. It never changes a device's address, disconnects anyone, or touches Wi-Fi names or passwords. If a lease already holds the address, or the effect is unclear, it only notifies you and waits. Each change uses the normal 60 second rollback, is logged, and can be undone below. At most one change per router per check and {dailyCap} per day.
   </div>
   <div className="ipam-free">
    <select aria-label="Action" value={action} disabled={busy} onChange={e=>setAction(e.target.value as IpamAutoRule["action"])}>
     <option value="reservation">Add a DHCP reservation for the device (recommended)</option>
     <option value="pool_exclusion">Exclude the address from the DHCP pool (pool edge only)</option>
    </select>
    <select aria-label="Notify through" value={dest} disabled={busy} onChange={e=>setDest(e.target.value)}>
     <option value="">Notify in this page only</option>
     {destinations.filter(d=>!d.disabled).map(d=><option key={d.id} value={d.id}>Also send to {d.label} ({d.kind})</option>)}
    </select>
    <button className="primary" onClick={()=>void save()} disabled={busy}>{busy?"Saving…":"Save rule"}</button>
   </div>
   <p className="field-help">{action==="reservation"?"The pool stays the same. The router keeps the address for that device, so it is never leased to anyone else.":"Only works when the address is the first or last in the pool; in the middle it waits for you, because excluding it would split the pool. The pool becomes one address smaller until you undo it, and a pool that would drop under 16 addresses is never shrunk."}</p>
   {error&&<div className="error">{error}</div>}
   {saved&&<div className="notice">Saved.</div>}
  </>:<p className="muted">{rule.action==="reservation"?"Adds a reservation":"Excludes the address from the pool"}. Only administrators can change this.</p>}
 </div>;
}

function StaleCard({rule,destinations,isAdmin,dailyCap,graceHours,onSaved}:{rule:IpamStaleRule;destinations:ChatDestination[];isAdmin:boolean;dailyCap:number;graceHours:number;onSaved:()=>void}){
 const [enabled,setEnabled]=useState(rule.enabled),[days,setDays]=useState(String(rule.days)),[dest,setDest]=useState(rule.notify_destination_id??""),[busy,setBusy]=useState(false),[error,setError]=useState(""),[saved,setSaved]=useState(false);
 useEffect(()=>{setEnabled(rule.enabled);setDays(String(rule.days));setDest(rule.notify_destination_id??"")},[rule]);
 async function save(){
  setBusy(true);setError("");setSaved(false);
  try{await apiJSON(`/api/devices/${rule.device_id}/ipam-stale-rule`,"PUT",{enabled,days:Number(days),notify_destination_id:dest||null},"Could not save the rule");setSaved(true);onSaved()}
  catch(e){setError(e instanceof Error?e.message:"Could not save the rule")}
  finally{setBusy(false)}
 }
 return <div className="ipam-auto-rule table-card" style={{padding:16,marginBottom:12}}>
  <div className="section-head" style={{marginBottom:8}}><div><h2 style={{fontSize:14}}>{rule.name}</h2><p>{rule.enabled?`Auto-remove is ON (after ${rule.days} days)`:"Auto-remove is off"}</p></div></div>
  {isAdmin?<>
   <label className="settings-risk-ack" style={{display:"block",marginBottom:10}}><input type="checkbox" checked={enabled} disabled={busy} onChange={e=>setEnabled(e.target.checked)}/> Remove reservations for devices that are gone</label>
   <div className="warning" style={{display:"block",margin:"8px 0 12px"}}>
    Off by default. When on, OpenManage may remove a DHCP reservation without you pressing Apply, but only when the device has not been on your network for the days you choose, nothing is using its address, and it stayed unseen for another {graceHours} hours. It never disconnects anyone. Each removal uses the normal 60 second rollback, is logged, and can be undone below. At most one removal per router per check and {dailyCap} automatic changes per day.
   </div>
   <div className="ipam-free">
    <label>Remove after <input type="number" min={7} max={730} value={days} disabled={busy} onChange={e=>setDays(e.target.value)} style={{width:80}}/> days unseen</label>
    <select aria-label="Notify through" value={dest} disabled={busy} onChange={e=>setDest(e.target.value)}>
     <option value="">Notify in this page only</option>
     {destinations.filter(d=>!d.disabled).map(d=><option key={d.id} value={d.id}>Also send to {d.label} ({d.kind})</option>)}
    </select>
    <button className="primary" onClick={()=>void save()} disabled={busy}>{busy?"Saving…":"Save"}</button>
   </div>
   {error&&<div className="error">{error}</div>}
   {saved&&<div className="notice">Saved.</div>}
  </>:<p className="muted">{rule.enabled?`Removes reservations unseen for ${rule.days} days`:"Off"}. Only administrators can change this.</p>}
 </div>;
}

function ChangeRow({c,isAdmin,onDone}:{c:IpamAutoChange;isAdmin:boolean;onDone:()=>void}){
 const [busy,setBusy]=useState(false),[error,setError]=useState(""),[impact,setImpact]=useState<string[]>([]),[ack,setAck]=useState(false);
 async function undo(acknowledge:boolean){
  setBusy(true);setError("");
  try{
   const r=await apiFetch(`/api/ipam/auto-changes/${c.id}/undo`,"POST",{acknowledge_client_impact:acknowledge});
   const data=await r.json();
   if(r.status===409&&data.code==="client_impact_ack_required"){setImpact(data.client_impact??[]);return}
   if(!r.ok)throw Error(data.error||"Could not undo the change");
   setImpact([]);onDone();
  }catch(e){setError(e instanceof Error?e.message:"Could not undo the change")}
  finally{setBusy(false)}
 }
 async function rearm(){
  setBusy(true);setError("");
  try{await apiJSON(`/api/ipam/auto-changes/${c.id}/rearm`,"POST",{},"Could not re-enable the address");onDone()}
  catch(e){setError(e instanceof Error?e.message:"Could not re-enable the address")}
  finally{setBusy(false)}
 }
 return <tr>
  <td>{c.device_name}</td><td><code>{c.ip}</code></td><td><code>{c.mac_hint}</code></td>
  <td>{ruleLabel[c.rule]??c.rule}</td>
  <td><b>{statusLabel[c.status]??c.status}</b><small>{c.detail}</small></td>
  <td title={new Date(c.created_at).toLocaleString()}>{timeAgo(c.created_at)}</td>
  {isAdmin&&<td>
   {c.can_undo&&<button className="secondary" disabled={busy} onClick={()=>void undo(false)}>Undo</button>}
   {c.can_rearm&&<button className="secondary" disabled={busy} onClick={()=>void rearm()} title="Let the rule act on this address again">Re-enable for this address</button>}
   {impact.length>0&&<div className="warning" style={{display:"block",margin:"8px 0"}}><b>This can move a connected device</b><ul>{impact.map(r=><li key={r}>{r}</li>)}</ul>
    <label className="settings-risk-ack"><input type="checkbox" checked={ack} disabled={busy} onChange={e=>setAck(e.target.checked)}/> {ackText}.</label>
    <div className="tools" style={{marginTop:8}}><button className="primary" disabled={busy||!ack} onClick={()=>void undo(true)}>Undo anyway</button></div></div>}
   {error&&<div className="error" style={{margin:"8px 0 0"}}>{error}</div>}
  </td>}
 </tr>;
}

// Opt-in automatic conflict rule (plan.md Section 11, I3b): a per-router switch, the action it
// may take, and the list of what it did or is waiting on. Administrators change settings and
// undo; operators can read. Read-only users do not see this section.
export default function IpamAutoRules({role,onChanged}:{role:Role;onChanged:()=>void}){
 const [data,setData]=useState<IpamAuto|null>(null),[stale,setStale]=useState<{rules:IpamStaleRule[];daily_cap:number;grace_hours:number}|null>(null),[dests,setDests]=useState<ChatDestination[]>([]),[error,setError]=useState("");
 const isAdmin=role==="admin";
 const allowed=role==="admin"||role==="operator";
 async function load(){
  setError("");
  try{setData(await apiJSON<IpamAuto>("/api/ipam/auto","GET",undefined,"Could not load the automatic rule"))}
  catch(e){setError(e instanceof Error?e.message:"Could not load the automatic rule")}
  try{setStale(await apiJSON("/api/ipam/stale-rules","GET",undefined,"Could not load the stale-device rule"))}catch{setStale(null)}
  if(isAdmin){try{setDests(await apiJSON<ChatDestination[]>("/api/chat-destinations","GET",undefined,"Could not load chat destinations"))}catch{setDests([])}}
 }
 useEffect(()=>{if(allowed)void load()},[allowed]);
 if(!allowed)return null;
 const changed=()=>{void load();onChanged()};
 return <div className="ipam-auto">
  <div className="section-head" style={{marginTop:24}}><div><h2>Automatic conflict rule</h2><p>Optional and off by default. Handles a device with a fixed address inside the DHCP pool without you having to act, in one of two safe ways.</p></div></div>
  {error&&<div className="error">{error}</div>}
  {data&&data.rules.length===0&&<div className="muted">No router is marked as the DHCP host.</div>}
  {data?.rules.map(r=><RuleCard key={r.device_id} rule={r} destinations={dests} isAdmin={isAdmin} dailyCap={data.daily_cap} onSaved={changed}/>)}
  {stale&&stale.rules.length>0&&<>
   <div className="section-head" style={{marginTop:16}}><div><h3 style={{margin:0}}>Remove unused reservations automatically</h3><p>Optional and off by default. The guided "Check my DHCP" button does the same one card at a time.</p></div></div>
   {stale.rules.map(r=><StaleCard key={r.device_id} rule={r} destinations={dests} isAdmin={isAdmin} dailyCap={stale.daily_cap} graceHours={stale.grace_hours} onSaved={changed}/>)}</>}
  {data&&data.changes.length>0&&<>
   <div className="section-head" style={{marginTop:16}}><div><h3 style={{margin:0}}>Automatic changes</h3><p>What the rule did or is waiting on. MACs are partly hidden.</p></div></div>
   <div className="table-card table-scroll"><table><thead><tr><th>ROUTER</th><th>ADDRESS</th><th>DEVICE</th><th>ACTION</th><th>STATUS</th><th>WHEN</th>{isAdmin&&<th>ACTIONS</th>}</tr></thead><tbody>
    {data.changes.map(c=><ChangeRow key={c.id} c={c} isAdmin={isAdmin} onDone={changed}/>)}
   </tbody></table></div></>}
 </div>;
}
