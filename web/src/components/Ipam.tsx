import { useEffect, useMemo, useState } from "react";
import { RefreshCw, Search } from "lucide-react";
import { apiJSON } from "../api";
import type { IpamView } from "../types";

const sourceLabel:Record<string,string>={lease:"DHCP lease",reservation:"Reservation",neighbour:"Neighbour table",managed_device:"Managed device"};

function ago(iso:string){const s=Math.max(0,(Date.now()-new Date(iso).getTime())/1000);return s<60?"just now":s<3600?Math.floor(s/60)+" min ago":s<86400?Math.floor(s/3600)+" h ago":Math.floor(s/86400)+" d ago"}

// Read-only address list built from each DHCP host's latest snapshot plus the lease and
// neighbour tables seen by the last client poll. Nothing here changes a device.
export default function Ipam(){
 const [view,setView]=useState<IpamView|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(true),[query,setQuery]=useState("");
 async function load(){
  setLoading(true);setError("");
  try{setView(await apiJSON<IpamView>("/api/ipam","GET",undefined,"Could not load addresses"))}
  catch(e){setError(e instanceof Error?e.message:"Could not load addresses")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[]);
 const q=query.trim().toLowerCase();
 const rows=useMemo(()=>(view?.addresses??[]).filter(a=>!q||[a.ip,a.hostname,a.subnet,...(a.mac_hints??[a.mac_hint]),...a.seen_on,...a.sources.map(s=>sourceLabel[s]??s)].join(" ").toLowerCase().includes(q)),[view,q]);
 return <div className="ipam">
  {error&&<div className="error">{error}</div>}
  {view?.notes.map(n=><div className="notice" key={n}>{n}</div>)}
  <div className="section-head"><div><h2>Subnets</h2><p>From each DHCP host's latest saved snapshot.</p></div></div>
  <div className="table-card table-scroll"><table><thead><tr><th>DEVICE</th><th>INTERFACE</th><th>NETWORK</th><th>ROUTER ADDRESS</th><th>DHCP POOL</th></tr></thead><tbody>
   {view?.subnets.map(s=><tr key={s.device_id+s.interface+s.cidr}><td>{s.device_name}</td><td>{s.interface}</td><td><code>{s.cidr}</code></td><td><code>{s.router_address}</code></td><td>{s.pool_start?<code>{s.pool_start} – {s.pool_end}</code>:<span className="muted">none</span>}</td></tr>)}
   {view&&view.subnets.length===0&&!loading&&<tr><td colSpan={5} className="muted">No subnets found yet.</td></tr>}
  </tbody></table></div>
  <div className="section-head" style={{marginTop:24}}><div><h2>Addresses</h2><p>Each address and which sources know about it. MACs are partly hidden.</p></div>
   <div className="tools"><div className="search"><Search size={16}/><input aria-label="Filter addresses" placeholder="Filter addresses..." value={query} onChange={e=>setQuery(e.target.value)}/></div><button className="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14}/> Refresh</button></div></div>
  <div className="table-card table-scroll"><table><thead><tr><th>ADDRESS</th><th>HOSTNAME</th><th>MAC</th><th>SOURCES</th><th>SEEN ON</th><th>LAST SEEN</th><th>SUBNET</th><th>POOL</th></tr></thead><tbody>
   {rows.map(a=><tr key={a.ip}><td><code>{a.ip}</code></td><td>{a.hostname||<span className="muted">–</span>}</td>
    <td>{(a.mac_hints??(a.mac_hint?[a.mac_hint]:[])).map((h,i)=><div key={i}><code>{h}</code></div>)}</td>
    <td>{a.sources.map(s=><span className="ipam-source" key={s}>{sourceLabel[s]??s}</span>)}</td>
    <td>{a.seen_on.join(", ")||<span className="muted">–</span>}</td>
    <td title={a.last_seen?new Date(a.last_seen).toLocaleString():undefined}>{a.last_seen?ago(a.last_seen):<span className="muted">not seen live</span>}</td>
    <td>{a.subnet?<code>{a.subnet}</code>:<span className="muted">–</span>}</td>
    <td>{a.in_pool?"In DHCP pool":""}</td></tr>)}
   {view&&rows.length===0&&!loading&&<tr><td colSpan={8} className="muted">{view.addresses.length?"No addresses match the filter.":"No addresses known yet."}</td></tr>}
  </tbody></table></div>
 </div>;
}
