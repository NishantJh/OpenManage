import { Button, timeAgo, Tabs, RefreshButton } from "./ui";
import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import { RefreshCw, Search } from "lucide-react";
import { apiJSON } from "../api";
import type { IpamAddress, IpamConflict, IpamFree, IpamPlan, IpamView, Role } from "../types";
import IpamAutoRules from "./IpamAuto";
import IpamReservationHistory from "./IpamReservationHistory";
import IpamPlanPanel, { PlanAutoRules } from "./IpamPlan";
import IpamPoolSuggest from "./IpamPoolSuggest";
import DhcpCheck from "./DhcpCheck";
import IpamReservations, { type ReservationDraft } from "./IpamReservations";

const sourceLabel:Record<string,string>={lease:"DHCP lease",reservation:"Reservation",neighbour:"Neighbour table",managed_device:"Managed device",note:"Note only"};

const severityLabel:Record<string,string>={problem:"Problem",warning:"Warning",note:"Note"};


// Address list (writes are administrators only, see IpamReservations) built from each DHCP host's latest snapshot plus the lease and
// neighbour tables seen by the last client poll. Nothing here changes a device.
type Tab="overview"|"addresses"|"reservations"|"plan"|"auto";
const tabs:{key:Tab;label:string;admin?:boolean}[]=[{key:"overview",label:"Overview"},{key:"addresses",label:"Addresses"},{key:"reservations",label:"Reservations"},{key:"plan",label:"Address plan",admin:true},{key:"auto",label:"Automatic",admin:true}];
const tabKeys=tabs.map(t=>t.key as string);

