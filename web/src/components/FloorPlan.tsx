import { timeAgo, useConfirm } from "./ui";
import { useEffect, useRef, useState } from "react";
import { Check, Crop, Eye, EyeOff, Image as ImageIcon, Move, Plus, Save, Trash2, Upload, Wifi } from "lucide-react";
import { apiFetch, apiJSON, csrfToken } from "../api";
import ApPollStatus from "./ApPollStatus";
import RoomCalibration from "./RoomCalibration";
import { Tabs } from "./ui";
import type { ReactNode } from "react";
import type { Device, FloorPlan as Plan, FloorRoom, ImageCrop, MonitoringSettings, Role, UsageView, WifiClient, WifiClientEvent } from "../types";

// A wired device cannot be placed by Wi-Fi signal. It is shown in the room of the device
// whose port it is plugged into, resolved from the same keyed client id Usage links with.
type WiredFocus={id:string;deviceId:string;deviceName:string;port:string;name:string;macHint:string;ip?:string};

// Plans are stored and drawn in metres; people see and type feet, snapped to quarter feet (hold Shift while dragging for no snapping).
type MapTab="map"|"edit"|"calibration";
const FULL_CROP:ImageCrop={x:0,y:0,w:1,h:1},CROP_MIN=0.05;
const FT=0.3048,MAX=500,MIN_FT=2,MAX_FT=300,REFRESH_MS=60000;
const toFt=(m:number)=>Math.round(m/FT*100)/100;
const MIN_SIZE=MIN_FT*FT,MAX_SIZE=MAX_FT*FT;
const pollChoices:[number,string][]=[[60,"1 min"],[300,"5 min"],[600,"10 min"]];
const keepChoices:[number,string][]=[[1,"1 day"],[7,"7 days"],[30,"30 days"],[90,"90 days"],[365,"1 year"]];
const STEP=FT/4,snapQ=(v:number)=>Math.round(v/STEP)*STEP;
// Without radio data an access point is drawn with a typical indoor range of about 30 ft (walls are not modelled).
const RANGE_M=30*FT;
const clamp=(v:number,hi:number)=>Math.min(Math.max(v,0),hi);
// Rooms may touch but never overlap; moves and resizes that would overlap are not applied.
const EPS=0.01;
const overlaps=(a:FloorRoom,b:FloorRoom)=>a.x<b.x+b.w-EPS&&a.x+a.w>b.x+EPS&&a.y<b.y+b.h-EPS&&a.y+a.h>b.y+EPS;
const isFree=(r:FloorRoom,rooms:FloorRoom[])=>!rooms.some(o=>o.id!==r.id&&overlaps(r,o));
const inRoom=(r:FloorRoom,x:number,y:number,e=0)=>x>=r.x-e&&x<=r.x+r.w+e&&y>=r.y-e&&y<=r.y+r.h+e;
// The AP whose room holds the dot: the strongest-signal estimate, else the AP the device is on.
const placedAt=(c:WifiClient)=>c.estimated_device_id||c.device_id;
// A device whose name starts or ends with "br1" is assumed to live in Bedroom 1 (and "br2" in
// Bedroom 2), matching either "Bedroom 1" or "BR1" room names. A pin or calibration wins.
const nameRoomToken=(name:string)=>name.match(/(?:^|[^a-z0-9])br(\d+)(?![0-9a-z])/i)?.[1];
const roomKey=(name:string)=>name.toLowerCase().replace(/[^a-z0-9]/g,"");
const guessedRoom=(c:WifiClient,rooms:FloorRoom[])=>{
 const n=nameRoomToken(c.label||c.name||"");
 if(!n||!rooms.length)return undefined;
 const keys=new Set(["bedroom"+n,"br"+n]);
 return rooms.find(r=>keys.has(roomKey(r.name)));
};
const confidenceOpacity:Record<string,number>={high:1,medium:.8,low:.55,"associated-only":.9};
const confidenceText:Record<string,string>={high:"High confidence",medium:"Medium confidence",low:"Low confidence","associated-only":"Room of the connected access point"};
const bars=(dbm:number|null)=>dbm===null?0:dbm>-55?4:dbm>-65?3:dbm>-75?2:1;

// Room names are drawn at a fixed screen size; in a narrow room a single line would run into the
// neighbouring room. Shrink to fit the longest word, wrap at word boundaries, and let the caller
// clip the result to the room as a final guard.
function fitRoomName(name:string,availPx:number){
 const words=name.toUpperCase().split(/\s+/).filter(Boolean);
 if(!words.length)return {fontPx:11,lines:[""]};
 const longest=Math.max(...words.map(w=>w.length));
 const fontPx=Math.max(7,Math.min(11,availPx/(longest*0.78)));
 const maxChars=Math.max(1,Math.floor(availPx/(fontPx*0.78)));
 const lines:string[]=[];
 let cur="";
 for(const w of words){
  if(!cur)cur=w;
  else if((cur+" "+w).length<=maxChars)cur+=" "+w;
  else{lines.push(cur);cur=w}
 }
 if(cur)lines.push(cur);
 return {fontPx,lines:lines.slice(0,3)};
}

// A feet field (the plan itself is in metres) that can be typed into freely (empty or
// half-typed values are kept as text) and only changes the plan once the text is a valid size.
function SizeInput({label,value,onCommit,minFt=MIN_FT}:{label:string;value:number;onCommit:(v:number)=>void;minFt?:number}){
 const [text,setText]=useState(String(toFt(value))),[focused,setFocused]=useState(false);
 useEffect(()=>{if(!focused)setText(String(toFt(value)))},[value,focused]);
 return <input aria-label={label} type="number" inputMode="decimal" min={minFt} max={MAX_FT} step={0.25} value={text} onFocus={()=>setFocused(true)} onBlur={()=>setFocused(false)} onChange={e=>{setText(e.target.value);const v=Number(e.target.value);if(e.target.value!==""&&v>=minFt&&v<=MAX_FT)onCommit(v*FT)}}/>;
}

const WALL_SNAP=0.8,WALL_INSET=0.15,PAD=1.4; // PAD leaves room around the plan for APs on outer walls and their labels// Access points hang on walls, so a dragged AP snaps to the nearest wall of the room it is
// in (or next to) when it is within WALL_SNAP metres of it. Rooms often share walls, so an AP
// dropped inside a room is set just inside that room's wall (WALL_INSET) so it belongs to that
// room alone; one dropped outside every room sits on the outer wall.
export function snapToWall(rooms:FloorRoom[],x:number,y:number){
 let best:{x:number;y:number;d:number;in:boolean}|null=null;
 for(const r of rooms){
  const cx=Math.min(Math.max(x,r.x),r.x+r.w),cy=Math.min(Math.max(y,r.y),r.y+r.h);
  const inside=x>r.x&&x<r.x+r.w&&y>r.y&&y<r.y+r.h,k=inside?Math.min(WALL_INSET,r.w/2,r.h/2):0;
  const edges=[{x:r.x+k,y:cy,d:Math.abs(x-r.x)},{x:r.x+r.w-k,y:cy,d:Math.abs(x-r.x-r.w)},{x:cx,y:r.y+k,d:Math.abs(y-r.y)},{x:cx,y:r.y+r.h-k,d:Math.abs(y-r.y-r.h)}];
  const near=x>=r.x-WALL_SNAP&&x<=r.x+r.w+WALL_SNAP&&y>=r.y-WALL_SNAP&&y<=r.y+r.h+WALL_SNAP;
  if(!near)continue;
  for(const e of edges)if(e.d<=WALL_SNAP&&(!best||(inside&&!best.in)||(inside===best.in&&e.d<best.d)))best={...e,in:inside};
 }
 return best?{x:best.x,y:best.y}:{x,y};
}

