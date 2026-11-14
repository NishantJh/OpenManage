import { useEffect, useState } from "react";
import { Cable, Check, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { Device } from "../types";
import { Button, Card, Field, Select, TextInput, useAutoClear } from "./ui";

type Wiring={port_count:number;uplink_kind:"auto"|"router"|"switch";uplink_name:string;uplink_port:string;local_port:string};

// Optional wiring metadata: the physical port count for the Usage cards and where the uplink
// goes (router or a switch OpenManage does not inventory). Auto means use the topology when
// it points at another enrolled device.
export default function DeviceWiringCard({device,onSaved}:{device:Device;onSaved?:()=>void}){
 const [wiring,setWiring]=useState<Wiring>({port_count:0,uplink_kind:"auto",uplink_name:"",uplink_port:"",local_port:""});
 const [loading,setLoading]=useState(true),[busy,setBusy]=useState(false),[message,setMessage]=useState(""),[error,setError]=useState("");
 useAutoClear(Boolean(message),()=>setMessage(""));
 useEffect(()=>{
  let live=true;
  setLoading(true);setError("");
  apiJSON<Wiring>("/api/devices/"+encodeURIComponent(device.id)+"/wiring","GET",undefined,"Could not load the wiring")
   .then(w=>{if(live)setWiring(w)})
   .catch(e=>{if(live)setError(e instanceof Error?e.message:"Could not load the wiring")})
   .finally(()=>{if(live)setLoading(false)});
  return()=>{live=false};
 },[device.id]);
 async function save(){
  setBusy(true);setError("");setMessage("");
  try{
   const body=device.role==="router"?{...wiring,uplink_kind:"auto" as const,uplink_name:"",uplink_port:""}:wiring;
   const saved=await apiJSON<Wiring>("/api/devices/"+encodeURIComponent(device.id)+"/wiring","PUT",body,"Could not save the wiring");
   setWiring(saved);setMessage("Wiring saved. The Usage cards and Network page use it now.");onSaved?.();
  }catch(e){setError(e instanceof Error?e.message:"Could not save the wiring")}
  finally{setBusy(false)}
 }
 return <Card icon={<Cable size={16}/>} tone="cyan" title="Wiring" subtitle="Optional: the physical port count and where this device's uplink goes.">
  {error&&<div className="error">{error}</div>}
  {message&&<div className="notice"><Check size={14}/> {message}</div>}
  {loading?<p className="muted"><RefreshCw size={14}/> Reading wiring…</p>:<>
   <div className="wiring-grid">
    <Field label="Physical ports" help="0 means auto: only ports OpenManage can read are shown."><TextInput type="number" min={0} max={96} value={String(wiring.port_count)} disabled={busy} onChange={v=>setWiring(w=>({...w,port_count:Math.max(0,Math.min(96,Number(v)||0))}))}/></Field>
    {device.role==="router"?<>
     <div className="wiring-note">This router is the top of your network. Its WAN goes to the internet; record which local port carries it.</div>
     <Field label="Uplink port" help="Shown on the Usage card so the internet port is easy to find."><TextInput value={wiring.local_port} maxLength={64} placeholder="e.g. wan or eth1" disabled={busy} onChange={v=>setWiring(w=>({...w,local_port:v}))}/></Field>
    </>:<>
    <Field label="Uplink goes to" help="The far end is not guessed; Usage labels the uplink from this."><Select value={wiring.uplink_kind} disabled={busy} onChange={v=>setWiring(w=>({...w,uplink_kind:v as Wiring["uplink_kind"]}))} options={[{value:"auto",label:"Auto (use topology)"},{value:"router",label:"Router"},{value:"switch",label:"Switch"}]}/></Field>
    <Field label="LAN uplink port" help="Optional. Leave empty to use the LAN bridge."><TextInput value={wiring.local_port} maxLength={64} placeholder="e.g. lan1 (usually the bridge)" disabled={busy} onChange={v=>setWiring(w=>({...w,local_port:v}))}/></Field>
    {wiring.uplink_kind==="switch"&&<Field label="Switch name"><TextInput value={wiring.uplink_name} maxLength={64} placeholder="e.g. garage switch" disabled={busy} onChange={v=>setWiring(w=>({...w,uplink_name:v}))}/></Field>}
    {wiring.uplink_kind==="switch"&&<Field label="Switch port"><TextInput value={wiring.uplink_port} maxLength={64} placeholder="e.g. port 4" disabled={busy} onChange={v=>setWiring(w=>({...w,uplink_port:v}))}/></Field>}
    </>}
   </div>
   <div className="tools"><Button size="sm" onClick={()=>void save()} disabled={busy}>{busy?"Saving…":"Save wiring"}</Button></div>
  </>}
 </Card>;
}