export default function Ipam({role}:{role:Role}){
 const [view,setView]=useState<IpamView|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true),[query,setQuery]=useState("");
 const [draft,setDraft]=useState<ReservationDraft|null>(null),[plan,setPlan]=useState<IpamPlan|null>(null),[tagError,setTagError]=useState("");
 const [noteEdit,setNoteEdit]=useState<{ip:string;label:string;note:string;isNew?:boolean}|null>(null),[noteBusy,setNoteBusy]=useState(false),[noteError,setNoteError]=useState("");
 const formRef=useRef<HTMLDivElement>(null);
 useEffect(()=>{if(draft)formRef.current?.scrollIntoView?.({behavior:"smooth",block:"center"})},[draft?.op,draft?.fromIP,draft?.targetIP]);
 const isAdmin=role==="admin";
 const [tab,setTab]=useState<Tab>(()=>{const t=new URLSearchParams(window.location.search).get("tab")??"";const k=(tabKeys.includes(t)?t:"overview") as Tab;return tabs.find(x=>x.key===k)?.admin&&!isAdmin?"overview":k});
 const changeTab=(t:Tab)=>{setTab(t);const u=new URL(window.location.href);u.searchParams.set("tab",t);window.history.replaceState(null,"",u)};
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

 const used=(cidr:string)=>(view?.addresses??[]).filter(a=>a.subnet===cidr&&!(a.sources.length===1&&a.sources[0]==="note")).length;
 const size=(cidr:string)=>{const p=Number(cidr.split("/")[1]);return p>=0&&p<=30?Math.max(1,2**(32-p)-2):0};
 const shown=tabs.filter(t=>isAdmin||!t.admin);
 const attention=(view?.notes.length??0)+(view?.conflicts.filter(c=>c.severity!=="note").length??0);
 const [subnetFilter,setSubnetFilter]=useState("");
 const filtered=rows.filter(a=>!subnetFilter||a.subnet===subnetFilter);
 const [openRow,setOpenRow]=useState("");
 const reserve=(d:ReservationDraft)=>{setDraft(d);changeTab("reservations")};
 const status=(a:IpamAddress)=>a.reservation_device_id||a.sources.includes("reservation")?"Reserved":a.sources.includes("lease")?"DHCP":a.fixed_ip?"Fixed":"Seen only";
 const untagged=(plan?.suggestions??[]).filter(s=>!roleOf(s.ip));
 const hostOf=(ip:string)=>view?.addresses.find(a=>a.ip===ip)?.hostname??"";
 return <div className="ipam">
  <div style={{marginBottom:20}}><Tabs items={shown} value={tab} onChange={changeTab} label="Address sections"/></div>
  {error&&<div className="error">{error}</div>}
  {tagError&&<div className="error">{tagError}</div>}

  {tab==="overview"&&<>
   <div className="section-head" style={{marginTop:16}}><div><h2>Networks</h2><p>From each DHCP host's latest saved snapshot.</p></div></div>
   <div style={{display:"grid",gridTemplateColumns:"repeat(auto-fill,minmax(280px,1fr))",gap:14}}>
    {view?.subnets.map(s=>{const n=used(s.cidr),sz=size(s.cidr),pct=sz?Math.min(100,Math.round(n*100/sz)):0;const kv=(k:string,v:React.ReactNode)=><div style={{display:"flex",justifyContent:"space-between",gap:12,padding:"6px 0",borderTop:"1px solid var(--line)"}}><span className="muted">{k}</span><span style={{textAlign:"right"}}>{v}</span></div>;return <div className="table-card" style={{padding:18}} key={s.device_id+s.interface+s.cidr}>
     <div style={{fontSize:18,fontWeight:700}}>{s.cidr}</div>
     <div className="muted" style={{marginBottom:12}}>{s.device_name} · {s.interface}</div>
     {kv("Router",<code>{s.router_address}</code>)}
     {kv("DHCP pool",s.pool_start?<code>{s.pool_start} – {s.pool_end}</code>:<span className="muted">none</span>)}
     <div role="img" aria-label={`${n} of ${sz} addresses in use`} style={{height:10,borderRadius:5,background:"var(--line)",margin:"14px 0 6px",overflow:"hidden"}}><div style={{width:Math.max(pct,n?3:0)+"%",height:"100%",borderRadius:5,background:"var(--primary)"}}/></div>
     <div style={{display:"flex",justifyContent:"space-between"}}><span><strong>{n}</strong> <span className="muted">in use</span></span><span><strong>{Math.max(0,sz-n)}</strong> <span className="muted">free</span></span></div></div>})}
    {view&&view.subnets.length===0&&!loading&&<div className="muted">No subnets found yet.</div>}
   </div>
   <div className="section-head" style={{marginTop:24}}><div><h2>Needs attention{attention>0&&<span className="ipam-source" style={{marginLeft:8}}>{attention}</span>}</h2><p>Checked from the saved snapshot and recent client polls. Nothing is changed automatically.</p></div></div>
   {view?.notes.map(n=><div className="notice" key={n}>{n}</div>)}
   <div className="ipam-conflicts" style={{display:"grid",gap:10,margin:"8px 0 16px"}}>
    {view?.conflicts.filter(c=>c.severity!=="note").map((c,i)=>conflictRow(c,i))}
    {view&&view.conflicts.some(c=>c.severity==="note")&&<details><summary className="muted">{view.conflicts.filter(c=>c.severity==="note").length} notes (nothing to fix)</summary>{view.conflicts.filter(c=>c.severity==="note").map((c,i)=>conflictRow(c,i))}</details>}
   </div>
   <IpamPoolSuggest isAdmin={isAdmin} reloadKey={view} onDone={()=>void load()}/>
   {isAdmin&&routers.length>0&&<DhcpCheck routers={routers} onDone={()=>void load()}/>}
   {view&&!loading&&attention===0&&<div className="notice">All good. No conflicts found.</div>}
  </>}

  {tab==="addresses"&&<>
   <div className="section-head"><div><h2>Addresses</h2><p>Each address and which sources know about it. MACs are partly hidden.</p></div>
    <div className="tools"><div className="search"><Search size={16}/><input aria-label="Filter addresses" placeholder="Filter addresses..." value={query} onChange={e=>setQuery(e.target.value)}/></div><RefreshButton onRefresh={()=>load()} /></div></div>
   {subnetCIDRs.length>1&&<div className="tools" style={{margin:"8px 0"}}><button className={subnetFilter?"secondary":"primary"} onClick={()=>setSubnetFilter("")}>All</button>{subnetCIDRs.map(c=><button key={c} className={subnetFilter===c?"primary":"secondary"} onClick={()=>setSubnetFilter(c)}>{c}</button>)}</div>}
   {isAdmin&&<div style={{margin:"12px 0"}}>{noteEdit?.isNew?noteEditor:<button className="secondary" disabled={noteBusy} onClick={()=>{setNoteError("");setNoteEdit({ip:"",label:"",note:"",isNew:true})}}>Add note to an address</button>}</div>}
   <div className="table-card table-scroll"><table><thead><tr><th>ADDRESS</th><th>NAME</th><th>STATUS</th><th>LAST SEEN</th>{isAdmin&&<th><span className="sr-only">Actions</span></th>}</tr></thead><tbody>
    {filtered.map(a=><Fragment key={a.ip}><tr>
     <td><Button variant="ghost" size="sm" className="ipam-row-toggle" ariaExpanded={openRow===a.ip} onClick={()=>setOpenRow(openRow===a.ip?"":a.ip)}><code>{a.ip}</code></Button></td>
     <td>{a.hostname||<span className="muted">–</span>}{a.label&&<div><strong>{a.label}</strong></div>}{a.note&&<div className="muted" style={{whiteSpace:"pre-wrap"}}>{a.note}</div>}</td>
     <td><span className="ipam-source" title={a.fixed_ip?"Seen on the network without a lease or reservation. This is a guess.":undefined}>{status(a)}</span></td>
     <td title={a.last_seen?new Date(a.last_seen).toLocaleString():undefined}>{a.last_seen?timeAgo(a.last_seen):<span className="muted">not seen live</span>}</td>
     {isAdmin&&<td><details className="ipam-menu" style={{position:"relative"}}><summary aria-label={"Actions for "+a.ip} style={{cursor:"pointer",listStyle:"none"}}>⋯</summary>
      <div style={{display:"grid",gap:4,padding:8,position:"absolute",right:0,zIndex:5,background:"var(--surface)",border:"1px solid var(--line)",borderRadius:8,minWidth:190}}>
       <button className="secondary" disabled={noteBusy} onClick={()=>{setNoteError("");setNoteEdit({ip:a.ip,label:a.label??"",note:a.note??""})}}>{a.label||a.note?"Edit note":"Add note"}</button>
       {reservable(a)&&<button className="secondary" onClick={()=>reserve({op:"add",deviceId:routerFor(a),fromIP:a.ip,ip:a.ip,name:a.hostname,macs:""})}>Reserve this address</button>}
       {a.reservation_device_id&&<><button className="secondary" onClick={()=>reserve({op:"edit",deviceId:a.reservation_device_id!,targetIP:a.ip,ip:a.ip,name:a.hostname,macs:""})}>Edit reservation</button><button className="secondary" onClick={()=>reserve({op:"remove",deviceId:a.reservation_device_id!,targetIP:a.ip,ip:a.ip,name:"",macs:""})}>Remove reservation</button></>}
       {(reservable(a)||roleOf(a.ip)!=="")&&(roleNames(routerFor(a)).length>0||roleOf(a.ip)!=="")&&<select aria-label={"Role for "+a.ip} value={roleOf(a.ip)} onChange={e=>void setRole(a,e.target.value)}><option value="">No role</option>{roleNames(routerFor(a)).map(n=><option key={n} value={n}>{n}</option>)}</select>}
       {!roleOf(a.ip)&&suggestionByIP[a.ip]&&<button className="secondary" title="Guessed from the device hostname. Nothing changes until you click." onClick={()=>void setRole(a,suggestionByIP[a.ip])}>Use {suggestionByIP[a.ip]}</button>}
      </div></details></td>}</tr>
     {openRow===a.ip&&<tr><td colSpan={isAdmin?5:4} className="muted">
      <div>MAC: {(a.mac_hints??(a.mac_hint?[a.mac_hint]:[])).map((h,i)=><code key={i} style={{marginRight:6}}>{h}</code>)}{!(a.mac_hints?.length||a.mac_hint)&&"–"}</div>
      <div>Sources: {a.sources.map(s=><span className="ipam-source" key={s}>{sourceLabel[s]??s}</span>)}</div>
      <div>Seen on: {a.seen_on.join(", ")||"–"} · Subnet: {a.subnet?<code>{a.subnet}</code>:"–"}{a.in_pool?" · In DHCP pool":""}{roleOf(a.ip)?` · Role: ${roleOf(a.ip)}`:""}</div></td></tr>}
     {noteEdit&&!noteEdit.isNew&&noteEdit.ip===a.ip&&<tr><td colSpan={isAdmin?5:4}>{noteEditor}</td></tr>}</Fragment>)}
    {view&&filtered.length===0&&!loading&&<tr><td colSpan={isAdmin?5:4} className="muted">{view.addresses.length?"No addresses match the filter.":"No addresses known yet."}</td></tr>}
   </tbody></table></div>
  </>}

  {tab==="reservations"&&<>
   {isAdmin&&routers.length>0&&<div ref={formRef} style={{margin:"12px 0"}}>{draft?<IpamReservations draft={draft} routers={routers} suggested={free?.ip??undefined} onChange={setDraft} onClose={()=>setDraft(null)} onDone={()=>void load()}/>:<button className="secondary" onClick={()=>setDraft({op:"add",deviceId:routers[0].device_id,ip:free?.ip??"",name:"",macs:""})}>Add reservation</button>}</div>}
   <details open={!!free||undefined}><summary><strong>Find a free address for me</strong></summary>
    <p className="muted">Looks outside the DHCP pool. Suggestion only, nothing is reserved.</p>
    <div className="ipam-free">
     <select aria-label="Subnet" value={freeSubnet||subnetCIDRs[0]||""} onChange={e=>setFreeSubnet(e.target.value)}>{subnetCIDRs.map(c=><option key={c} value={c}>{c}</option>)}</select>
     <input aria-label="From address (optional)" placeholder="From (optional)" value={freeFrom} onChange={e=>setFreeFrom(e.target.value)}/>
     <input aria-label="To address (optional)" placeholder="To (optional)" value={freeTo} onChange={e=>setFreeTo(e.target.value)}/>
     <button className="secondary" onClick={()=>void suggest()} disabled={freeBusy||subnetCIDRs.length===0}>Suggest</button>
    </div>
    {freeError&&<div className="error">{freeError}</div>}
    {free&&(free.ip?<div className="notice">Suggested address: <code>{free.ip}</code>. {isAdmin&&routers.length>0&&(draft?"It is filled into the form above.":<button className="secondary" onClick={()=>reserve({op:"add",deviceId:routers[0].device_id,ip:free.ip!,name:"",macs:""})}>Use it</button>)}</div>:<div className="notice">{free.reason||"No free address found."}</div>)}
   </details>
   {isAdmin&&routers.length>0&&<IpamReservationHistory routers={routers} reloadKey={view} onDone={()=>void load()}/>}
  </>}

  {tab==="plan"&&isAdmin&&<>
   <IpamPlanPanel plan={plan} routers={routers} addresses={view?.addresses??[]} isAdmin={isAdmin} onDraft={reserve} onChanged={()=>void load()}/>
   {untagged.length>0&&<>
    <div className="section-head" style={{marginTop:16}}><div><h3>Devices without a role</h3><p>Guessed from the device name. Nothing changes until you click.</p></div></div>
    <div className="table-card table-scroll"><table><thead><tr><th>DEVICE</th><th>ADDRESS</th><th><span className="sr-only">Actions</span></th></tr></thead><tbody>
     {untagged.map(s=>{const a=view?.addresses.find(x=>x.ip===s.ip);return <tr key={s.ip}><td>{hostOf(s.ip)||<span className="muted">no name</span>}</td><td><code>{s.ip}</code></td><td>{a&&<button className="secondary" onClick={()=>void setRole(a,s.role)}>Use {s.role}</button>}</td></tr>})}
    </tbody></table></div></>}
  </>}

  {tab==="auto"&&isAdmin&&<>
   <div className="notice">All automatic helpers are off until you turn them on.</div>
   <PlanAutoRules routers={routers} hostname={hostOf} onDraft={reserve} onChanged={()=>void load()}/>
   <IpamAutoRules role={role} onChanged={()=>void load()}/>
  </>}
 </div>;
}