const hash=(s:string)=>{let h=2166136261;for(const ch of s){h^=ch.charCodeAt(0);h=Math.imul(h,16777619)}return h>>>0};
const frac=(v:number)=>v-Math.floor(v);
// A client's dot goes in the room that holds the AP it is associated with (the nearest room if
// the AP sits outside every room). An AP on a wall shared by two rooms serves both, so its clients
// are spread over those rooms instead of all landing in the first one. Each device gets its own stable spot inside that room, nudged
// apart so dots (minD plan units) do not overlap. Not a measured position.
export function placeDots(rooms:FloorRoom[],items:{id:string;ap:{x:number;y:number};room?:string}[],minD:number){
 const out=new Map<string,{x:number;y:number;room:string}>(),taken=new Map<string,{x:number;y:number}[]>();
 for(const it of [...items].sort((a,b)=>a.id<b.id?-1:1)){
  const touching=rooms.filter(r=>inRoom(r,it.ap.x,it.ap.y,EPS)),forced=it.room?rooms.find(r=>r.id===it.room):undefined,room=forced??(touching.length?touching[hash(it.id)%touching.length]:[...rooms].sort((a,b)=>Math.hypot(a.x+a.w/2-it.ap.x,a.y+a.h/2-it.ap.y)-Math.hypot(b.x+b.w/2-it.ap.x,b.y+b.h/2-it.ap.y))[0]);
  if(!room){out.set(it.id,{x:it.ap.x+(frac(hash(it.id)/4294967296)-0.5)*2,y:it.ap.y+0.3+0.6*frac(hash(it.id+"y")/4294967296),room:""});continue}
  const used=taken.get(room.id)??[],m=Math.min(0.4,room.w/4,room.h/4),h1=hash(it.id)/4294967296,h2=hash(it.id+"y")/4294967296;
  let best={x:room.x+room.w/2,y:room.y+room.h/2},bestD=-1;
  for(let k=0;k<40;k++){
   const x=room.x+m+frac(h1+k*0.6180339887)*(room.w-2*m),y=room.y+m+frac(h2+k*0.7548776662)*(room.h-2*m);
   const d=used.length?Math.min(...used.map(u=>Math.hypot(u.x-x,u.y-y))):Infinity;
   if(d>bestD){best={x,y};bestD=d}
   if(d>=minD)break;
  }
  used.push(best);taken.set(room.id,used);out.set(it.id,{...best,room:room.name});
 }
 return out;
}

// Per-AP signals behind a dot (device names only, no MAC) and how the room was chosen.
function PlacementDetail({c}:{c:WifiClient}){
 const signals=c.signals??[],multi=c.placement_confidence!==undefined&&c.placement_confidence!=="associated-only"&&signals.length>1,lo=-90,hi=-35,pct=(d:number)=>Math.max(4,Math.min(100,Math.round((d-lo)/(hi-lo)*100)));
 if(!multi&&signals.length===0)return null;
 const summary=multi?"Placed by strongest signal across "+signals.length+" access points":signals.length>1?"Placed in the room of the connected access point. Signals from "+signals.length+" access points are listed below.":"Only "+signals[0].device_name+" hears this device right now. Other access points must report it for better placement.";
 return <details className="fp-placement"><summary>{summary}</summary>
  <ul aria-label="Signal at each access point">{signals.map(s=><li key={s.device_name}><span>{s.device_name}</span><span className={"bar"+(s.connected?"":" off")} title={s.smoothed_dbm+" dBm"}><i style={{width:pct(s.smoothed_dbm)+"%"}}/></span><span>{s.smoothed_dbm} dBm</span></li>)}</ul></details>
}

