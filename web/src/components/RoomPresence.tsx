import { useEffect, useState } from "react";
import { Field, Select } from "./ui";
import { Clock, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { RoomStays } from "../types";

const RANGES:[string,string,number][]=[["24h","Last 24 hours",24],["7d","Last 7 days",168],["30d","Last 30 days",720]];
const dur=(s:number)=>{const m=Math.round(s/60);if(m<1)return s>0?"under 1 min":"0 min";if(m<60)return m+" min";const h=Math.floor(m/60);return h+" h"+(m%60?" "+(m%60)+" min":"")};
const at=(iso:string)=>new Date(iso).toLocaleString([],{month:"short",day:"numeric",hour:"2-digit",minute:"2-digit"});

// Time spent in each room, from the placement the floor plan already shows (the room of the
// access point that hears a device best, after the hold that stops flicker). Read-only; any
// signed-in role can see it. Devices appear by their label and masked address only.
export default function RoomPresence(){
 const [range,setRange]=useState("24h"),[data,setData]=useState<RoomStays|null>(null),[client,setClient]=useState(""),[error,setError]=useState(""),[loading,setLoading]=useState(true);
 async function load(){
  setLoading(true);setError("");
  try{
   const hours=RANGES.find(r=>r[0]===range)?.[2]??24,to=new Date(),from=new Date(to.getTime()-hours*3600000);
   const q=new URLSearchParams({from:from.toISOString(),to:to.toISOString()});if(client)q.set("client",client);
   setData(await apiJSON<RoomStays>("/api/wifi/room-stays?"+q.toString(),"GET",undefined,"Could not load room history"));
  }catch(e){setError(e instanceof Error?e.message:"Could not load room history")}
  finally{setLoading(false)}
 }
 useEffect(()=>{void load()},[range,client]);
 const picked=data?.clients.find(c=>c.id===client);
 return <div className="table-card room-presence">
  <div className="table-meta"><span>Time spent in each room, from where the floor plan places each device. Times add up across devices, so a room can exceed the range. History is kept 30 days.</span>
   <Field label="Range"><Select ariaLabel="Range" value={range} onChange={setRange} options={RANGES.map(r=>({value:r[0],label:r[1]}))}/></Field>
   <button className="secondary" onClick={()=>void load()} disabled={loading}><RefreshCw size={14}/> Refresh</button></div>
  {error&&<div className="error">{error}</div>}
  {data&&data.rooms.length===0&&!loading&&<div className="notice"><Clock size={14}/> No room history in this range yet. Turn on device tracking and draw rooms with access points on the floor plan.</div>}
  {data&&data.rooms.length>0&&<table aria-label="Time spent per room"><thead><tr><th>Room</th><th>Time (all devices)</th><th>Visits</th><th>Devices</th></tr></thead>
   <tbody>{data.rooms.map(r=><tr key={r.room_id}><td>{r.room_name}</td><td>{dur(r.seconds)}</td><td>{r.entries}</td><td>{r.clients}</td></tr>)}</tbody></table>}
  {data&&data.clients.length>0&&<table aria-label="Time spent per device"><thead><tr><th>Device</th><th>Rooms</th><th>Time</th><th>Visits</th><th/></tr></thead>
   <tbody>{data.clients.map(c=><tr key={c.id}><td>{c.label||"Unknown device"} <small>{c.mac_hint}</small></td><td>{c.rooms.map(r=>r.room_name+" "+dur(r.seconds)).join(", ")}</td><td>{dur(c.seconds)}</td><td>{c.entries}</td>
    <td><button className="secondary" aria-pressed={client===c.id} onClick={()=>setClient(client===c.id?"":c.id)}>{client===c.id?"Hide timeline":"Timeline"}</button></td></tr>)}</tbody></table>}
  {client&&data&&<div className="room-timeline"><b>Timeline{picked?": "+(picked.label||"Unknown device"):""}</b>
   {data.timeline.length===0?<p><small>No stays in this range.</small></p>:<ul aria-label="Room timeline">{data.timeline.map((s,i)=><li key={i}>{s.room_name}: {at(s.started_at)} to {s.ended_at?at(s.ended_at):"now"} ({dur(s.seconds)})</li>)}</ul>}</div>}
 </div>;
}
