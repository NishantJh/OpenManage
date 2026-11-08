import { useEffect, useState } from "react";
import { apiFetch } from "../api";
import type { Device } from "../types";

type PollStatus={device_id:string;polled_at:string;ok:boolean;error?:string;clients:number;usteer?:boolean;usteer_clients?:number;usteer_truncated?:boolean};

// Lists access points whose latest Wi-Fi poll failed, so an AP with no devices on the map is
// explained instead of silently empty. The status lives in server memory and refills after the
// next poll; it shows nothing while every AP is read fine.
export default function ApPollStatus({devices,tracking}:{devices:Device[];tracking:boolean}){
 const [status,setStatus]=useState<PollStatus[]>([]),[error,setError]=useState("");
 useEffect(()=>{if(!tracking)return;let live=true;const load=async()=>{try{const r=await apiFetch("/api/wifi-clients/status");if(r.ok&&live){setStatus(await r.json());setError("")}else if(live)setError("Could not read the access-point poll status.")}catch{if(live)setError("Could not read the access-point poll status.")}};void load();const t=setInterval(()=>void load(),60000);return()=>{live=false;clearInterval(t)}},[tracking]);
 const absent=new Set(devices.filter(d=>d.wifi_absent).map(d=>d.id));
 const visible=status.filter(s=>!absent.has(s.device_id));
 const bad=visible.filter(s=>!s.ok),good=visible.filter(s=>s.ok);
 if(!tracking)return null;
 const name=(id:string)=>devices.find(d=>d.id===id)?.name??"Unknown access point";
 const withU=good.filter(s=>s.usteer&&!s.usteer_truncated),withoutU=good.filter(s=>!s.usteer),cutU=good.filter(s=>s.usteer_truncated);
 return <>{error&&<ul className="fp-poll-problems" aria-label="Poll status unavailable"><li>{error}</li></ul>}{bad.length>0&&<ul className="fp-poll-problems" aria-label="Access points that could not be read">{bad.map(s=><li key={s.device_id}><b>{name(s.device_id)}</b> could not be read: {s.error||"unknown problem"}. Its devices are not updating.</li>)}</ul>}
  {good.length>0&&<p className="fp-usteer" aria-label="usteer status">{withU.length>0&&<><b>usteer</b> data from {withU.map(s=>name(s.device_id)).join(", ")}. </>}{cutU.length>0&&<>usteer data from {cutU.map(s=>name(s.device_id)).join(", ")} was too large and was skipped this time. </>}{withoutU.length>0&&<>No usteer on {withoutU.map(s=>name(s.device_id)).join(", ")}{withU.length===0?": devices are placed in the room of the access point they are connected to. Install usteer on your access points for better placement.":"."}</>}</p>}</>
}