// Rooms and AP positions (kept in metres, shown in feet). Markers are drawn at a fixed pixel size so they stay small at any zoom, with the devices connected to each AP drawn on top.
// Drawing only: nothing here touches a router.
export default function FloorPlan({devices,role,onChanged,presence}:{devices:Device[];role:Role;onChanged:()=>void;presence?:ReactNode}){
 const canEdit=role!=="readonly",isAdmin=role==="admin";
 const [focusId,setFocusId]=useState(()=>new URLSearchParams(window.location.search).get("device")??"");
 const [planReady,setPlanReady]=useState(false),[planOk,setPlanOk]=useState(false),[clientsReady,setClientsReady]=useState(false),[clientsOk,setClientsOk]=useState(false);
 const [plan,setPlan]=useState<Plan>({rooms:[],placements:[]}),[dirty,setDirty]=useState(false),[saving,setSaving]=useState(false),[message,setMessage]=useState<{text:string;tone:"notice"|"error"}|null>(null);
 const [lastWidth,setLastWidth]=useState(0),[adjust,setAdjust]=useState(false),[imgBusy,setImgBusy]=useState(false),[draft,setDraft]=useState<ImageCrop|null>(null),[showRange,setShowRange]=useState(true);
 const [drag,setDrag]=useState<{kind:"room"|"ap"|"size"|"image"|"imgsize"|"cropa"|"cropb";key:string;dx:number;dy:number;extent:{x:number;y:number}}|null>(null),[pick,setPick]=useState("");
 const [settings,setSettings]=useState<MonitoringSettings|null>(null),[clients,setClients]=useState<WifiClient[]>([]),[events,setEvents]=useState<WifiClientEvent[]>([]),[trackBusy,setTrackBusy]=useState(false);
 const [wiredFocus,setWiredFocus]=useState<WiredFocus|null>(null),[wiredFocusState,setWiredFocusState]=useState<"idle"|"loading"|"found"|"missing">("idle");
 const [tab,setTab]=useState<MapTab>("map");
 const svg=useRef<SVGSVGElement>(null),editCard=useRef<HTMLDivElement>(null),[focusRoom,setFocusRoom]=useState(""),[hover,setHover]=useState(""),[hoverRoom,setHoverRoom]=useState(""),[width,setWidth]=useState(900);
 const tracking=Boolean(settings?.client_tracking_enabled);
 const {confirm,dialog}=useConfirm();

 async function loadClients(){try{const [c,e]=await Promise.all([apiFetch("/api/wifi-clients"),apiFetch("/api/wifi-client-events?limit=20")]);if(c.ok)setClients(await c.json());if(e.ok)setEvents(await e.json());setClientsOk(c.ok)}catch{/* the map still works without client data */}finally{setClientsReady(true)}}
 async function loadSettings(){try{const r=await apiFetch("/api/monitoring/settings");if(r.ok)setSettings(await r.json())}catch{/* shown as tracking off */}}
 useEffect(()=>{(async()=>{try{const r=await apiFetch("/api/floor-plan");if(!r.ok)throw Error();const loaded:Plan=await r.json(),snapped=latch(loaded);setPlan(snapped);setPlanOk(true);if(snapped!==loaded)setDirty(true)}catch{setMessage({tone:"error",text:"Could not load the floor plan."})}finally{setPlanReady(true)}})();void loadSettings();void loadClients();const t=setInterval(()=>void loadClients(),REFRESH_MS);return()=>clearInterval(t)},[]);

 // Settings are read again just before saving so a monitoring change made elsewhere is not overwritten.
 async function saveTracking(enabled:boolean,interval:number,keepDays?:number){setTrackBusy(true);setMessage(null);try{const cur=await apiJSON<MonitoringSettings>("/api/monitoring/settings","GET",undefined,"Could not read monitoring settings");const data=await apiJSON<MonitoringSettings>("/api/monitoring/settings","PUT",{enabled:cur.enabled,interval_seconds:cur.interval_seconds,client_tracking_enabled:keepDays?cur.client_tracking_enabled:enabled,client_poll_interval_seconds:keepDays?cur.client_poll_interval_seconds:interval,...(keepDays?{roam_history_days:keepDays}:{})},"Could not save device tracking");setSettings(data);setMessage({tone:"notice",text:keepDays?"Roam history is kept for "+data.roam_history_days+" days.":data.client_tracking_enabled?(tracking?"Tracking frequency changed. New positions appear after the next poll.":"Device tracking is on. Devices appear after the next poll."):"Device tracking is off. Data already collected stays until it expires or is cleared."})}catch(err){setMessage({tone:"error",text:err instanceof Error?err.message:"Could not save device tracking"})}finally{setTrackBusy(false)}}
 async function patchClient(c:WifiClient,change:{label?:string;hidden?:boolean;pinned_room_id?:string}){setMessage(null);try{const r=await apiFetch("/api/wifi-clients/"+c.id,"PATCH",change);if(!r.ok)throw Error();setClients(prev=>prev.map(x=>x.id===c.id?{...x,...change}:x));if(change.pinned_room_id!==undefined)void loadClients()}catch{setMessage({tone:"error",text:"Could not update the device."})}}
 async function clearClients(){if(!await confirm({title:"Clear tracked devices?",body:"Delete every tracked device, its last location and its roaming history? This cannot be undone.",confirmLabel:"Clear device data",danger:true}))return;try{const r=await apiFetch("/api/wifi-clients","DELETE");if(!r.ok)throw Error();setClients([]);setEvents([]);setMessage({tone:"notice",text:"Device data cleared."});onChanged()}catch{setMessage({tone:"error",text:"Could not clear device data."})}}
 // Usage opens the map with ?device=; Clear drops the highlight and the query so a reload does not bring it back.
 function clearFocus(){setFocusId("");const u=new URL(window.location.href);u.searchParams.delete("device");window.history.replaceState(null,"",u.pathname+u.search)}

 useEffect(()=>{const el=svg.current;if(!el)return;const ro=new ResizeObserver(()=>setWidth(el.getBoundingClientRect().width||900));ro.observe(el);setWidth(el.getBoundingClientRect().width||900);return()=>ro.disconnect()},[]);
 // The map is reachable as /floor-plan?device=<id>. Follow URL changes (Map nav, back/forward)
 // so the highlight can never drift from the address bar.
 useEffect(()=>{const on=()=>setFocusId(new URLSearchParams(window.location.search).get("device")??"");window.addEventListener("popstate",on);return()=>window.removeEventListener("popstate",on)},[]);
 // A wired device is not in /api/wifi-clients, so resolve the focused id through the current
 // port snapshot. This runs only when Usage opens the map with ?device=; normal map loads do
 // not pay for it. The id is the same keyed hash in both places.
 useEffect(()=>{
  if(!focusId||!clientsReady||clients.some(c=>c.id===focusId)){setWiredFocus(null);setWiredFocusState("idle");return}
  let live=true;
  setWiredFocus(null);setWiredFocusState("loading");
  void (async()=>{
   try{
    const r=await apiFetch("/api/usage?hours=1");
    if(!r.ok)throw Error();
    const v:UsageView=await r.json();
    const hit=v.interfaces.flatMap(i=>(i.clients??[]).filter(c=>c.id===focusId).map(c=>({c,i})))[0];
    if(!live)return;
    if(hit?.c.id){
     setWiredFocus({id:hit.c.id,deviceId:hit.i.device_id,deviceName:hit.i.device_name,port:hit.i.label||hit.i.name,name:hit.c.name,macHint:hit.c.mac_hint,ip:hit.c.ip});
     setWiredFocusState("found");
    }else{setWiredFocusState("missing")}
   }catch{if(live)setWiredFocusState("missing")}
  })();
  return()=>{live=false}
 },[focusId,clientsReady,clients]);
 useEffect(()=>{if(!focusRoom)return;const el=editCard.current?.querySelector<HTMLInputElement>(`input[data-room="${focusRoom}"]`);el?.focus();el?.select();setFocusRoom("")},[focusRoom,tab]);
 const nameOf=(id:string)=>devices.find(d=>d.id===id)?.name??"Unknown access point";
 // The shown part of the picture is `cr` (fractions); the full picture is drawn larger and clipped to it.
 const cr=plan.image?.crop??FULL_CROP;
 const img=plan.image&&plan.image.px_w&&plan.image.px_h?(()=>{const fullW=plan.image.width_m/cr.w,fullH=fullW*plan.image.px_h/plan.image.px_w;return {...plan.image,cr,fullW,fullH,fullX:plan.image.x-cr.x*fullW,fullY:plan.image.y-cr.y*fullH,h:fullH*cr.h}})():null;
 const cropping=draft!==null&&img!==null;
 const fit={x:Math.max(6,cropping&&img?img.fullX+img.fullW+1:0,...plan.rooms.map(r=>r.x+r.w+1),...plan.placements.map(a=>a.x+1),img?img.x+img.width_m+1:0),y:Math.max(4,...plan.rooms.map(r=>r.y+r.h+1),...plan.placements.map(a=>a.y+1),cropping&&img?img.fullY+img.fullH+1:0,img?img.y+img.h+1:0)};
 // The canvas is held still while dragging so the pointer-to-plan mapping does not shift under the cursor.
 const {x:extentX,y:extentY}=drag?.extent??fit;
 const px=(extentX+PAD)/Math.max(width,200),P=(n:number)=>n*px; // P(n): n screen pixels in plan units
 // Scale bar: the longest round length (in feet) that is at most about 150 screen pixels wide.
 const scaleFt=[100,50,20,10,5,2,1].find(f=>f*FT/px<=150)??1;
 const change=(next:Plan)=>{setPlan(next);setDirty(true)};
 function toPlan(e:{clientX:number;clientY:number}){const r=svg.current!.getBoundingClientRect();return {x:(e.clientX-r.left)/r.width*(extentX+PAD)-PAD,y:(e.clientY-r.top)/r.height*(extentY+PAD)-PAD}}
 function start(e:React.PointerEvent,kind:"room"|"ap"|"size"|"image"|"imgsize"|"cropa"|"cropb",key:string,ox:number,oy:number){if(!canEdit)return;const p=toPlan(e);(e.currentTarget as Element).setPointerCapture(e.pointerId);setDrag({kind,key,dx:p.x-ox,dy:p.y-oy,extent:fit})}
 function move(e:React.PointerEvent){if(!drag)return;const p=toPlan(e),snap=(v:number)=>e.shiftKey?v:snapQ(v);
  if(drag.kind==="image"&&plan.image)change({...plan,image:{...plan.image,x:clamp(p.x-drag.dx,MAX),y:clamp(p.y-drag.dy,MAX)}});
  else if((drag.kind==="cropa"||drag.kind==="cropb")&&img&&draft){
   const fx=Math.min(1,Math.max(0,(p.x-img.fullX)/img.fullW)),fy=Math.min(1,Math.max(0,(p.y-img.fullY)/img.fullH));
   if(drag.kind==="cropa"){const nx=Math.min(fx,draft.x+draft.w-CROP_MIN),ny=Math.min(fy,draft.y+draft.h-CROP_MIN);setDraft({x:nx,y:ny,w:draft.x+draft.w-nx,h:draft.y+draft.h-ny})}
   else setDraft({...draft,w:Math.max(CROP_MIN,fx-draft.x),h:Math.max(CROP_MIN,fy-draft.y)})}
  else if(drag.kind==="imgsize"&&plan.image)change({...plan,image:{...plan.image,width_m:Math.min(MAX_SIZE,Math.max(1,p.x-plan.image.x))}});
  else if(drag.kind==="size"||drag.kind==="room"){
   const cur=plan.rooms.find(r=>r.id===drag.key);if(!cur)return;
   // The full move is tried first, then each axis alone so a room slides along a neighbour's wall.
   const tries:Partial<FloorRoom>[]=drag.kind==="size"?(()=>{const w=Math.min(MAX_SIZE,Math.max(MIN_SIZE,snap(p.x-cur.x))),h=Math.min(MAX_SIZE,Math.max(MIN_SIZE,snap(p.y-cur.y)));return [{w,h},{w},{h}]})():(()=>{const x=clamp(snap(p.x-drag.dx),MAX-cur.w),y=clamp(snap(p.y-drag.dy),MAX-cur.h);return [{x,y},{x},{y}]})();
   const ok=tries.find(t=>isFree({...cur,...t},plan.rooms));
   if(ok)change({...plan,rooms:plan.rooms.map(r=>r.id===cur.id?{...r,...ok}:r)})}
  else{const pos=snapToWall(plan.rooms,clamp(snap(p.x-drag.dx),MAX),clamp(snap(p.y-drag.dy),MAX));change({...plan,placements:plan.placements.map(a=>a.device_id===drag.key?{...a,...pos}:a)})}}
 // Moves the picture, rooms and access points together so the top-left-most thing sits on the canvas corner (also pulls back anything that ended up before the origin, e.g. after widening a crop).
 function latch(p:Plan):Plan{if(!p.image)return p;const dx=Math.min(p.image.x,...p.rooms.map(r=>r.x),...p.placements.map(a=>a.x)),dy=Math.min(p.image.y,...p.rooms.map(r=>r.y),...p.placements.map(a=>a.y));if(dx===0&&dy===0)return p;const mx=dx,my=dy;return {...p,image:{...p.image,x:p.image.x-mx,y:p.image.y-my},rooms:p.rooms.map(r=>({...r,x:r.x-mx,y:r.y-my})),placements:p.placements.map(a=>({...a,x:a.x-mx,y:a.y-my}))}}
 function startCrop(){setAdjust(false);setDraft({...cr})}
 function applyCrop(){if(!img||!draft)return;const w=draft.w*img.fullW;if(w<1){setMessage({tone:"error",text:"The cropped picture would be under 3 ft wide. Keep more of it."});return}
  const full=draft.x<.001&&draft.y<.001&&draft.w>.999&&draft.h>.999;
  const {crop:_old,...rest}=plan.image!;
  change(latch({...plan,image:{...rest,x:img.fullX+draft.x*img.fullW,y:img.fullY+draft.y*img.fullH,width_m:w,...(full?{}:{crop:draft})}}));setDraft(null)}
 function renameRoom(id:string){setTab("edit");setFocusRoom(id)}
 function addRoom(){const id="r"+Date.now().toString(36),n=plan.rooms.length+1,x=Math.min(MAX-12*FT,Math.max(0,...plan.rooms.map(r=>r.x+r.w)));change({...plan,rooms:[...plan.rooms,{id,name:"Room "+n,x,y:0,w:12*FT,h:10*FT}]});setTab("edit");setFocusRoom(id)}
 function patchRoom(id:string,p:Partial<FloorRoom>){const next=plan.rooms.map(r=>r.id===id?{...r,...p}:r);if(!next.every(r=>isFree(r,next))){setMessage({tone:"error",text:"Rooms cannot overlap. Move the other room first or pick a smaller size."});return}change({...plan,rooms:next})}
 function place(){if(!pick)return;const load=(r:FloorRoom)=>plan.placements.filter(a=>inRoom(r,a.x,a.y,EPS)).length,r=[...plan.rooms].sort((a,b)=>load(a)-load(b))[0],pos=r?{x:r.x+r.w/2,y:r.y}:{x:1,y:1};change({...plan,placements:[...plan.placements,{device_id:pick,...pos}]});setPick("")}
 // Uploading stores the picture on the server at once; only its facts are merged here so
 // room edits that are not saved yet are kept.
 async function uploadImage(file:File){setImgBusy(true);setMessage(null);try{const r=await fetch("/api/floor-plan/image",{method:"PUT",headers:{"X-CSRF-Token":csrfToken()},body:file});const data=await r.json();if(!r.ok)throw Error(data.error||"Could not upload the image");setPlan(p=>latch({...p,image:p.image&&data.image?{...data.image,...(p.rooms.length||p.placements.length?{x:p.image.x,y:p.image.y}:{x:0,y:0}),width_m:p.image.width_m}:data.image&&lastWidth?{...data.image,width_m:lastWidth}:data.image}));setDirty(true);setDraft(null);setAdjust(true);setMessage({tone:"notice",text:"Plan image uploaded. Set its width in feet or drag its corner so it lines up, then draw the rooms over it."})}catch(err){setMessage({tone:"error",text:err instanceof Error?err.message:"Could not upload the image"})}finally{setImgBusy(false)}}
 async function removeImage(){if(!await confirm({title:"Remove plan image?",body:"Remove the plan image? Rooms and access points stay.",confirmLabel:"Remove image",danger:true}))return;setImgBusy(true);try{const r=await apiFetch("/api/floor-plan/image","DELETE");if(!r.ok)throw Error();if(plan.image)setLastWidth(plan.image.width_m);setPlan(p=>({...p,image:undefined}));setAdjust(false);setDraft(null)}catch{setMessage({tone:"error",text:"Could not remove the plan image."})}finally{setImgBusy(false)}}
 async function save(){setSaving(true);setMessage(null);try{const saved=await apiJSON<Plan>("/api/floor-plan","PUT",{rooms:plan.rooms,placements:plan.placements,image:plan.image?{x:plan.image.x,y:plan.image.y,width_m:plan.image.width_m,crop:plan.image.crop}:undefined},"Could not save the floor plan");setPlan(saved);setDirty(false);setMessage({tone:"notice",text:"Floor plan saved."});onChanged()}catch(err){setMessage({tone:"error",text:err instanceof Error?err.message:"Could not save the floor plan"})}finally{setSaving(false)}}

 const apOf=(id:string)=>plan.placements.find(a=>a.device_id===id);
 const apFor=(c:WifiClient)=>apOf(placedAt(c))??apOf(c.device_id);
 // A calibrated match, an HA area mapping or a pin forces the room (R6); the dot then needs no
 // access point on the plan. The pin is a manual choice and applies while the device is connected
 // too. Otherwise the device name can suggest a room before falling back to the room of its access
 // point.
 const pinnedRoom=(c:WifiClient)=>c.pinned_room_id?plan.rooms.find(r=>r.id===c.pinned_room_id):undefined;
 const forcedRoom=(c:WifiClient)=>c.room_source&&c.room_id?plan.rooms.find(r=>r.id===c.room_id):pinnedRoom(c);
 const namedRoom=(c:WifiClient)=>forcedRoom(c)?undefined:guessedRoom(c,plan.rooms);
 const roomFor=(c:WifiClient)=>forcedRoom(c)??namedRoom(c);
 const dotAnchor=(c:WifiClient)=>apFor(c)??(roomFor(c)?{x:roomFor(c)!.x+roomFor(c)!.w/2,y:roomFor(c)!.y+roomFor(c)!.h/2}:undefined);
 const onMap=clients.filter(c=>!c.hidden&&dotAnchor(c));
 const placed=placeDots(plan.rooms,onMap.map(c=>({id:c.id,ap:dotAnchor(c)!,room:roomFor(c)?.id})),P(16)),dots=onMap.map(c=>({c,...placed.get(c.id)!}));
 // A wired device sits in the room of the device it is plugged into; usagePages resolve the
 // id to that device and port before this point.
 const wiredAnchor=wiredFocus?plan.placements.find(a=>a.device_id===wiredFocus.deviceId):undefined;
 const wiredPos=wiredFocus&&wiredAnchor?placeDots(plan.rooms,[{id:wiredFocus.id,ap:wiredAnchor}],P(16)).get(wiredFocus.id):undefined;
 const wiredDot=wiredFocus&&wiredPos?{...wiredFocus,...wiredPos}:undefined;
 const focusWiredName=wiredFocus?(wiredFocus.name||wiredFocus.macHint):undefined;
 const unplaced=devices.filter(d=>!plan.placements.some(a=>a.device_id===d.id));
 // Usage links here with ?device=<hashed client ID>, for a tracked Wi-Fi client or a wired one.
 const focusDot=dots.find(d=>d.c.id===focusId),focusClient=clients.find(c=>c.id===focusId);
 const focusName=focusDot?(focusDot.c.label||focusDot.c.name||"Unknown device"):focusClient?(focusClient.label||focusClient.name||"Unknown device"):undefined;
 // Usage ranges reach back further than the 24 h the map keeps, so an ID can be valid and still
 // have no dot. Say which case it is instead of implying the plan is wrong.
 const focusIsClient=/^[0-9a-f]{64}$/.test(focusId);
 const focusIsWired=Boolean(focusId)&&!focusDot&&!focusClient;
 let focusText:ReactNode=null;
 if(focusId){
  if(!planReady||!clientsReady)focusText="Finding the device…";
  else if(!planOk)focusText="Could not read the floor plan.";
  else if(focusDot)focusText=<>Showing <b>{focusName}</b> on the map. It is highlighted in orange.</>;
  else if(focusClient?.hidden)focusText=<>{focusName||"This device"} is hidden from the map. Use Show on map in the Devices list.</>;
  else if(focusClient)focusText=<>{focusName} is tracked but has no room on the map yet. Place the access point it uses under Edit rooms and access points.</>;
  else if(focusIsWired&&(wiredFocusState==="idle"||wiredFocusState==="loading"))focusText="Finding the device…";
  else if(wiredDot)focusText=<>Showing <b>{focusWiredName}</b> on the map. It is wired to <b>{wiredFocus!.deviceName}</b> ({wiredFocus!.port}), so it is placed in that device's room; wired devices have no signal estimate.</>;
  else if(wiredFocus)focusText=<>{focusWiredName} is wired to {wiredFocus.deviceName}, but that device is not placed on the map yet. Place it under Edit rooms and access points.</>;
  else if(!clientsOk)focusText="Could not read tracked devices.";
  else if(wiredFocusState==="missing"||focusIsClient)focusText=<>This device has no current position: it was not seen on Wi-Fi in the last 24 hours and it is not on a wired port now. Open a shorter Usage range or wait for the next poll.</>;
  else focusText=<>Open Usage, then click a device name to show it on the map.</>;
 }
 const connectedCount=clients.filter(c=>c.connected).length;
 const eventText=(e:WifiClientEvent)=>e.kind==="roam"?"roamed"+(e.from_device_id?" from "+nameOf(e.from_device_id):"")+" to "+(e.to_device_id?nameOf(e.to_device_id):"another AP"):e.kind==="connect"?"joined "+(e.to_device_id?nameOf(e.to_device_id):"the network"):"left "+(e.from_device_id?nameOf(e.from_device_id):"the network");

 const desc=tab==="edit"?"Draw rooms, set the plan image and place access points. Sizes in feet; drawing only, nothing is changed on any router.":tab==="calibration"?"Stand in a room with a tracked device and press Calibrate. Needs two access points hearing it (usteer).":"Where your access points are and which devices are connected to them. Sizes in feet; drawing only, nothing is changed on any router.";
 const tabs:{key:MapTab;label:string}[]=[{key:"map",label:"Map"},{key:"edit",label:"Edit rooms and access points"},{key:"calibration",label:"Room calibration"}];
 return <section className={"audit-section fp fp-tab-"+tab}>
  <div className="section-head"><div><h2>Floor plan</h2><p>{desc}</p></div>
   {canEdit&&(dirty||tab==="edit")&&<div className="tools">{dirty&&<span className="muted">Unsaved changes</span>}<button className="primary" disabled={!dirty||saving} onClick={()=>void save()}><Save size={15}/> {saving?"Saving…":"Save"}</button></div>}</div>
  {message&&<div className={message.tone}>{message.text}<button onClick={()=>setMessage(null)}>Dismiss</button></div>}
  {canEdit&&<div className="fp-tabs"><Tabs items={tabs} value={tab} onChange={setTab} label="Floor plan sections"/></div>}
  <div className="fp-grid">
   <div className="fp-card fp-map">
    <div className="fp-toolbar">
     <div className="fp-legend"><span className="fp-chip"><i className="fp-dot on"/>Connected</span><span className="fp-chip"><i className="fp-dot off"/>Seen in the last 24 h</span><span className="fp-chip"><i className="fp-dot ap"/>Access point</span><span className="fp-chip"><i className="fp-dot wired"/>Wired (room of its port)</span><label className="fp-chip fp-range-toggle" title="Typical indoor range of about 30 ft. Walls are not taken into account."><input type="checkbox" checked={showRange} onChange={e=>setShowRange(e.target.checked)}/>Estimated range</label></div>
     <div className="fp-track">
      <button type="button" role="switch" aria-checked={tracking} aria-label="Device tracking" className={"fp-switch"+(tracking?" on":"")} disabled={!isAdmin||!settings||trackBusy} onClick={()=>settings&&void saveTracking(!tracking,settings.client_poll_interval_seconds)}><span/></button>
      <span className="fp-track-label">{tracking?"Tracking devices":"Tracking off"}</span>
      {isAdmin&&settings&&tracking&&<div className="fp-seg" role="group" aria-label="Poll interval">{pollChoices.map(([s,l])=><button type="button" key={s} className={settings.client_poll_interval_seconds===s?"on":""} disabled={trackBusy} onClick={()=>void saveTracking(true,s)}>{l}</button>)}</div>}
      {isAdmin&&settings&&tracking&&<label className="fp-track-label" title="How long roam history is kept before it is deleted">Keep roam history <select aria-label="Roam history retention" value={settings.roam_history_days} disabled={trackBusy} onChange={e=>void saveTracking(true,settings.client_poll_interval_seconds,Number(e.target.value))}>{keepChoices.some(([d])=>d===settings.roam_history_days)?null:<option value={settings.roam_history_days}>{settings.roam_history_days} days</option>}{keepChoices.map(([d,l])=><option key={d} value={d}>{l}</option>)}</select></label>}
     </div>
    </div>
    {focusId&&<div className="fp-focus-note">
     <span role="status">{focusText}</span>
     <button type="button" className="fp-focus-clear" onClick={clearFocus}>Clear</button>
    </div>}
    <div className="fp-stage">
    <svg ref={svg} viewBox={`${-PAD} ${-PAD} ${extentX+PAD} ${extentY+PAD}`} className={"fp-svg"+(plan.image?" has-image":"")+((adjust||cropping)&&img?" adjusting":"")} onPointerMove={move} onPointerUp={()=>setDrag(null)} role="group" aria-label="Floor plan">
     <defs>
      <pattern id="fp-grid" width="1" height="1" patternUnits="userSpaceOnUse"><path d="M1 0H0V1" fill="none" stroke="var(--rgba-15-18-26-a0070)" strokeWidth="0.02"/></pattern>
      <radialGradient id="fp-coverage"><stop offset="0" stopColor="var(--violet-05)" stopOpacity=".16"/><stop offset=".45" stopColor="var(--violet-05)" stopOpacity=".07"/><stop offset="1" stopColor="var(--violet-05)" stopOpacity="0"/></radialGradient>
      <radialGradient id="fp-glow-on"><stop offset="0" stopColor="var(--green-01)" stopOpacity=".6"/><stop offset=".5" stopColor="var(--green-01)" stopOpacity=".18"/><stop offset="1" stopColor="var(--green-01)" stopOpacity="0"/></radialGradient>
      <radialGradient id="fp-glow-off"><stop offset="0" stopColor="var(--red-04)" stopOpacity=".35"/><stop offset="1" stopColor="var(--red-04)" stopOpacity="0"/></radialGradient>
      <radialGradient id="fp-glow-focus"><stop offset="0" stopColor="var(--orange)" stopOpacity=".55"/><stop offset=".5" stopColor="var(--orange)" stopOpacity=".18"/><stop offset="1" stopColor="var(--orange)" stopOpacity="0"/></radialGradient>
     </defs>
     <rect x={-PAD} y={-PAD} width={extentX+PAD} height={extentY+PAD} fill="url(#fp-grid)"/>
     {img&&<g>
      {cropping&&draft?<>
       <image href={"/api/floor-plan/image?v="+(img.version??"")} x={img.fullX} y={img.fullY} width={img.fullW} height={img.fullH} preserveAspectRatio="none" opacity=".55" pointerEvents="none"/>
       <rect x={img.fullX} y={img.fullY} width={img.fullW} height={img.fullH} className="fp-image-frame" pointerEvents="none"/>
       <svg x={img.fullX+draft.x*img.fullW} y={img.fullY+draft.y*img.fullH} width={draft.w*img.fullW} height={draft.h*img.fullH} overflow="hidden" pointerEvents="none"><image href={"/api/floor-plan/image?v="+(img.version??"")} x={-draft.x*img.fullW} y={-draft.y*img.fullH} width={img.fullW} height={img.fullH} preserveAspectRatio="none"/></svg>
       <rect x={img.fullX+draft.x*img.fullW} y={img.fullY+draft.y*img.fullH} width={draft.w*img.fullW} height={draft.h*img.fullH} className="fp-crop-box" pointerEvents="none"/>
       <rect x={img.fullX+draft.x*img.fullW-P(5)} y={img.fullY+draft.y*img.fullH-P(5)} width={P(10)} height={P(10)} rx={P(2)} className="fp-handle show img" onPointerDown={e=>start(e,"cropa","crop",0,0)}><title>Drag to move the top-left edge of the crop</title></rect>
       <rect x={img.fullX+(draft.x+draft.w)*img.fullW-P(5)} y={img.fullY+(draft.y+draft.h)*img.fullH-P(5)} width={P(10)} height={P(10)} rx={P(2)} className="fp-handle show img" onPointerDown={e=>start(e,"cropb","crop",0,0)}><title>Drag to move the bottom-right edge of the crop</title></rect></>:<>
       <svg x={img.x} y={img.y} width={img.width_m} height={img.h} overflow="hidden" className="fp-plan-image" onPointerDown={e=>adjust&&start(e,"image","img",img.x,img.y)}><image href={"/api/floor-plan/image?v="+(img.version??"")} x={-img.cr.x*img.fullW} y={-img.cr.y*img.fullH} width={img.fullW} height={img.fullH} preserveAspectRatio="none"/></svg>
       {canEdit&&adjust&&<><rect x={img.x} y={img.y} width={img.width_m} height={img.h} className="fp-image-frame" pointerEvents="none"/><rect x={img.x+img.width_m-P(5)} y={img.y+img.h-P(5)} width={P(10)} height={P(10)} rx={P(2)} className="fp-handle show img" onPointerDown={e=>start(e,"imgsize","img",0,0)}><title>Drag to scale the image</title></rect></>}</>}</g>}
     {plan.rooms.map((r,ri)=>{const clipId="fp-room-"+ri,availPx=Math.max(18,r.w/px-24),{fontPx,lines}=fitRoomName(r.name,availPx);return <g key={r.id} onPointerEnter={()=>setHoverRoom(r.id)} onPointerLeave={()=>setHoverRoom("")}>
      <clipPath id={clipId}><rect x={r.x} y={r.y} width={r.w} height={r.h} rx={P(3)}/></clipPath><rect x={r.x} y={r.y} width={r.w} height={r.h} rx={P(3)} className="fp-room" onPointerDown={e=>start(e,"room",r.id,r.x,r.y)} style={{cursor:canEdit?"move":"default"}}/>
      <text x={r.x+P(12)} y={r.y+P(20)} className={canEdit?"fp-room-name edit":"fp-room-name"} style={{fontSize:P(fontPx)}} clipPath={"url(#"+clipId+")"} role={canEdit?"button":undefined} tabIndex={canEdit?0:undefined} aria-label={canEdit?"Rename "+r.name:undefined} onKeyDown={canEdit?(e=>{if(e.key==="Enter"||e.key===" "){e.preventDefault();renameRoom(r.id)}}):undefined} onClick={()=>canEdit&&renameRoom(r.id)}>{canEdit&&<title>Click to rename</title>}{lines.map((line,i)=><tspan key={i} x={r.x+P(12)} dy={i===0?0:P(fontPx*1.25)}>{line}</tspan>)}</text>
      <text x={r.x+P(12)} y={r.y+r.h-P(12)} className="fp-room-size" style={{fontSize:P(10)}} clipPath={"url(#"+clipId+")"}>{toFt(r.w)} × {toFt(r.h)} ft</text>
      {canEdit&&<rect x={r.x+r.w-P(5)} y={r.y+r.h-P(5)} width={P(10)} height={P(10)} rx={P(2)} className={hoverRoom===r.id||drag?.key===r.id?"fp-handle show":"fp-handle"} onPointerDown={e=>start(e,"size",r.id,0,0)}><title>Drag to resize (hold Shift for free sizing)</title></rect>}</g>})}
     {plan.placements.map(a=><g key={a.device_id} className="fp-ap-g" onPointerDown={e=>start(e,"ap",a.device_id,a.x,a.y)} style={{cursor:canEdit?"grab":"default"}}>
      {showRange&&<><circle cx={a.x} cy={a.y} r={RANGE_M} fill="url(#fp-coverage)" pointerEvents="none"/><circle cx={a.x} cy={a.y} r={RANGE_M} className="fp-range-ring" pointerEvents="none"/></>}
      <circle cx={a.x} cy={a.y} r={P(8)} className="fp-ap"/><circle cx={a.x} cy={a.y} r={P(3)} fill="var(--violet)" pointerEvents="none"/>
      <text x={a.x+P(14)} y={a.y+P(4)} className="fp-ap-name" style={{fontSize:P(12),strokeWidth:P(3)}} pointerEvents="none">{nameOf(a.device_id)}</text></g>)}
     {dots.map(({c,x,y})=><g key={c.id} opacity={confidenceOpacity[c.placement_confidence]??1} onPointerEnter={()=>setHover(c.id)} onPointerLeave={()=>setHover("")}>
      <circle cx={x} cy={y} r={P(c.connected?9:6)} fill={c.id===focusId?"url(#fp-glow-focus)":c.connected?"url(#fp-glow-on)":"url(#fp-glow-off)"} pointerEvents="none"/>
      <circle cx={x} cy={y} r={P(c.connected?2.6:2.2)} className={(c.connected?"fp-client on":"fp-client off")+(c.id===focusId?" focus":"")} pointerEvents="none"/>
      <circle cx={x} cy={y} r={P(9)} fill="transparent" className="fp-hit"/></g>)}
     {wiredDot&&<g className="fp-wired-g" onPointerEnter={()=>setHover(wiredDot.id)} onPointerLeave={()=>setHover("")}>
      <circle cx={wiredDot.x} cy={wiredDot.y} r={P(9)} fill="url(#fp-glow-focus)" pointerEvents="none"/>
      <rect x={wiredDot.x-P(2.4)} y={wiredDot.y-P(2.4)} width={P(4.8)} height={P(4.8)} rx={P(1)} className="fp-client wired focus" pointerEvents="none"/>
      <circle cx={wiredDot.x} cy={wiredDot.y} r={P(9)} fill="transparent" className="fp-hit"/></g>}
     <g className="fp-scale" pointerEvents="none" aria-label={"Scale: "+scaleFt+" ft"}><path d={`M${-PAD+P(12)} ${extentY-P(16)}v${P(6)}h${scaleFt*FT}v${-P(6)}`}/><text x={-PAD+P(12)} y={extentY-P(20)} style={{fontSize:P(10)}}>{scaleFt} ft</text></g>
    </svg>
    {(()=>{const d=dots.find(v=>v.c.id===hover);if(!d)return null;const c=d.c,fx=(d.x+PAD)/(extentX+PAD),fy=(d.y+PAD)/(extentY+PAD);return <div className="fp-tip" role="status" style={{left:fx*100+"%",top:fy*100+"%",transform:`translate(${fx>0.6?"calc(-100% - 14px)":"14px"},${fy<0.2?"-15%":fy>0.8?"-85%":"-50%"})`}}><b>{c.label||c.name||"Unknown device"}</b><span>{nameOf(placedAt(c))}{d.room?" · "+d.room:""}{c.connected&&c.signal_dbm!==null?" · "+c.signal_dbm+" dBm":""}</span><small>{c.mac_hint} · {c.connected?"connected":"last seen "+timeAgo(c.last_seen)} · {confidenceText[c.placement_confidence]??""}</small></div>})()}
    {wiredDot&&hover===wiredDot.id&&(()=>{const fx=(wiredDot.x+PAD)/(extentX+PAD),fy=(wiredDot.y+PAD)/(extentY+PAD);return <div className="fp-tip" role="status" style={{left:fx*100+"%",top:fy*100+"%",transform:`translate(${fx>0.6?"calc(-100% - 14px)":"14px"},${fy<0.2?"-15%":fy>0.8?"-85%":"-50%"})`}}><b>{wiredDot.name||wiredDot.macHint}</b><span>Wired to {wiredDot.deviceName}{wiredDot.port?" · "+wiredDot.port:""}{wiredDot.room?" · "+wiredDot.room:""}</span><small>{wiredDot.macHint} · room of the port, not a measured position</small></div>})()}
    </div>
    {plan.rooms.length===0&&<div className="fp-empty">{canEdit?<><div>Add a room to start drawing your floor plan.</div>{tab!=="edit"&&<button className="secondary" style={{marginTop:12}} onClick={addRoom}><Plus size={15}/> Add room</button>}</>:<div>No floor plan has been drawn yet.</div>}</div>}
    <p className="fp-note">A device is shown in the room it was calibrated for or pinned to, else in the room its name suggests (br1 goes to Bedroom 1, br2 to Bedroom 2), else in the room of the access point that hears it best (or, without usteer, the one it is connected to). A wired device is placed in the room of the device whose port it is plugged into. Fainter dots are less certain. This is not a measured position.</p>
   </div>
   <aside className="fp-card fp-side">
    <div className="fp-side-head"><div><h3>Devices</h3><small>{clients.length===0?(tracking?"Waiting for the first poll":"Tracking is off"):connectedCount+" connected · "+clients.length+" seen in 24 h"}</small></div>{isAdmin&&clients.length>0&&<button className="secondary" aria-label="Clear device data" title="Clear device data" onClick={()=>void clearClients()}><Trash2 size={14}/> Clear</button>}</div>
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
     {canEdit&&plan.rooms.length>0&&<label className="fp-pin">Usually in<select aria-label={"Usual room for "+(c.label||c.name||c.mac_hint)} value={c.pinned_room_id||namedRoom(c)?.id||""} onChange={e=>void patchClient(c,{pinned_room_id:e.target.value})}><option value="">no room</option>{plan.rooms.map(r=><option key={r.id} value={r.id}>{r.name}</option>)}</select></label>}
     {canEdit&&<button className="secondary fp-map-toggle" aria-label={(c.hidden?"Show ":"Hide ")+(c.label||c.name||c.mac_hint)+" on the map"} onClick={()=>void patchClient(c,{hidden:!c.hidden})}>{c.hidden?<Eye size={14}/>:<EyeOff size={14}/>}{c.hidden?"Show on map":"Hide from map"}</button>}
    </li>)}</ul>
    {events.length>0&&<><h3 className="fp-sub">Roaming history</h3><ul className="fp-timeline">{events.map(e=><li key={e.id} className={e.kind}><i/><div><span><b>{e.label||"Unknown device"}</b> {eventText(e)}</span><small>{timeAgo(e.at)}{e.signal_dbm!==null?" · "+e.signal_dbm+" dBm":""}</small></div></li>)}</ul></>}
   </aside>
  </div>
  {canEdit&&tab==="edit"&&<div ref={editCard} className="fp-card fp-edit">
   <div className="fp-edit-top"><div><h3>Plan image, rooms and access points</h3><small>Set the picture width, draw rooms, then place access points. Changes are saved with Save above.</small></div><button className="secondary" onClick={addRoom}><Plus size={15}/> Add room</button></div>
   <div className="fp-edit-grid">
    <div className="fp-image-row">
     <span className="fp-image-title"><ImageIcon size={14}/> Plan image</span>
     <label className={"secondary fp-file"+(imgBusy?" disabled":"")}><Upload size={14}/> {plan.image?"Replace image":"Upload image"}<input type="file" accept="image/png,image/jpeg" disabled={imgBusy} aria-label="Upload plan image" onChange={e=>{const f=e.target.files?.[0];e.target.value="";if(f)void uploadImage(f)}}/></label>
     {plan.image&&<>{cropping?<><button className="primary" onClick={applyCrop}><Check size={14}/> Apply crop</button><button className="secondary" onClick={()=>setDraft(null)}>Cancel crop</button></>:canEdit&&<><button className="secondary" onClick={startCrop}><Crop size={14}/> Crop image</button><button className="secondary" onClick={()=>change(latch({...plan}))} title="Move the picture, rooms and access points to the top-left corner of the canvas">Snap to corner</button></>}
      <button className={"secondary"+(adjust?" on":"")} aria-pressed={adjust} disabled={cropping} onClick={()=>setAdjust(!adjust)}><Move size={14}/> {adjust?"Done adjusting":"Move and scale"}</button>
      <span className="fp-image-width">Width (ft)<SizeInput label="Plan image width" minFt={3.3} value={plan.image.width_m} onCommit={w=>change({...plan,image:{...plan.image!,width_m:w}})}/></span>
      <button className="secondary" aria-label="Remove plan image" title="Remove the picture only; rooms and access points stay" disabled={imgBusy} onClick={()=>void removeImage()}><Trash2 size={14}/> Remove image</button></>}
     <small>PNG or JPEG, up to 5 MB. Set the width of the whole picture in feet (or drag its corner) so it matches your real rooms.</small></div>
    {plan.rooms.length>0&&<div className="fp-edit-head"><span>Room</span><span>Width (ft)</span><span>Height (ft)</span><span/></div>}
    {plan.rooms.map(r=><div className="fp-edit-row" key={r.id}><input aria-label="Room name" data-room={r.id} maxLength={60} value={r.name} onChange={e=>patchRoom(r.id,{name:e.target.value})}/><SizeInput label={r.name+" width"} value={r.w} onCommit={w=>patchRoom(r.id,{w})}/><SizeInput label={r.name+" height"} value={r.h} onCommit={h=>patchRoom(r.id,{h})}/><button className="secondary fp-remove" aria-label={"Remove "+r.name} title={"Remove this room; press Save to apply"} onClick={()=>change({...plan,rooms:plan.rooms.filter(x=>x.id!==r.id)})}><Trash2 size={14}/> Remove</button></div>)}
    {plan.placements.map(a=><div className="fp-edit-row fp-edit-ap" key={a.device_id}><span><i className="fp-dot ap"/> Access point <b>{nameOf(a.device_id)}</b></span><span/><span/><button className="secondary fp-remove" aria-label={"Remove "+nameOf(a.device_id)+" from the map"} title={"Remove this access point from the plan; press Save to apply. It stays in Devices."} onClick={()=>change({...plan,placements:plan.placements.filter(x=>x.device_id!==a.device_id)})}><Trash2 size={14}/> Remove from map</button></div>)}
    <div className="fp-place"><select className="secondary" aria-label="Device to place" value={pick} onChange={e=>setPick(e.target.value)}><option value="">Place a device on the plan…</option>{unplaced.map(d=><option key={d.id} value={d.id}>{d.name}</option>)}</select><button className="secondary" disabled={!pick} onClick={place}>Place</button></div>
   </div></div>}
   {canEdit&&tab==="calibration"&&(plan.rooms.length>0?<div className="fp-card fp-cal-card"><RoomCalibration rooms={plan.rooms} clients={clients} dirty={dirty}/></div>:<div className="fp-empty"><div>Add a room before calibrating.</div><button className="secondary" style={{marginTop:12}} onClick={addRoom}><Plus size={15}/> Add room</button></div>)}
   {tab==="map"&&presence}
   {dialog}
 </section>;
}
