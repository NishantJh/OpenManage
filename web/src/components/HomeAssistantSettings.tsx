import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Send } from "lucide-react";
import { apiJSON } from "../api";
import type { HomeAssistantSettings as Settings } from "../types";

const when=(s:string|null)=>s?new Date(s).toLocaleString([],{month:"short",day:"numeric",hour:"2-digit",minute:"2-digit"}):"never";

// Administrator-only. Opt-in room counts for Home Assistant over MQTT. Outbound only: the app
// connects to the one broker below and sends how many tracked devices are in each room, never
// a device name, address or ID. The username and password are write-only: they are erased from
// this form after saving and the server only says whether they are set.
export default function HomeAssistantSettings({onChanged}:{onChanged:()=>void}){
 const [s,setS]=useState<Settings|null>(null),[error,setError]=useState(""),[busy,setBusy]=useState(""),[notice,setNotice]=useState("");
 const [form,setForm]=useState({enabled:false,host:"",port:"8883",tls:true,ca_pem:"",topic_prefix:"openmanage",discovery_prefix:"homeassistant",username:"",password:"",clear:false});
 function fill(v:Settings){setS(v);setForm({enabled:v.enabled,host:v.host,port:String(v.port),tls:v.tls,ca_pem:v.ca_pem,topic_prefix:v.topic_prefix,discovery_prefix:v.discovery_prefix,username:"",password:"",clear:false})}
 async function load(){try{fill(await apiJSON<Settings>("/api/home-assistant","GET",undefined,"Could not load the Home Assistant settings"))}catch(e){setError(e instanceof Error?e.message:"Could not load the Home Assistant settings")}}
 useEffect(()=>{void load()},[]);
 async function save(e:FormEvent){
  e.preventDefault();setBusy("save");setError("");setNotice("");
  const body:Record<string,unknown>={enabled:form.enabled,host:form.host.trim(),port:Number(form.port),tls:form.tls,ca_pem:form.ca_pem,topic_prefix:form.topic_prefix,discovery_prefix:form.discovery_prefix};
  if(form.clear)body.clear_credentials=true;else{if(form.username!=="")body.username=form.username;if(form.password!=="")body.password=form.password}
  try{fill(await apiJSON<Settings>("/api/home-assistant","PUT",body,"Could not save the Home Assistant settings"));setNotice("Saved.");onChanged()}
  catch(err){setError(err instanceof Error?err.message:"Could not save the Home Assistant settings");setForm(f=>({...f,username:"",password:""}))}
  finally{setBusy("")}
 }
 async function sendTest(){
  setBusy("test");setError("");setNotice("");
  try{fill(await apiJSON<Settings>("/api/home-assistant/test","POST",{},"Could not send the test message"));onChanged()}
  catch(err){setError(err instanceof Error?err.message:"Could not send the test message")}
  finally{setBusy("")}
 }
 const set=(k:string)=>(e:{target:{value:string}})=>setForm(f=>({...f,[k]:e.target.value}));
 return <form className="table-card settings-form" onSubmit={e=>void save(e)}>
  <details className="ha-guide" open={!s?.host}>
   <summary>How to set up MQTT in Home Assistant (5 steps)</summary>
   <ol>
    <li>In Home Assistant, open <b>Settings → Apps</b> (Add-ons on older versions) <b>→ Install app</b>, install <b>Mosquitto broker</b>, and start it. If the <b>MQTT</b> integration is not set up yet, add it under <b>Settings → Devices &amp; services</b>.</li>
    <li>Create the login for OpenManage: <b>Settings → People → Users → Add user</b>, username <code>openmanage</code> and a strong password. A normal user is enough; it does not need administrator. <code>homeassistant</code> and <code>addons</code> are reserved names.</li>
    <li>Enter the Home Assistant IP address as the broker host and port <code>1883</code>, with TLS off while the Mosquitto app uses its default settings. Use <code>8883</code> with TLS only if that app has certificates configured. Enter the username and password from step 2 and save.</li>
    <li>Press <b>Send test</b>: OpenManage publishes one message to <code>&lt;topic prefix&gt;/test</code> and this page shows whether the broker accepted it. It does not create a Home Assistant notification.</li>
    <li>Switch <b>Publish room counts</b> on. On the next update one sensor per room appears under the <b>OpenManage</b> device; Home Assistant marks them unavailable 15 minutes after OpenManage stops sending.</li>
   </ol>
   <small>The account is only used to publish to the broker; administrator rights are never needed. With the Mosquitto app's default settings every Home Assistant user may connect; if you enabled ACLs, allow this user read/write on the topic and discovery prefixes. Use <code>homeassistant.local</code> only if your network resolves it, as the app container cannot; an external broker needs that broker's own username and password.</small>
  </details>
  <div className="table-meta"><span>Sends only a count per room. The one network target is the broker you enter here. Needs device tracking turned on. Save before you press Send test.</span></div>
  {error&&<div className="error">{error}</div>}{notice&&<div className="notice">{notice}</div>}
  {s&&s.status!==""&&<div className={s.status==="ok"?"notice":"error"} role="status">{s.status==="ok"?"Last attempt worked":"Last attempt failed"}: {s.message} <small>(tried {when(s.last_attempt_at)}, last success {when(s.last_success_at)})</small></div>}
  <label><input type="checkbox" checked={form.enabled} onChange={e=>setForm(f=>({...f,enabled:e.target.checked}))}/> Publish room counts to Home Assistant</label>
  <div className="form-grid">
   <label>Broker host<input aria-label="Broker host" value={form.host} onChange={set("host")} placeholder="192.168.1.20" maxLength={253}/></label>
   <label>Port<input aria-label="Broker port" type="number" min={1} max={65535} value={form.port} onChange={set("port")}/></label>
   <label>Topic prefix<input aria-label="Topic prefix" value={form.topic_prefix} onChange={set("topic_prefix")} maxLength={163}/></label>
   <label>Discovery prefix<input aria-label="Discovery prefix" value={form.discovery_prefix} onChange={set("discovery_prefix")} maxLength={163}/></label>
   <label><span>Username{s?.username_set&&<small> (set)</small>}</span><input aria-label="Broker username" autoComplete="off" value={form.username} onChange={set("username")} placeholder={s?.username_set?"leave empty to keep":""} disabled={form.clear}/></label>
   <label><span>Password{s?.password_set&&<small> (set)</small>}</span><input aria-label="Broker password" type="password" autoComplete="new-password" value={form.password} onChange={set("password")} placeholder={s?.password_set?"leave empty to keep":""} disabled={form.clear}/></label>
  </div>
  {(s?.username_set||s?.password_set)&&<label><input type="checkbox" checked={form.clear} onChange={e=>setForm(f=>({...f,clear:e.target.checked}))}/> Remove the saved username and password</label>}
  <label><input type="checkbox" checked={form.tls} onChange={e=>setForm(f=>({...f,tls:e.target.checked}))}/> Use TLS (recommended)</label>
  {!form.tls&&<div className="notice">Without TLS the password and the counts cross your network in clear text. Use it only on a trusted network.</div>}
  <details><summary>Private CA certificate (optional)</summary>
   <textarea aria-label="CA certificate" rows={5} value={form.ca_pem} onChange={set("ca_pem")} placeholder="-----BEGIN CERTIFICATE-----" spellCheck={false}/>
   <small>For a broker whose certificate comes from your own authority. Certificates are always checked; there is no option to skip that.</small></details>
  <div className="row-actions"><button type="submit" disabled={busy!==""}>Save</button>
   <button type="button" className="secondary" disabled={busy!==""||!s?.host} onClick={()=>void sendTest()}><Send size={14}/> Send test</button></div>
  <p className="field-help">Turning this off, or changing the broker or topic prefix, clears the retained room topics it left on the old broker if it can be reached.</p>
 </form>;
}
