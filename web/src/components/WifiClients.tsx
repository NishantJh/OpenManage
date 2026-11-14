import { useEffect, useState } from "react";
import { Users } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, WifiClient } from "../types";
import { Button, Callout, Card, DataTable, EmptyState, StatusPill, timeAgo } from "./ui";
import WhyDrawer from "./clients/WhyDrawer";

export default function WifiClients({devices}:{devices:Device[]}){
 const [clients,setClients]=useState<WifiClient[]|null>(null),[error,setError]=useState("");
 const [why,setWhy]=useState<WifiClient|null>(null);
 useEffect(()=>{let live=true;apiJSON<WifiClient[]>("/api/wifi-clients","GET",undefined,"Could not load Wi-Fi clients").then(c=>{if(live)setClients(c)}).catch(e=>{if(live)setError(e instanceof Error?e.message:"Could not load Wi-Fi clients")});return()=>{live=false}},[]);
 const apName=(id:string)=>devices.find(d=>d.id===id)?.name??"-";
 const connected=clients?.filter(c=>c.connected).length??0;
 return <Card icon={<Users size={16}/>} tone="violet" title="Wi-Fi clients" subtitle={clients?connected+" connected of "+clients.length+" tracked":"Client tracking may be off"}>
  {error&&<Callout tone="error">{error}</Callout>}
  <DataTable rows={clients??[]} rowKey={c=>c.id} empty={clients?<EmptyState icon={<Users size={20}/>} tone="violet" title="No Wi-Fi clients tracked yet. Turn on client tracking on the Map page."/>:<div className="muted">Loading clients.</div>} columns={[
   {key:"client",label:"Client",render:c=><div><b>{c.label||c.name||"Unnamed device"}</b><small className="muted mono">{c.mac_hint}</small></div>},
   {key:"ap",label:"Access point",render:c=>apName(c.device_id)},
   {key:"status",label:"Status",render:c=><StatusPill tone={c.connected?"ok":"mute"}>{c.connected?"Connected":"Seen recently"}</StatusPill>},
   {key:"signal",label:"Signal",className:"num",render:c=>c.signal_dbm===null?"-":c.signal_dbm+" dBm"},
   {key:"seen",label:"Last seen",render:c=>timeAgo(c.last_seen)},
   {key:"why",label:"",render:c=><Button size="sm" variant="ghost" ariaLabel={"Why: "+(c.label||c.name||"unnamed device")} onClick={()=>setWhy(c)}>Why?</Button>},
  ]}/>
  {why&&<WhyDrawer clientId={why.id} label={why.label||why.name||"Device"} onClose={()=>setWhy(null)}/>}
 </Card>;
}
