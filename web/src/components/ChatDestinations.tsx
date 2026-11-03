import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Plus, Trash2, AlertTriangle } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { ChatDestination } from "../types";

// Administrator-only. Where a guest Wi-Fi QR may be sent. The bot token, chat ID and
// webhook URL are write-only: they are cleared after saving and never shown again.
export default function ChatDestinations({onChanged}:{onChanged:()=>void}){
 const [items,setItems]=useState<ChatDestination[]>([]),[loading,setLoading]=useState(true),[error,setError]=useState(""),[busy,setBusy]=useState(""),[showAdd,setShowAdd]=useState(false);
 const empty={kind:"telegram" as "telegram"|"discord",label:"",bot_token:"",chat_id:"",webhook_url:""};
 const [form,setForm]=useState(empty);
 async function load(){setLoading(true);setError("");try{setItems(await apiJSON<ChatDestination[]>("/api/chat-destinations","GET",undefined,"Could not load chat destinations"))}catch(e){setError(e instanceof Error?e.message:"Could not load chat destinations")}finally{setLoading(false)}}
 useEffect(()=>{void load()},[]);
 async function add(e:FormEvent){
  e.preventDefault();setBusy("add");setError("");
  const body=form.kind==="telegram"?{kind:form.kind,label:form.label.trim(),bot_token:form.bot_token.trim(),chat_id:form.chat_id.trim()}:{kind:form.kind,label:form.label.trim(),webhook_url:form.webhook_url.trim()};
  try{await apiJSON<ChatDestination>("/api/chat-destinations","POST",body,"Could not add the chat destination");setForm(empty);setShowAdd(false);onChanged();await load()}
  catch(err){setError(err instanceof Error?err.message:"Could not add the chat destination");setForm(f=>({...f,bot_token:"",chat_id:"",webhook_url:""}))}
  finally{setBusy("")}
 }
 async function toggle(d:ChatDestination){setBusy(d.id);setError("");try{await apiJSON("/api/chat-destinations/"+d.id,"PATCH",{disabled:!d.disabled},"Could not update the chat destination");onChanged();await load()}catch(e){setError(e instanceof Error?e.message:"Could not update the chat destination")}finally{setBusy("")}}
 async function remove(d:ChatDestination){
  if(!window.confirm("Delete the chat destination \""+d.label+"\"? Its saved token or webhook is erased."))return;
  setBusy(d.id);setError("");
  try{const r=await apiFetch("/api/chat-destinations/"+d.id,"DELETE");if(!r.ok){let m="Could not delete the chat destination";try{m=(await r.json()).error||m}catch{/* keep default */}throw Error(m)}onChanged();await load()}
  catch(e){setError(e instanceof Error?e.message:"Could not delete the chat destination")}
  finally{setBusy("")}
 }
 return <div className="table-card chat-destinations">
  <div className="table-meta"><span>Telegram and Discord places a guest Wi-Fi QR can be sent to. Nothing is sent until someone chooses Send to chat on a QR.</span><button className="secondary" onClick={()=>setShowAdd(true)}><Plus size={14}/> Add destination</button></div>
  {error&&<div className="error">{error}</div>}
  {loading?<small>Loading...</small>:items.length===0?<div className="notice">No chat destinations yet.</div>:
   <div className="table-scroll"><table><thead><tr><th>Name</th><th>Service</th><th>Status</th><th></th></tr></thead><tbody>
    {items.map(d=><tr key={d.id}><td>{d.label}</td><td>{d.kind==="telegram"?"Telegram":"Discord"}</td><td>{d.disabled?"Turned off":"Ready"}</td>
     <td><button className="secondary" disabled={busy===d.id} onClick={()=>void toggle(d)}>{d.disabled?"Turn on":"Turn off"}</button> <button className="secondary" disabled={busy===d.id} onClick={()=>void remove(d)} aria-label={"Delete "+d.label}><Trash2 size={14}/> Delete</button></td></tr>)}
   </tbody></table></div>}
  {showAdd&&<div className="overlay" onMouseDown={e=>{if(e.target===e.currentTarget)setShowAdd(false)}}><form className="modal" onSubmit={add} autoComplete="off">
   <div className="modal-head"><div><div className="eyebrow">WI-FI</div><h2>Add a chat destination</h2><p>The token or webhook is stored encrypted and is never shown again.</p></div><button type="button" className="close" onClick={()=>setShowAdd(false)}>×</button></div>
   <label>Service<select value={form.kind} onChange={e=>setForm({...empty,label:form.label,kind:e.target.value as "telegram"|"discord"})}><option value="telegram">Telegram</option><option value="discord">Discord</option></select></label>
   <label>Name<input required autoFocus maxLength={60} value={form.label} onChange={e=>setForm({...form,label:e.target.value})} placeholder="e.g. Family chat"/></label>
   {form.kind==="telegram"?<>
    <label>Bot token<input type="password" autoComplete="off" required value={form.bot_token} onChange={e=>setForm({...form,bot_token:e.target.value})} placeholder="123456789:AA..."/><small className="field-help">From @BotFather. The bot must be a member of the chat.</small></label>
    <label>Chat ID<input type="password" autoComplete="off" required value={form.chat_id} onChange={e=>setForm({...form,chat_id:e.target.value})} placeholder="-1001234567890 or @channelname"/></label>
   </>:<label>Webhook URL<input type="password" autoComplete="off" required value={form.webhook_url} onChange={e=>setForm({...form,webhook_url:e.target.value})} placeholder="https://discord.com/api/webhooks/..."/><small className="field-help">Channel settings, Integrations, Webhooks.</small></label>}
   <div className="notice"><AlertTriangle size={14}/> Anyone who can read the chat will see every Wi-Fi QR sent to it.</div>
   <div className="modal-actions"><button type="button" className="secondary" onClick={()=>setShowAdd(false)}>Cancel</button><button className="primary" disabled={busy==="add"}>{busy==="add"?"Saving…":<><Plus size={15}/> Add destination</>}</button></div>
  </form></div>}
 </div>;
}
