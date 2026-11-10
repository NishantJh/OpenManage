import { timeAgo } from "./ui";
import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import { RefreshCw, Search } from "lucide-react";
import { apiJSON } from "../api";
import type { IpamAddress, IpamConflict, IpamFree, IpamPlan, IpamView, Role } from "../types";
import IpamAutoRules from "./IpamAuto";
import IpamReservationHistory from "./IpamReservationHistory";
import IpamPlanPanel from "./IpamPlan";
import IpamPoolSuggest from "./IpamPoolSuggest";
import DhcpCheck from "./DhcpCheck";
import IpamReservations, { type ReservationDraft } from "./IpamReservations";

const sourceLabel:Record<string,string>={lease:"DHCP lease",reservation:"Reservation",neighbour:"Neighbour table",managed_device:"Managed device",note:"Note only"};

const severityLabel:Record<string,string>={problem:"Problem",warning:"Warning",note:"Note"};


// Address list (writes are administrators only, see IpamReservations) built from each DHCP host's latest snapshot plus the lease and
// neighbour tables seen by the last client poll. Nothing here changes a device.
export default function Ipam({role}:{role:Role}){
 const [view,setView]=useState<IpamView|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true),[query,setQuery]=useState("");
 const [draft,setDraft]=useState<ReservationDraft|null>(null),[plan,setPlan]=useState<IpamPlan|null>(null),[tagError,setTagError]=useState("");
 const [noteEdit,setNoteEdit]=useState<{ip:string;label:string;note:string;isNew?:boolean}|null>(null),[noteBusy,setNoteBusy]=useState(false),[noteError,setNoteError]=useState("");
 const formRef=useRef<HTMLDivElement>(null);
 useEffect(()=>{if(draft)formRef.current?.scrollIntoView?.({behavior:"smooth",block:"center"})},[draft?.op,draft?.fromIP,draft?.targetIP]);
 const isAdmin=role==="admin";
 const routers=view?.routers??[];
 const routerFor=(a:IpamAddress)=>routers.find(r=>a.seen_on.includes(r.name))?.device_id??routers[0]?.device_id??"";
 const [freeSubnet,setFreeSubnet]=useState(""),[freeFrom,setFreeFrom]=useState(""),[freeTo,setFreeTo]=useState(""),[free,setFree]=useState<IpamFree|null>(null),[freeError,setFreeError]=useState(""),[freeBusy,setFreeBusy]=useState(false);
 async function load(){
  setLoading(true);setError("");
  try{setView(await apiJSON<IpamView>("/api/ipam","GET",undefined,"Could not load addresses"));setPlan(await apiJSON<IpamPlan>("/api/ipam/plan","GET",undefined,"Could not load the address plan"))}
  catch(e){setError(e instanceof Error?e.message:"Could not load addresses")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 async function saveNote(){
  if(!noteEdit)return;
  setNoteBusy(true);setNoteError("");
  try{await apiJSON("/api/ipam/notes/"+noteEdit.ip,"PUT",{label:noteEdit.label,note:noteEdit.note},"Could not save the note");setNoteEdit(null);await load()}
  catch(e){setNoteError(e instanceof Error?e.message:"Could not save the note")}
  finally{setNoteBusy(false)}
 }
 const roleOf=(ip:string)=>plan?.tagged.find(t=>t.ip===ip)?.role??"";
 const suggestionByIP=useMemo(()=>{const m:Record<string,string>={};for(const s of plan?.suggestions??[])m[s.ip]=s.role;return m},[plan]);
 const roleNames=(deviceID:string)=>[...new Set((plan?.roles??[]).filter(r=>r.device_id===deviceID).map(r=>r.name))];
 async function setRole(a:IpamAddress,role:string){
  setTagError("");
  try{await apiJSON(`/api/devices/${routerFor(a)}/ipam-plan/tags`,"PUT",{ip:a.ip,role},"Could not tag the device");setPlan(await apiJSON<IpamPlan>("/api/ipam/plan","GET",undefined,"Could not load the address plan"))}
  catch(e){setTagError(e instanceof Error?e.message:"Could not tag the device")}
 }
 async function suggest(){
  const cidr=freeSubnet||view?.subnets[0]?.cidr||"";
  if(!cidr)return;
  setFreeBusy(true);setFreeError("");setFree(null);
  const p=new URLSearchParams({subnet:cidr});
  if(freeFrom.trim())p.set("from",freeFrom.trim());
  if(freeTo.trim())p.set("to",freeTo.trim());
  try{setFree(await apiJSON<IpamFree>("/api/ipam/free?"+p.toString(),"GET",undefined,"Could not suggest an address"))}
  catch(e){setFreeError(e instanceof Error?e.message:"Could not suggest an address")}
  finally{setFreeBusy(false)}
 }
 const conflictRow=(c:IpamConflict,i:number)=><div className={"ipam-conflict "+(c.severity==="problem"?"error":c.severity==="warning"?"warning":"notice")} key={c.kind+(c.ip??"")+i}><strong>{severityLabel[c.severity]??c.severity}:</strong> {c.message}{c.mac_hints&&c.mac_hints.length>0&&<span className="muted"> ({c.mac_hints.join(", ")})</span>}</div>;
 const reservable=(a:IpamAddress)=>isAdmin&&routers.length>0&&!a.reservation_device_id&&(a.sources.includes("lease")||a.sources.includes("neighbour"));
 const subnetCIDRs=[...new Set((view?.subnets??[]).map(s=>s.cidr))];
 const q=query.trim().toLowerCase();
 const rows=useMemo(()=>(view?.addresses??[]).filter(a=>!q||[a.ip,a.hostname,a.label??"",a.note??"",a.subnet,...(a.mac_hints??[a.mac_hint]),...a.seen_on,...a.sources.map(s=>sourceLabel[s]??s)].join(" ").toLowerCase().includes(q)),[view,q]);
 const noteEditor=noteEdit&&<div className="ipam-note-edit" style={{display:"grid",gap:8,maxWidth:520}}>
  {noteEdit.isNew&&<input aria-label="IPv4 address" placeholder="IPv4 address, e.g. 192.168.1.50" value={noteEdit.ip} disabled={noteBusy} onChange={e=>setNoteEdit({...noteEdit,ip:e.target.value.trim()})}/>}
  <input aria-label="Label" placeholder="Label (up to 60 characters)" maxLength={60} value={noteEdit.label} disabled={noteBusy} onChange={e=>setNoteEdit({...noteEdit,label:e.target.value})}/>
  <textarea aria-label="Note" placeholder="Note (up to 500 characters)" maxLength={500} rows={3} value={noteEdit.note} disabled={noteBusy} onChange={e=>setNoteEdit({...noteEdit,note:e.target.value})}/>
  <div className="muted">Kept in OpenManage only. Nothing is written to a device. Clear both to remove.</div>
  {noteError&&<div className="error">{noteError}</div>}
  <div><button onClick={()=>void saveNote()} disabled={noteBusy||(noteEdit.isNew&&!noteEdit.ip)}>Save note</button> <button className="secondary" onClick={()=>setNoteEdit(null)} disabled={noteBusy}>Cancel</button></div>
 </div>;
 return <div className="ipam">
  {error&&<div className="error">{error}</div>}
  {view?.notes.map(n=><div className="notice" key={n}>{n}</div>)}
  {tagError&&<div className="error">{tagError}</div>}
  <div className="section-head"><div><h2>Conflicts</h2><p>Checked from the saved snapshot and recent client polls (older than 30 minutes is ignored). Nothing is changed automatically.</p></div></div>
  <div className="ipam-conflicts">
   {view&&view.conflicts.length===0&&!loading&&<div className="muted">No conflicts found.</div>}
   {view?.conflicts.filter(c=>c.severity!=="note").map((c,i)=>conflictRow(c,i))}
   {view&&view.conflicts.some(c=>c.severity==="note")&&<details><summary className="muted">{view.conflicts.filter(c=>c.severity==="note").length} notes (nothing to fix)</summary>{view.conflicts.filter(c=>c.severity==="note").map((c,i)=>conflictRow(c,i))}</details>}
  </div>
  <IpamPoolSuggest isAdmin={isAdmin} reloadKey={view} onDone={()=>void load()}/>
  {isAdmin&&routers.length>0&&<DhcpCheck routers={routers} onDone={()=>void load()}/>}
  <IpamAutoRules role={role} onChanged={()=>void load()}/>
  <div className="section-head" style={{marginTop:24}}><div><h2>Suggest a free address</h2><p>Looks outside the DHCP pool. Suggestion only, nothing is reserved.</p></div></div>
  <div className="ipam-free">
   <select aria-label="Subnet" value={freeSubnet||subnetCIDRs[0]||""} onChange={e=>setFreeSubnet(e.target.value)}>{subnetCIDRs.map(c=><option key={c} value={c}>{c}</option>)}</select>
   <input aria-label="From address (optional)" placeholder="From (optional)" value={freeFrom} onChange={e=>setFreeFrom(e.target.value)}/>
   <input aria-label="To address (optional)" placeholder="To (optional)" value={freeTo} onChange={e=>setFreeTo(e.target.value)}/>
   <button className="secondary" onClick={()=>void suggest()} disabled={freeBusy||subnetCIDRs.length===0}>Suggest</button>
  </div>
  {freeError&&<div className="error">{freeError}</div>}
  {free&&(free.ip?<div className="notice">Suggested address: <code>{free.ip}</code>. Suggestion only, nothing is reserved.</div>:<div className="notice">{free.reason||"No free address found."}</div>)}
  {isAdmin&&routers.length>0&&<div ref={formRef} style={{margin:"12px 0"}}>{draft?<IpamReservations draft={draft} routers={routers} suggested={free?.ip??undefined} onChange={setDraft} onClose={()=>setDraft(null)} onDone={()=>void load()}/>:<button className="secondary" onClick={()=>setDraft({op:"add",deviceId:routers[0].device_id,ip:free?.ip??"",name:"",macs:""})}>Add reservation</button>}</div>}
  {isAdmin&&routers.length>0&&<IpamReservationHistory routers={routers} reloadKey={view} onDone={()=>void load()}/>}
  <IpamPlanPanel plan={plan} routers={routers} addresses={view?.addresses??[]} isAdmin={isAdmin} onDraft={setDraft} onChanged={()=>void load()}/>
  <div className="section-head" style={{marginTop:24}}><div><h2>Subnets</h2><p>From each DHCP host's latest saved snapshot.</p></div></div>
  <div className="table-card table-scroll"><table><thead><tr><th>DEVICE</th><th>INTERFACE</th><th>NETWORK</th><th>ROUTER ADDRESS</th><th>DHCP POOL</th></tr></thead><tbody>
   {view?.subnets.map(s=><tr key={s.device_id+s.interface+s.cidr}><td>{s.device_name}</td><td>{s.interface}</td><td><code>{s.cidr}</code></td><td><code>{s.router_address}</code></td><td>{s.pool_start?<code>{s.pool_start} – {s.pool_end}</code>:<span className="muted">none</span>}</td></tr>)}
   {view&&view.subnets.length===0&&!loading&&<tr><td colSpan={5} className="muted">No subnets found yet.</td></tr>}
  </tbody></table></div>
  {isAdmin&&<div style={{margin:"12px 0"}}>{noteEdit?.isNew?noteEditor:<button className="secondary" disabled={noteBusy} onClick={()=>{setNoteError("");setNoteEdit({ip:"",label:"",note:"",isNew:true})}}>Add note to an address</button>}</div>}
  <div className="section-head" style={{marginTop:24}}><div><h2>Addresses</h2><p>Each address and which sources know about it. MACs are partly hidden.</p></div>
   <div className="tools"><div className="search"><Search size={16}/><input aria-label="Filter addresses" placeholder="Filter addresses..." value={query} onChange={e=>setQuery(e.target.value)}/></div><button className="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14}/> Refresh</button></div></div>
  <div className="table-card table-scroll"><table><thead><tr><th>ADDRESS</th><th>HOSTNAME</th><th>LABEL / NOTE</th><th>MAC</th><th>SOURCES</th><th>SEEN ON</th><th>LAST SEEN</th><th>SUBNET</th><th>POOL</th>{isAdmin&&<th>ROLE</th>}{isAdmin&&<th>ACTIONS</th>}</tr></thead><tbody>
   {rows.map(a=><Fragment key={a.ip}><tr><td><code>{a.ip}</code>{a.fixed_ip&&<span className="ipam-source" title="Seen on the network without a lease or reservation. This is a guess.">Fixed address</span>}</td><td>{a.hostname||<span className="muted">–</span>}</td>
    <td>{a.label&&<strong>{a.label}</strong>}{a.note&&<div className="muted" style={{whiteSpace:"pre-wrap"}}>{a.note}</div>}{!a.label&&!a.note&&<span className="muted">–</span>}</td>
    <td>{(a.mac_hints??(a.mac_hint?[a.mac_hint]:[])).map((h,i)=><div key={i}><code>{h}</code></div>)}</td>
    <td>{a.sources.map(s=><span className="ipam-source" key={s}>{sourceLabel[s]??s}</span>)}</td>
    <td>{a.seen_on.join(", ")||<span className="muted">–</span>}</td>
    <td title={a.last_seen?new Date(a.last_seen).toLocaleString():undefined}>{a.last_seen?timeAgo(a.last_seen):<span className="muted">not seen live</span>}</td>
    <td>{a.subnet?<code>{a.subnet}</code>:<span className="muted">–</span>}</td>
    <td>{a.in_pool?"In DHCP pool":""}</td>
    {isAdmin&&<td>{(reservable(a)||roleOf(a.ip)!=="")&&(roleNames(routerFor(a)).length>0||roleOf(a.ip)!=="")?<select aria-label={"Role for "+a.ip} value={roleOf(a.ip)} onChange={e=>void setRole(a,e.target.value)}><option value="">No role</option>{roleNames(routerFor(a)).map(n=><option key={n} value={n}>{n}</option>)}</select>:<span className="muted">{roleOf(a.ip)||"–"}</span>}{!roleOf(a.ip)&&suggestionByIP[a.ip]&&<button className="secondary" title="Guessed from the device hostname. Nothing changes until you click." onClick={()=>void setRole(a,suggestionByIP[a.ip])}>Use {suggestionByIP[a.ip]}</button>}</td>}
    {isAdmin&&<td><button className="secondary" disabled={noteBusy} onClick={()=>{setNoteError("");setNoteEdit({ip:a.ip,label:a.label??"",note:a.note??""})}}>{a.label||a.note?"Edit note":"Add note"}</button> {reservable(a)&&<button className="secondary" onClick={()=>setDraft({op:"add",deviceId:routerFor(a),fromIP:a.ip,ip:a.ip,name:a.hostname,macs:""})}>Reserve this address</button>}
     {a.reservation_device_id&&<><button className="secondary" onClick={()=>setDraft({op:"edit",deviceId:a.reservation_device_id!,targetIP:a.ip,ip:a.ip,name:a.hostname,macs:""})}>Edit reservation</button> <button className="secondary" onClick={()=>setDraft({op:"remove",deviceId:a.reservation_device_id!,targetIP:a.ip,ip:a.ip,name:"",macs:""})}>Remove reservation</button></>}</td>}</tr>
    {noteEdit&&!noteEdit.isNew&&noteEdit.ip===a.ip&&<tr><td colSpan={isAdmin?11:9}>{noteEditor}</td></tr>}</Fragment>)}
   {view&&rows.length===0&&!loading&&<tr><td colSpan={isAdmin?11:9} className="muted">{view.addresses.length?"No addresses match the filter.":"No addresses known yet."}</td></tr>}
  </tbody></table></div>
 </div>;
}
