import { useEffect, useState } from "react";
import { apiFetch, apiJSON } from "../api";
import type { CalibrationRoom, FloorRoom, WifiClient } from "../types";

// R6: stand in a room with a tracked device and press Calibrate. Each press stores what the
// access points hear from it as one fingerprint of that room. Needs at least two access points
// hearing the device (usteer). Changes nothing on any router.
export default function RoomCalibration({rooms,clients,dirty}:{rooms:FloorRoom[];clients:WifiClient[];dirty:boolean}){
 const [cal,setCal]=useState<CalibrationRoom[]>([]),[client,setClient]=useState(""),[room,setRoom]=useState(""),[busy,setBusy]=useState(false),[msg,setMsg]=useState("");
 const usable=clients.filter(c=>c.connected&&(c.signals?.length??0)>=2&&!c.hidden);
 async function load(){try{const r=await apiFetch("/api/wifi/calibration");if(r.ok)setCal(await r.json())}catch{/* shown as empty */}}
 useEffect(()=>{void load()},[rooms.length]);
 async function add(){setBusy(true);setMsg("");try{await apiJSON("/api/wifi/calibration","POST",{client,room_id:room},"Could not calibrate the room");setMsg("Saved. Move around the room and press again for a better match.");await load()}catch(err){setMsg(err instanceof Error?err.message:"Could not calibrate the room")}finally{setBusy(false)}}
 async function reset(id:string,name:string){if(!window.confirm("Remove the calibration of "+name+"?"))return;setBusy(true);try{const r=await apiFetch("/api/wifi/calibration?room_id="+encodeURIComponent(id),"DELETE");if(!r.ok)throw Error();await load()}catch{setMsg("Could not reset the room.")}finally{setBusy(false)}}
 const known=new Set(rooms.map(r=>r.id)),byId=new Map(cal.map(c=>[c.room_id,c]));
 return <div className="fp-cal">
  <span className="fp-image-title">Room calibration</span>
  <small>Stand in a room with a tracked phone, pick both, and press Calibrate. Three or more presses per room, from different spots, let devices be placed in that room even when two rooms share one access point. Save the floor plan first if you just added the room.</small>
  <div className="fp-place">
   <select className="secondary" aria-label="Device to calibrate with" value={client} onChange={e=>setClient(e.target.value)}><option value="">Device in your hand…</option>{usable.map(c=><option key={c.id} value={c.id}>{c.label||c.name||c.mac_hint}</option>)}</select>
   <select className="secondary" aria-label="Room you are in" value={room} onChange={e=>setRoom(e.target.value)}><option value="">Room you are in…</option>{rooms.map(r=><option key={r.id} value={r.id}>{r.name}</option>)}</select>
   <button className="secondary" disabled={busy||dirty||!client||!room} title={dirty?"Save the floor plan first":""} onClick={()=>void add()}>Calibrate</button></div>
  {usable.length===0&&<small>No device is heard by two access points right now. Install usteer on your access points and wait for the next poll.</small>}
  {msg&&<small role="status">{msg}</small>}
  <ul className="fp-cal-list">{rooms.filter(r=>known.has(r.id)).map(r=>{const c=byId.get(r.id);return <li key={r.id}><span>{r.name}</span><small>{c?c.samples+" sample"+(c.samples===1?"":"s")+(c.ready?" · active":" · needs 3"):"not calibrated"}</small>{c&&<button className="secondary" disabled={busy} onClick={()=>void reset(r.id,r.name)}>Reset</button>}</li>})}</ul>
 </div>
}
