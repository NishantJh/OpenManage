import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Plus, Trash2, AlertTriangle } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { ChatDestination, MonitoringSettings } from "../types";

type Kind="telegram"|"discord"|"ntfy"|"gotify";
const KIND_NAME:Record<Kind,string>={telegram:"Telegram",discord:"Discord",ntfy:"ntfy",gotify:"Gotify"};

type FoundChat={chat_id:string;type:string;title:string};
const LAST_CHECKED="2026-11-03";
const Ext=({href,children}:{href:string;children:React.ReactNode})=><a href={href} target="_blank" rel="noopener noreferrer">{children}</a>;

// Short, plain-language setup steps. They link to the official, maintained pages so they
// stay accurate when the apps change menus.
function SetupGuide({kind}:{kind:Kind}){
 if(kind==="ntfy"||kind==="gotify")return <details className="chat-guide"><summary>How do I set this up?</summary><ol>
  {kind==="ntfy"?<><li>Pick a hard-to-guess topic name, for example <code>openmanage-k3x9q2</code>. On ntfy.sh anyone who knows the topic can read it. Use your own ntfy server for privacy.</li><li>Paste the topic address below, such as <code>https://ntfy.sh/openmanage-k3x9q2</code>. Subscribe to the topic in the ntfy app on your phone. <Ext href="https://docs.ntfy.sh/">Official guide</Ext></li><li>Only add an access token if your server needs a login.</li></>:<><li>In your Gotify server, open <b>Apps</b> and create an application. Copy its token. <Ext href="https://gotify.net/docs/">Official guide</Ext></li><li>Paste the server address below, such as <code>https://gotify.lan</code>, and the application token.</li></>}
 </ol><p className="field-help">Alerts name the device and its new status only.</p></details>;
 return <details className="chat-guide"><summary>How do I set this up?</summary>
  {kind==="telegram"?<ol>
   <li>Create a bot. In Telegram, search for <b>@BotFather</b> (the one with the blue check), send <code>/newbot</code>, then choose a name and a username that ends in "bot". <Ext href="https://core.telegram.org/bots/tutorial">Official guide</Ext> · <Ext href="https://core.telegram.org/bots/features#botfather">About BotFather</Ext></li>
   <li>BotFather replies with a <b>token</b>. Copy it and paste it below. Treat it like a password: anyone with it controls the bot.</li>
   <li>Choose where the QR goes. For a private chat, open your new bot and send it any message, such as <code>/start</code>. For a family group, add the bot to the group, then send any message in the group. A channel needs the bot added as an administrator.</li>
   <li>Paste the token below, then press <b>Find chat ID</b> and pick your chat from the list. (This is safer than opening a web address that contains the token.)</li>
  </ol>:<ol>
   <li>You need the <b>Manage Webhooks</b> permission on the Discord server.</li>
   <li>Open the server's settings (or the channel's <b>Edit Channel</b>), then <b>Integrations</b>, then <b>Webhooks</b>, then <b>New Webhook</b>. <Ext href="https://support.discord.com/hc/en-us/articles/228383668-Intro-to-Webhooks">Official guide</Ext></li>
   <li>Pick a normal text channel (not a forum channel), then choose <b>Copy Webhook URL</b> and paste it below.</li>
   <li>Treat the URL like a password: anyone who has it can post in that channel.</li>
  </ol>}
  <p className="field-help">Privacy: the chat service keeps the picture, and the picture contains the Wi-Fi password. Prefer a private chat or a small family group.</p>
  <p className="field-help">Last checked against the official docs: {LAST_CHECKED}. Menus change over time; if a step looks different, follow the official link.</p>
 </details>;
}

