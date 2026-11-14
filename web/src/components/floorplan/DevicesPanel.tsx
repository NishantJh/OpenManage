import { Eye, EyeOff, Trash2, Wifi } from "lucide-react";
import { Button, Field, Select, timeAgo } from "../ui";
import ApPollStatus from "../ApPollStatus";
import type { Device, FloorPlan as Plan, FloorRoom, WifiClient, WifiClientEvent } from "../../types";
import PlacementDetail from "./PlacementDetail";
import { bars } from "./geometry";

// The Devices list and roaming history beside the map.
export default function DevicesPanel({clients,events,devices,plan,tracking,isAdmin,canEdit,nameOf,namedRoom,patchClient,clearClients}:{clients:WifiClient[];events:WifiClientEvent[];devices:Device[];plan:Plan;tracking:boolean;isAdmin:boolean;canEdit:boolean;nameOf:(id:string)=>string;namedRoom:(c:WifiClient)=>FloorRoom|undefined;patchClient:(c:WifiClient,change:{label?:string;hidden?:boolean;pinned_room_id?:string})=>Promise<void>;clearClients:()=>Promise<void>}){
 const connectedCount=clients.filter(c=>c.connected).length;
 const eventText=(e:WifiClientEvent)=>e.kind==="roam"?"roamed"+(e.from_device_id?" from "+nameOf(e.from_device_id):"")+" to "+(e.to_device_id?nameOf(e.to_device_id):"another AP"):e.kind==="connect"?"joined "+(e.to_device_id?nameOf(e.to_device_id):"the network"):"left "+(e.from_device_id?nameOf(e.from_device_id):"the network");
 return <aside className="fp-card fp-side">
    <div className="fp-side-head"><div><h3>Devices</h3><small>{clients.length===0?(tracking?"Waiting for the first poll":"Tracking is off"):connectedCount+" connected · "+clients.length+" seen in 24 h"}</small></div>{isAdmin&&clients.length>0&&<Button variant="secondary" ariaLabel="Clear device data" title="Clear device data" onClick={()=>void clearClients()}><Trash2 size={14}/> Clear tracked devices</Button>}</div>
    <ApPollStatus devices={devices} tracking={tracking}/>
    {clients.length===0&&<div className="fp-blank"><Wifi size={22}/><p>{tracking?"Connected devices will appear here after the next poll.":"Turn on tracking to see which devices are connected to which access point, and where they roamed."}</p></div>}
    <ul className="fp-devices">{clients.map(c=><li key={c.id} className={c.hidden?"hidden":""}>
     <i className={"fp-dot "+(c.connected?"on":"off")} title={c.connected?"Connected":"Not connected"}/>
     <div className="fp-device-main">{canEdit?<input aria-label={"Name for "+c.mac_hint} maxLength={60} defaultValue={c.label} placeholder={c.name||"Unknown device"} onBlur={e=>{const v=e.target.value.trim();if(v!==c.label)void patchClient(c,{label:v})}}/>:<b>{c.label||c.name||"Unknown device"}</b>}
      <small>{c.connected?nameOf(c.device_id):"Last on "+nameOf(c.device_id)} · {c.mac_hint}</small></div>
     <div className="fp-device-meta">{c.connected&&<span className="fp-bars" title={c.signal_dbm!==null?c.signal_dbm+" dBm":"No signal reading"}>{[1,2,3,4].map(n=><i key={n} className={n<=bars(c.signal_dbm)?"on":""} style={{height:3+n*3}}/>)}</span>}<small>{c.connected?"now":timeAgo(c.last_seen)}</small></div>
     <PlacementDetail c={c}/>
     {c.room_source==="calibrated"&&<small className="fp-room-src">Room matched from calibration</small>}
     {c.room_source==="home_assistant"&&<small className="fp-room-src">Room set in Home Assistant</small>}
     {c.room_source==="pin"&&<small className="fp-room-src">Room set by you (Usually in)</small>}
     {namedRoom(c)&&<small className="fp-room-src">Room guessed from its name</small>}
     {canEdit&&plan.rooms.length>0&&<div className="fp-pin"><Field label="Usually in"><Select size="sm" ariaLabel={"Usual room for "+(c.label||c.name||c.mac_hint)} value={c.pinned_room_id||namedRoom(c)?.id||""} onChange={v=>void patchClient(c,{pinned_room_id:v})} options={[{value:"",label:"no room"},...plan.rooms.map(r=>({value:r.id,label:r.name}))]}/></Field></div>}
     {canEdit&&<Button size="sm" variant="secondary" className="fp-map-toggle" ariaLabel={(c.hidden?"Show ":"Hide ")+(c.label||c.name||c.mac_hint)+" on the map"} onClick={()=>void patchClient(c,{hidden:!c.hidden})} icon={c.hidden?<Eye size={14}/>:<EyeOff size={14}/>}>{c.hidden?"Show on map":"Hide from map"}</Button>}
    </li>)}</ul>
    {events.length>0&&<><h3 className="fp-sub">Roaming history</h3><ul className="fp-timeline">{events.map(e=><li key={e.id} className={e.kind}><i/><div><span><b>{e.label||"Unknown device"}</b> {eventText(e)}</span><small>{timeAgo(e.at)}{e.signal_dbm!==null?" · "+e.signal_dbm+" dBm":""}</small></div></li>)}</ul></>}
   </aside>;
}
