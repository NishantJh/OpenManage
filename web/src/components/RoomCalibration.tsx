import { useEffect, useState } from "react";
import { AlertTriangle, Check } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { CalibrationRoom, FloorRoom, WifiClient } from "../types";

// R6: stand in a room with a tracked device and press Calibrate. Each press stores what the
// access points hear from it as one fingerprint of that room. Needs at least two access points
// hearing the device (usteer). Changes nothing on any router.
export default function RoomCalibration({rooms,clients,dirty}:{rooms:FloorRoom[];clients:WifiClient[];dirty:boolean}){
 const [cal,setCal]=useState<CalibrationRoom[]>([]),[client,setClient]=useState(""),[room,setRoom]=useState(""),[busy,setBusy]=useState(false),[msg,setMsg]=useState<{tone:"notice"|"error";text:string}|null>(null);
 // Show every connected device so the phone in your hand is selectable; only those heard by
 // two or more access points can actually be calibrated.
 const tracked=clients.filter(c=>c.connected&&!c.hidden);
 const usable=tracked.filter(c=>(c.signals?.length??0)>=2);
 const picked=tracked.find(c=>c.id===client);
 const pickedSignals=picked?.signals?.length??0;
 const heardBy=[...new Set((picked?.signals??[]).map(s=>s.device_name))].join(", ");
 const apText=(n:number)=>n+" AP"+(n===1?"":"s");
 const roomName=rooms.find(r=>r.id===room)?.name??"this room";
 const roomSamples=cal.find(c=>c.room_id===room)?.samples??0;
 async function load():Promise<CalibrationRoom[]|null>{try{const r=await apiFetch("/api/wifi/calibration");if(r.ok){const data=await r.json() as CalibrationRoom[];setCal(data);return data}}catch{/* shown as empty */}return null}
 useEffect(()=>{void load()},[rooms.length]);
 async function add(){
  if(!picked||pickedSignals<2||!room)return;
  setBusy(true);setMsg(null);
  try{
   await apiJSON("/api/wifi/calibration","POST",{client,room_id:room},"Could not calibrate the room");
   const data=await load(),saved=data?.find(c=>c.room_id===room),next=saved?.samples??((cal.find(c=>c.room_id===room)?.samples??0)+1);
   setMsg({tone:"notice",text:(saved?.ready??next>=3)?roomName+" is calibrated. "+next+" samples — devices heard by two or more access points can be placed here now. Add more from other spots for a better match.":"Sample "+next+" of 3 saved for "+roomName+". Move to another spot in the room and press Calibrate again."});
  }catch(err){setMsg({tone:"error",text:err instanceof Error?err.message:"Could not calibrate the room"})}finally{setBusy(false)}
 }
 async function reset(id:string,name:string){
  if(!window.confirm("Remove the calibration of "+name+"?"))return;
  setBusy(true);setMsg(null);
  try{const r=await apiFetch("/api/wifi/calibration?room_id="+encodeURIComponent(id),"DELETE");if(!r.ok)throw Error();setMsg({tone:"notice",text:"Calibration removed for "+name+"."});await load()}
  catch{setMsg({tone:"error",text:"Could not reset the room."})}finally{setBusy(false)}
 }
 const known=new Set(rooms.map(r=>r.id)),byId=new Map(cal.map(c=>[c.room_id,c]));
 const readyCount=rooms.filter(r=>byId.get(r.id)?.ready).length;
 return <div className="fp-cal">
  <span className="fp-image-title">Room calibration</span>
  <small>Stand in a room with a tracked phone, pick both, and press Calibrate. Three or more presses per room, from different spots, let devices be placed in that room even when two rooms share one access point. Save the floor plan first if you just added the room.</small>
  <div className="fp-place">
   <select className="secondary" aria-label="Device to calibrate with" value={client} onChange={e=>setClient(e.target.value)}><option value="">Device in your hand…</option>{tracked.map(c=><option key={c.id} value={c.id}>{(c.label||c.name||c.mac_hint)+" · "+apText(c.signals?.length??0)}</option>)}</select>
   <select className="secondary" aria-label="Room you are in" value={room} onChange={e=>setRoom(e.target.value)}><option value="">Room you are in…</option>{rooms.map(r=><option key={r.id} value={r.id}>{r.name}</option>)}</select>
   <button className="secondary" disabled={busy||dirty||!picked||pickedSignals<2||!room} title={dirty?"Save the floor plan first":picked&&pickedSignals<2?"Calibration needs two access points":""} onClick={()=>void add()}>Calibrate</button></div>
  {tracked.length===0?<small>No connected device is tracked right now. Turn on device tracking on the Map tab and wait for the next poll.</small>:picked&&pickedSignals<2?<small>{(picked.label||picked.name||"This device")+" is heard by "+apText(pickedSignals)+(heardBy?" ("+heardBy+")":"")+". Calibration needs two; another access point must report it. Check the usteer line on the Map tab."}</small>:usable.length===0?<small>No connected device is heard by two access points right now. Another access point must report it; the usteer line on the Map tab says which APs share data.</small>:null}
  {msg&&<div className={"fp-cal-msg "+msg.tone} role="status">{msg.tone==="notice"?<Check size={15}/>:<AlertTriangle size={15}/>}<span>{msg.text}</span></div>}
  <small className="fp-cal-summary">{rooms.length===0?"":readyCount===rooms.length?"All "+rooms.length+" rooms are calibrated. Devices heard by two or more access points are now matched to these rooms.":readyCount+" of "+rooms.length+" rooms have the three samples needed. More from different spots improve the match."}</small>
  <ul className="fp-cal-list">{rooms.filter(r=>known.has(r.id)).map(r=>{const c=byId.get(r.id),n=c?.samples??0,ready=Boolean(c?.ready);return <li key={r.id} className={ready?"ready":""}><span className="fp-cal-name">{ready&&<Check size={13}/>}{r.name}</span><small>{c?(ready?"Ready · "+n+" sample"+(n===1?"":"s"):n+" of 3 samples"):"Not calibrated"}</small><span className="fp-cal-dots" aria-hidden="true">{[0,1,2].map(i=><i key={i} className={i<Math.min(n,3)?"on":""}/>)}</span>{c&&<button className="secondary" disabled={busy} onClick={()=>void reset(r.id,r.name)}>Reset</button>}</li>})}</ul>
 </div>
}
