import { askAdminPassword } from "./AdminPasswordPrompt";
import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Plus, RefreshCw, KeyRound, UserX, UserCheck, Users } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { Role, UserRecord } from "../types";
import PasswordModal from "./PasswordModal";
import { Button, Card, DataTable, EmptyState, StatusPill, timeAgo, useAutoClear, useConfirm } from "./ui";

const roleLabel:Record<Role,string>={admin:"Administrator",operator:"Operator",readonly:"Read-only"};

// Administrator-only. The server enforces every rule here (including keeping one
// active administrator); the UI only avoids offering actions on your own account.
export default function UsersSection({currentUsername,onChanged}:{currentUsername:string;onChanged:()=>void}){
 const [users,setUsers]=useState<UserRecord[]>([]),[loading,setLoading]=useState(true),[message,setMessage]=useState<{text:string;tone:"notice"|"error"}|null>(null),[busyId,setBusyId]=useState("");
 const [showAdd,setShowAdd]=useState(false),[form,setForm]=useState({username:"",role:"operator" as Role,password:""}),[saving,setSaving]=useState(false),[resetTarget,setResetTarget]=useState<UserRecord|null>(null);
 const {confirm,dialog}=useConfirm();
 useAutoClear(message?.tone==="notice",()=>setMessage(null));
 async function load(){setLoading(true);try{const r=await apiFetch("/api/users");if(!r.ok)throw Error();setUsers(await r.json())}catch{setMessage({tone:"error",text:"Could not load users."})}finally{setLoading(false)}}
 useEffect(()=>{void load()},[]);
 async function update(u:UserRecord,change:{role?:Role;disabled?:boolean},done:string){setBusyId(u.id);setMessage(null);try{const pw=change.role?await askAdminPassword("Changing a role changes what "+u.username+" can do."):undefined;if(change.role&&!pw){setBusyId("");return}const data=await apiJSON<UserRecord>("/api/users/"+u.id,"PATCH",pw?{...change,admin_password:pw}:change,"Could not update "+u.username);setUsers(prev=>prev.map(x=>x.id===u.id?data:x));setMessage({tone:"notice",text:done});onChanged()}catch(e){setMessage({tone:"error",text:e instanceof Error?e.message:"Could not update "+u.username})}finally{setBusyId("")}}
 async function add(e:FormEvent){e.preventDefault();setSaving(true);setMessage(null);try{const pw=await askAdminPassword("Adding a user gives them access.");if(!pw){setSaving(false);return}const data=await apiJSON<UserRecord>("/api/users","POST",{...form,admin_password:pw},"Could not add user");setUsers(prev=>[...prev,data]);setShowAdd(false);setForm({username:"",role:"operator",password:""});setMessage({tone:"notice",text:"User "+data.username+" added."});onChanged()}catch(e){setMessage({tone:"error",text:e instanceof Error?e.message:"Could not add user"})}finally{setSaving(false);setForm(prev=>({...prev,password:""}))}}
 return <div className="ui-stack">
 <Card icon={<Users size={16}/>} tone="pink" title="People" subtitle="Who can sign in, and what they may do. Changes sign the affected user out." action={<div className="ui-card-actions"><Button size="sm" icon={<RefreshCw size={14}/>} busy={loading} onClick={()=>void load()}>Refresh</Button><Button size="sm" variant="primary" icon={<Plus size={14}/>} onClick={()=>{setMessage(null);setShowAdd(true)}}>Add user</Button></div>}>
 {message&&<div className={message.tone}>{message.text}<button onClick={()=>setMessage(null)}>Dismiss</button></div>}
 <DataTable rows={users} rowKey={u=>u.id} empty={loading?<div className="muted">Loading users.</div>:<EmptyState icon={<Users size={20}/>} tone="pink" title="No people yet." action={<Button variant="primary" icon={<Plus size={16}/>} onClick={()=>setShowAdd(true)}>Add user</Button>}/>} columns={[
  {key:"user",label:"User",render:u=>{const self=u.username===currentUsername;return <div className="ui-home-device"><span className="ui-avatar">{u.username.slice(0,2).toUpperCase()}</span><span><b>{u.username}</b>{self&&<small>You</small>}</span></div>}},
  {key:"role",label:"Role",render:u=>{const self=u.username===currentUsername;return <select aria-label={"Role for "+u.username} className="secondary" value={u.role} disabled={self||busyId===u.id} title={self?"Ask another administrator to change your role":undefined} onChange={async e=>{const next=e.target.value as Role;if(!await confirm({title:"Change role?",body:"Change "+u.username+"'s role to "+roleLabel[next]+"? Their sessions will be signed out.",confirmLabel:"Change role"})){e.target.value=u.role;return}void update(u,{role:next},u.username+" is now "+roleLabel[next].toLowerCase()+".")}}>{(Object.keys(roleLabel) as Role[]).map(r=><option key={r} value={r}>{roleLabel[r]}</option>)}</select>}},
  {key:"status",label:"Status",render:u=><StatusPill tone={u.disabled?"bad":"ok"}>{u.disabled?"Disabled":"Active"}</StatusPill>},
  {key:"created",label:"Created",render:u=>timeAgo(u.created_at)},
  {key:"actions",label:"",render:u=>{const self=u.username===currentUsername;return <div className="row-actions">{!self&&<button className="row-action" title="Reset password" aria-label={"Reset password for "+u.username} onClick={()=>{setMessage(null);setResetTarget(u)}}><KeyRound size={15}/></button>}{!self&&<button className="row-action" title={u.disabled?"Re-enable":"Disable"} aria-label={(u.disabled?"Enable ":"Disable ")+u.username} disabled={busyId===u.id} onClick={()=>void update(u,{disabled:!u.disabled},u.username+(u.disabled?" re-enabled.":" disabled and signed out."))}>{u.disabled?<UserCheck size={15}/>:<UserX size={15}/>}</button>}</div>}},
 ]}/>
 </Card>
 {showAdd&&<div className="overlay" onMouseDown={e=>{if(e.target===e.currentTarget)setShowAdd(false)}}><form className="modal" onSubmit={add}><div className="modal-head"><div><div className="eyebrow">ACCESS</div><h2>Add a user</h2><p>Share the password with them through a trusted channel.</p></div><button type="button" className="close" aria-label="Close" onClick={()=>setShowAdd(false)}>×</button></div>
 <label>Username<input required autoFocus maxLength={64} pattern="[A-Za-z0-9][A-Za-z0-9._\-]*" value={form.username} onChange={e=>setForm({...form,username:e.target.value})} placeholder="e.g. alex"/><small className="field-help">Letters, digits, dots, dashes and underscores.</small></label>
 <label>Role<select className="secondary" value={form.role} onChange={e=>setForm({...form,role:e.target.value as Role})}>{(Object.keys(roleLabel) as Role[]).map(r=><option key={r} value={r}>{roleLabel[r]}</option>)}</select></label>
 <label>Initial password<input type="password" autoComplete="new-password" required minLength={12} maxLength={72} value={form.password} onChange={e=>setForm({...form,password:e.target.value})}/><small className="field-help">12 to 72 characters. They can change it after signing in.</small></label>
 <div className="modal-actions"><button type="button" className="secondary" onClick={()=>setShowAdd(false)}>Cancel</button><button className="primary" disabled={saving}>{saving?"Saving…":<><Plus size={15}/> Add user</>}</button></div></form></div>}
 {resetTarget&&<PasswordModal target={resetTarget} onClose={()=>setResetTarget(null)} onDone={text=>{setResetTarget(null);setMessage({tone:"notice",text});onChanged()}}/>}
 {dialog}
 </div>;
}
