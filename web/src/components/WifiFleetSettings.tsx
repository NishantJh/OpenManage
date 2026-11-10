import { useCallback, useEffect, useState } from "react";
import { Wifi } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, SharedEntry, WifiSharedNetwork } from "../types";
import { Card } from "./ui";

const bandLabel:Record<string,string>={"2g":"2.4 GHz","5g":"5 GHz","6g":"6 GHz"};
const pmfLabel:Record<string,string>={"0":"Off","1":"Optional","2":"Required"};

export default function WifiFleetSettings({devices,onChanged}:{devices:Device[];onChanged?:()=>void}){
 const [networks,setNetworks]=useState<WifiSharedNetwork[]>([]),[entries,setEntries]=useState<SharedEntry[]>([]);
 const [key,setKey]=useState(""),[scope,setScope]=useState("all"),[value,setValue]=useState("1");
 const [busy,setBusy]=useState(false),[error,setError]=useState("");
 const load=useCallback(async()=>{
  try{const d=await apiJSON<{networks:WifiSharedNetwork[];entries:SharedEntry[]}>("/api/shared-settings/wifi","GET",undefined,"Could not load Wi-Fi shared settings");setNetworks(d.networks);setEntries(d.entries);setKey(k=>k||d.networks[0]?.key||"")}
  catch(e){setError(e instanceof Error?e.message:"Could not load Wi-Fi shared settings")}
 },[]);
 useEffect(()=>{void load()},[load]);
 const scopeBody=(s:string)=>s==="all"?{scope_kind:"all",scope_ref:""}:s==="router"||s==="ap"?{scope_kind:"role",scope_ref:s}:{scope_kind:"device",scope_ref:s};
 const scopeName=(e:SharedEntry)=>e.scope_kind==="all"?"All devices":e.scope_kind==="role"?(e.scope_ref==="router"?"Router":"Access points"):(devices.find(d=>d.id===e.scope_ref)?.name??"One device");
 const label=(e:SharedEntry)=>{const n=networks.find(x=>x.key===e.key);return n?n.ssid+" ("+bandLabel[n.band]+") 802.11w":e.key};
 async function call(fn:()=>Promise<unknown>,fallback:string){setBusy(true);setError("");try{await fn();await load();onChanged?.()}catch(e){setError(e instanceof Error?e.message:fallback)}finally{setBusy(false)}}
 const save=()=>call(()=>apiJSON("/api/shared-settings","PUT",{key,...scopeBody(scope),value},"Could not save the Wi-Fi setting"),"Could not save the Wi-Fi setting");
 const remove=(e:SharedEntry)=>call(()=>apiJSON("/api/shared-settings","DELETE",{key:e.key,scope_kind:e.scope_kind,scope_ref:e.scope_ref},"Could not remove the Wi-Fi setting"),"Could not remove the Wi-Fi setting");
 return <Card icon={<Wifi size={16}/>} tone="violet" title="Wi-Fi shared settings" subtitle="Management frame protection (802.11w) for one network and band, mapped to each device's own radio sections.">
  {error&&<div className="error">{error}</div>}
  {networks.length===0?<p className="muted">No Wi-Fi network is known from the saved snapshots yet. Capture a device snapshot first.</p>:<>
   <div className="tools" style={{flexWrap:"wrap"}}>
    <select aria-label="Wi-Fi network" className="secondary" value={key} onChange={e=>setKey(e.target.value)} disabled={busy}>{networks.map(n=><option key={n.key} value={n.key}>{n.ssid} ({bandLabel[n.band]??n.band})</option>)}</select>
    <select aria-label="Applies to" className="secondary" value={scope} onChange={e=>setScope(e.target.value)} disabled={busy}><option value="all">All devices</option><option value="router">Router only</option><option value="ap">Access points only</option>{devices.map(d=><option key={d.id} value={d.id}>{d.name} only</option>)}</select>
    <select aria-label="802.11w" className="secondary" value={value} onChange={e=>setValue(e.target.value)} disabled={busy}><option value="0">Off</option><option value="1">Optional</option><option value="2">Required</option></select>
    <button className="secondary" onClick={()=>void save()} disabled={busy||!key}>Save Wi-Fi setting</button>
   </div>
   <small>Changing 802.11w restarts the radios and disconnects clients. Older clients may not reconnect when it is Required.</small>
   {entries.length>0&&<ul>{entries.map(e=><li key={e.key+e.scope_kind+e.scope_ref}>{label(e)} ({scopeName(e)}): <span className="config-value">{pmfLabel[e.value]??e.value}</span> <button className="secondary" onClick={()=>void remove(e)} disabled={busy}>Remove</button></li>)}</ul>}
  </>}
 </Card>;
}
