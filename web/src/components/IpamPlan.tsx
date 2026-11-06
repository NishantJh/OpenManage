import { useState } from "react";
import { apiFetch, apiJSON } from "../api";
import type { IpamAddress, IpamPlan, IpamRouter } from "../types";
import type { ReservationDraft } from "./IpamReservations";

// Address plan, Ask mode: ranges by role, and proposed reservations for tagged devices.
// A proposal changes nothing by itself. "Review" opens the normal reservation form, which
// previews the change and asks for the client-impact tickbox when a device would move.
export default function IpamPlanPanel({plan,routers,addresses,isAdmin,onDraft,onChanged}:{plan:IpamPlan|null;routers:IpamRouter[];addresses:IpamAddress[];isAdmin:boolean;onDraft:(d:ReservationDraft)=>void;onChanged:()=>void}){
 const [dev,setDev]=useState(""),[name,setName]=useState(""),[start,setStart]=useState(""),[end,setEnd]=useState(""),[busy,setBusy]=useState(false),[error,setError]=useState("");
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
  <div className="table-card table-scroll"><table><thead><tr><th>ROLE</th><th>ROUTER</th><th>RANGE</th><th>TAGGED NOW</th>{isAdmin&&<th></th>}</tr></thead><tbody>
   {roles.map(r=><tr key={r.device_id+r.name}><td>{r.name}</td><td>{r.device_name}</td><td><code>{r.start} – {r.end}</code></td><td>{r.clients}</td>{isAdmin&&<td><button className="secondary" disabled={busy} onClick={()=>void remove(r.device_id,r.name)}>Remove role</button></td>}</tr>)}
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
   <div className="table-card table-scroll"><table><thead><tr><th>DEVICE</th><th>ROLE</th><th>NOW</th><th>PROPOSED</th>{isAdmin&&<th></th>}</tr></thead><tbody>
    {proposals.map(p=><tr key={p.device_id+p.current_ip}>
     <td>{hostname(p.current_ip)||<span className="muted">no name</span>} <code>{p.mac_hint}</code></td><td>{p.role}</td><td><code>{p.current_ip}</code></td>
     <td>{p.ip?<><code>{p.ip}</code>{p.moves&&<span className="ipam-source" title="The device would get a new address when it renews. You are asked to confirm.">Moves device</span>}</>:<span className="muted">{p.reason}</span>}</td>
     {isAdmin&&<td>{p.ip&&<button className="secondary" onClick={()=>onDraft({op:"add",deviceId:p.device_id,fromIP:p.current_ip,ip:p.ip,name:hostname(p.current_ip),macs:""})}>Review reservation</button>}</td>}</tr>)}
   </tbody></table></div></>}
 </div>;
}