// Administrator-only. Where a guest Wi-Fi QR may be sent. The bot token, chat ID and
// webhook URL are write-only: they are cleared after saving and never shown again.
export default function ChatDestinations({onChanged}:{onChanged:()=>void}){
 const [items,setItems]=useState<ChatDestination[]>([]),[loading,setLoading]=useState(true),[error,setError]=useState(""),[busy,setBusy]=useState(""),[showAdd,setShowAdd]=useState(false);
 const empty={kind:"telegram" as Kind,label:"",bot_token:"",chat_id:"",webhook_url:"",token:""};
 const [form,setForm]=useState(empty);
 const [found,setFound]=useState<FoundChat[]|null>(null),[findMsg,setFindMsg]=useState("");
 async function load(){setLoading(true);setError("");try{setItems(await apiJSON<ChatDestination[]>("/api/chat-destinations","GET",undefined,"Could not load chat destinations"))}catch(e){setError(e instanceof Error?e.message:"Could not load chat destinations")}finally{setLoading(false)}}
 const [mon,setMon]=useState<MonitoringSettings|null>(null),[alertMsg,setAlertMsg]=useState("");
 async function loadMon(){try{setMon(await apiJSON<MonitoringSettings>("/api/monitoring/settings","GET",undefined,"Could not load monitoring settings"))}catch{setMon(null)}}
 async function setAlertDest(id:string){if(!mon)return;setAlertMsg("");try{setMon(await apiJSON<MonitoringSettings>("/api/monitoring/settings","PUT",{enabled:mon.enabled,interval_seconds:mon.interval_seconds,alert_destination_id:id},"Could not save the alert destination"));setAlertMsg(id?"Alerts on.":"Alerts off.")}catch(e){setAlertMsg(e instanceof Error?e.message:"Could not save the alert destination")}}
 useEffect(()=>{void load();void loadMon()},[]);
 async function add(e:FormEvent){
  e.preventDefault();setBusy("add");setError("");
  const label=form.label.trim();
  const body=form.kind==="telegram"?{kind:form.kind,label,bot_token:form.bot_token.trim(),chat_id:form.chat_id.trim()}:form.kind==="discord"?{kind:form.kind,label,webhook_url:form.webhook_url.trim()}:{kind:form.kind,label,webhook_url:form.webhook_url.trim(),token:form.token.trim()};
  try{await apiJSON<ChatDestination>("/api/chat-destinations","POST",body,"Could not add the chat destination");setForm(empty);setShowAdd(false);onChanged();await load()}
  catch(err){setError(err instanceof Error?err.message:"Could not add the chat destination");setForm(f=>({...f,bot_token:"",chat_id:"",webhook_url:"",token:""}))}
  finally{setBusy("")}
 }
 async function findChats(){
  setBusy("find");setFindMsg("");setFound(null);
  try{const r=await apiJSON<FoundChat[]>("/api/chat-destinations/telegram/find-chats","POST",{bot_token:form.bot_token.trim()},"Could not look up chats");setFound(r)}
  catch(e){setFindMsg(e instanceof Error?e.message:"Could not look up chats")}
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
  <div className="table-meta"><span>Telegram and Discord chats a guest Wi-Fi QR can be sent to (nothing is sent until someone chooses Send to chat), and ntfy or Gotify for device alerts.</span><button className="secondary" onClick={()=>setShowAdd(true)}><Plus size={14}/> Add destination</button></div>
  {mon&&<label>Send device alerts to<select value={mon.alert_destination_id??""} onChange={e=>void setAlertDest(e.target.value)}><option value="">Nowhere (alerts off)</option>{items.filter(d=>!d.disabled).map(d=><option key={d.id} value={d.id}>{d.label} ({KIND_NAME[d.kind]})</option>)}</select><small className="field-help">One message when a device goes offline or degraded, and one when it recovers. Needs persistent monitoring on. {alertMsg}</small></label>}
  {error&&<div className="error">{error}</div>}
  {loading?<small>Loading...</small>:items.length===0?<div className="notice">No chat destinations yet.</div>:
   <div className="table-scroll"><table><thead><tr><th>Name</th><th>Service</th><th>Status</th><th></th></tr></thead><tbody>
    {items.map(d=><tr key={d.id}><td>{d.label}</td><td>{KIND_NAME[d.kind]}</td><td>{d.disabled?"Turned off":"Ready"}</td>
     <td><button className="secondary" disabled={busy===d.id} onClick={()=>void toggle(d)}>{d.disabled?"Turn on":"Turn off"}</button> <button className="secondary" disabled={busy===d.id} onClick={()=>void remove(d)} aria-label={"Delete "+d.label}><Trash2 size={14}/> Delete</button></td></tr>)}
   </tbody></table></div>}
  {showAdd&&<div className="overlay" onMouseDown={e=>{if(e.target===e.currentTarget)setShowAdd(false)}}><form className="modal" onSubmit={add} autoComplete="off">
   <div className="modal-head"><div><div className="eyebrow">WI-FI</div><h2>Add a chat destination</h2><p>The token or webhook is stored encrypted and is never shown again.</p></div><button type="button" className="close" onClick={()=>setShowAdd(false)}>×</button></div>
   <label>Service<select value={form.kind} onChange={e=>{setFound(null);setFindMsg("");setForm({...empty,label:form.label,kind:e.target.value as Kind})}}><option value="telegram">Telegram</option><option value="discord">Discord</option><option value="ntfy">ntfy (alerts)</option><option value="gotify">Gotify (alerts)</option></select></label>
   <SetupGuide kind={form.kind}/>
   <label>Name<input required autoFocus maxLength={60} value={form.label} onChange={e=>setForm({...form,label:e.target.value})} placeholder="e.g. Family chat"/></label>
   {form.kind==="telegram"?<>
    <label>Bot token<input type="password" autoComplete="off" required value={form.bot_token} onChange={e=>setForm({...form,bot_token:e.target.value})} placeholder="123456789:AA..."/><small className="field-help">From @BotFather. The bot must be a member of the chat.</small></label>
    <label>Chat ID<input type="password" autoComplete="off" required value={form.chat_id} onChange={e=>setForm({...form,chat_id:e.target.value})} placeholder="-1001234567890 or @channelname"/><button type="button" className="secondary" disabled={!form.bot_token.trim()||busy==="find"} onClick={()=>void findChats()}>{busy==="find"?"Looking…":"Find chat ID"}</button><small className="field-help">Send a message to the bot (or in the group) first, then press Find chat ID.</small></label>
    {findMsg&&<div className="error">{findMsg}</div>}
    {found&&<div className="chat-found" role="group" aria-label="Chats found">{found.map(c=><button type="button" key={c.chat_id} className="secondary" onClick={()=>{setForm(f=>({...f,chat_id:c.chat_id}));setFound(null)}}>{c.title||"(no name)"} · {c.type}</button>)}</div>}
   </>:form.kind==="ntfy"||form.kind==="gotify"?<>
    <label>{form.kind==="ntfy"?"Topic address":"Server address"}<input type="password" autoComplete="off" required value={form.webhook_url} onChange={e=>setForm({...form,webhook_url:e.target.value})} placeholder={form.kind==="ntfy"?"https://ntfy.sh/your-topic":"https://gotify.lan"}/></label>
    <label>{form.kind==="ntfy"?"Access token (optional)":"Application token"}<input type="password" autoComplete="off" required={form.kind==="gotify"} value={form.token} onChange={e=>setForm({...form,token:e.target.value})}/></label>
   </>:<label>Webhook URL<input type="password" autoComplete="off" required value={form.webhook_url} onChange={e=>setForm({...form,webhook_url:e.target.value})} placeholder="https://discord.com/api/webhooks/..."/><small className="field-help">Channel settings, Integrations, Webhooks.</small></label>}
   {(form.kind==="telegram"||form.kind==="discord")&&<div className="notice"><AlertTriangle size={14}/> Anyone who can read the chat will see every Wi-Fi QR sent to it.</div>}
   <div className="modal-actions"><button type="button" className="secondary" onClick={()=>setShowAdd(false)}>Cancel</button><button className="primary" disabled={busy==="add"}>{busy==="add"?"Saving…":<><Plus size={15}/> Add destination</>}</button></div>
  </form></div>}
 </div>;
}
