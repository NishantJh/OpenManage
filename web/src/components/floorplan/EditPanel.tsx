import type { RefObject } from "react";
import { Plus, Trash2 } from "lucide-react";
import { Button, Select, TextInput } from "../ui";
import type { Device, FloorPlan as Plan, FloorRoom } from "../../types";
import PictureControls from "./PictureControls";
import SizeInput from "./SizeInput";
import { latch } from "./geometry";
import type { Unit } from "./units";

// Edit mode: plan picture, room names and sizes, access point placement.
export default function EditPanel({unit,editCard,plan,change,patchRoom,addRoom,canEdit,imgBusy,uploadImage,cropping,applyCrop,setDraft,startCrop,adjust,setAdjust,removeImage,nameOf,pick,setPick,unplaced,place}:{unit:Unit;editCard:RefObject<HTMLDivElement|null>;plan:Plan;change:(p:Plan)=>void;patchRoom:(id:string,p:Partial<FloorRoom>)=>void;addRoom:()=>void;canEdit:boolean;imgBusy:boolean;uploadImage:(f:File)=>Promise<void>;cropping:boolean;applyCrop:()=>void;setDraft:(d:null)=>void;startCrop:()=>void;adjust:boolean;setAdjust:(v:boolean)=>void;removeImage:()=>Promise<void>;nameOf:(id:string)=>string;pick:string;setPick:(v:string)=>void;unplaced:Device[];place:()=>void}){
 return   <div ref={editCard} className="fp-card fp-edit">
   <div className="fp-edit-top"><div><h3>Plan image, rooms and access points</h3><small>Set the picture width, draw rooms, then place access points. Changes are saved with Save above.</small></div><Button variant="secondary" onClick={addRoom}><Plus size={15}/> Add room</Button></div>
   <div className="fp-edit-grid">
    <PictureControls {...{unit,plan,imgBusy,uploadImage,cropping,applyCrop,setDraft,canEdit,startCrop,change,latch,adjust,setAdjust,removeImage}}/>
    {plan.rooms.length>0&&<div className="fp-edit-head"><span>Room</span><span>Width ({unit})</span><span>Height ({unit})</span><span/></div>}
    {plan.rooms.map(r=><div className="fp-edit-row" key={r.id}><TextInput size="sm" ariaLabel="Room name" dataRoom={r.id} maxLength={60} value={r.name} onChange={v=>patchRoom(r.id,{name:v})}/><SizeInput unit={unit} label={r.name+" width"} value={r.w} onCommit={w=>patchRoom(r.id,{w})}/><SizeInput unit={unit} label={r.name+" height"} value={r.h} onCommit={h=>patchRoom(r.id,{h})}/><Button variant="secondary" className="fp-remove" ariaLabel={"Remove "+r.name} title={"Remove this room; press Save to apply"} onClick={()=>change({...plan,rooms:plan.rooms.filter(x=>x.id!==r.id)})}><Trash2 size={14}/> Remove</Button></div>)}
    {plan.placements.map(a=><div className="fp-edit-row fp-edit-ap" key={a.device_id}><span><i className="fp-dot ap"/> Access point <b>{nameOf(a.device_id)}</b></span><span/><span/><Button variant="secondary" className="fp-remove" ariaLabel={"Remove "+nameOf(a.device_id)+" from the map"} title={"Remove this access point from the plan; press Save to apply. It stays in Devices."} onClick={()=>change({...plan,placements:plan.placements.filter(x=>x.device_id!==a.device_id)})}><Trash2 size={14}/> Remove from map</Button></div>)}
    <div className="fp-place"><Select ariaLabel="Device to place" value={pick} onChange={setPick} options={[{value:"",label:"Place a device on the plan…"},...unplaced.map(d=>({value:d.id,label:d.name}))]}/><Button variant="secondary" disabled={!pick} onClick={place}>Place</Button></div>
   </div></div>;
}
