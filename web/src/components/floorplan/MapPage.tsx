import { Button, Callout, Disclosure, EmptyState, Segmented, Tabs, Toggle, useConfirm } from "../ui";
import { useEffect, useRef, useState } from "react";
import { MapPinned, Pencil, Plus } from "lucide-react";
import { apiFetch, apiJSON, csrfToken } from "../../api";
import RoomCalibration from "../RoomCalibration";
import type { ReactNode } from "react";
import type { Device, FloorPlan as Plan, FloorRoom, ImageCrop, MonitoringSettings, Role, UsageView, WifiClient, WifiClientEvent } from "../../types";
import DevicesPanel from "./DevicesPanel";
import EditorToolbar from "./EditorToolbar";
import Inspector from "./Inspector";
import SetupWizard from "./SetupWizard";
import PlanCanvas from "./PlanCanvas";
import ZoomControls from "./ZoomControls";
import { usePanZoom } from "./usePanZoom";
import { usePlan } from "./usePlan";
import { useDragEdit } from "./useDragEdit";
import type { Sel, Tool } from "./useDragEdit";
import TrackingSettings from "./TrackingSettings";
import { EPS, FT, FULL_CROP, MAX, MAX_SIZE, MIN_SIZE, PAD, REFRESH_MS, clamp, guessedRoom, imageView, inRoom, isFree, latch, placeDots, placedAt } from "./geometry";
import type { Drag, WiredFocus } from "./geometry";
import { defaultUnit, saveUnit, scaleChoices, toMetres } from "./units";
import type { Unit } from "./units";

type MapTab="map"|"calibration";

// Rooms and AP positions (kept in metres, shown in feet). Markers are drawn at a fixed pixel size so they stay small at any zoom, with the devices connected to each AP drawn on top.
// Drawing only: nothing here touches a router.
export default function FloorPlan({devices,role,onChanged,presence}:{devices:Device[];role:Role;onChanged:()=>void;presence?:ReactNode}){
 const canEdit=role!=="readonly",isAdmin=role==="admin";
 const [focusId,setFocusId]=useState(()=>new URLSearchParams(window.location.search).get("device")??"");
 const [planReady,setPlanReady]=useState(false),[planOk,setPlanOk]=useState(false),[clientsReady,setClientsReady]=useState(false),[clientsOk,setClientsOk]=useState(false);
 const [message,setMessage]=useState<{text:string;tone:"notice"|"error"}|null>(null);
 const [lastWidth,setLastWidth]=useState(0),[adjust,setAdjust]=useState(false),[imgBusy,setImgBusy]=useState(false),[draft,setDraft]=useState<ImageCrop|null>(null),[showRange,setShowRange]=useState(false);
 const [drag,setDrag]=useState<Drag|null>(null),[editing,setEditing]=useState(false),[tool,setTool]=useState<Tool>("select"),[sel,setSel]=useState<Sel>(null),[wizard,setWizard]=useState(false);
 const [settings,setSettings]=useState<MonitoringSettings|null>(null),[clients,setClients]=useState<WifiClient[]>([]),[events,setEvents]=useState<WifiClientEvent[]>([]),[trackBusy,setTrackBusy]=useState(false);
 const [wiredFocus,setWiredFocus]=useState<WiredFocus|null>(null),[wiredFocusState,setWiredFocusState]=useState<"idle"|"loading"|"found"|"missing">("idle");
 const [tab,setTab]=useState<MapTab>("map");
 const svg=useRef<SVGSVGElement>(null),card=useRef<HTMLDivElement>(null),[focusRoom,setFocusRoom]=useState(""),[hover,setHover]=useState(""),[hoverRoom,setHoverRoom]=useState(""),[width,setWidth]=useState(900);
 const tracking=Boolean(settings?.client_tracking_enabled);
 const {confirm,dialog}=useConfirm();
 const {plan,status,error,dirty,change,begin,end,set,undo,redo,canUndo,canRedo,retry,flush}=usePlan(canEdit,onChanged);

 async function loadClients(){try{const [c,e]=await Promise.all([apiFetch("/api/wifi-clients"),apiFetch("/api/wifi-client-events?limit=20")]);if(c.ok)setClients(await c.json());if(e.ok)setEvents(await e.json());setClientsOk(c.ok)}catch{/* the map still works without client data */}finally{setClientsReady(true)}}
 async function loadSettings(){try{const r=await apiFetch("/api/monitoring/settings");if(r.ok)setSettings(await r.json())}catch{/* shown as tracking off */}}
 useEffect(()=>{(async()=>{try{const r=await apiFetch("/api/floor-plan");if(!r.ok)throw Error();const loaded:Plan=await r.json(),snapped=latch(loaded);set(snapped,canEdit&&snapped!==loaded);setPlanOk(true)}catch{setMessage({tone:"error",text:"Could not load the floor plan."})}finally{setPlanReady(true)}})();void loadSettings();void loadClients();const t=setInterval(()=>void loadClients(),REFRESH_MS);return()=>clearInterval(t)},[]);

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
 useEffect(()=>{if(!focusRoom)return;const el=card.current?.querySelector<HTMLInputElement>(`input[data-room="${focusRoom}"]`);el?.focus();el?.select();setFocusRoom("")},[focusRoom,tab]);
 const nameOf=(id:string)=>devices.find(d=>d.id===id)?.name??"Unknown access point";
 const online=(id:string)=>devices.find(d=>d.id===id)?.status==="online";
 // The shown part of the picture is `cr` (fractions); the full picture is drawn larger and clipped to it.
 const cr=plan.image?.crop??FULL_CROP;
 const img=imageView(plan);
 const cropping=draft!==null&&img!==null;
 const fit={x:Math.max(6,cropping&&img?img.fullX+img.fullW+1:0,...plan.rooms.map(r=>r.x+r.w+1),...plan.placements.map(a=>a.x+1),img?img.x+img.width_m+1:0),y:Math.max(4,...plan.rooms.map(r=>r.y+r.h+1),...plan.placements.map(a=>a.y+1),cropping&&img?img.fullY+img.fullH+1:0,img?img.y+img.h+1:0)};
 // The canvas is held still while dragging so the pointer-to-plan mapping does not shift under the cursor.
 const {x:extentX,y:extentY}=drag?.extent??fit;
 const pz=usePanZoom(svg,-PAD,-PAD,extentX+PAD,extentY+PAD,t=>adjust||cropping||(canEdit&&t instanceof Element&&Boolean(t.closest(".fp-room,.fp-room-name,.fp-ap-g,.fp-handle")))),px=pz.vw/Math.max(width,200),P=(n:number)=>n*px; // P(n): n screen pixels in plan units
 // Scale bar: the longest round length that is at most about 150 screen pixels wide.
 const [unit,setUnitState]=useState<Unit>(defaultUnit),setUnit=(u:Unit)=>{setUnitState(u);saveUnit(u)};
 const scaleLen=scaleChoices(unit).find(f=>toMetres(f,unit)/px<=150)??1;
 const ed=useDragEdit({svg,pz,plan,change,begin,end,editing,tool,drag,setDrag,fit,select:setSel,img,draft,setDraft,addRoom});
 function startCrop(){setAdjust(false);setDraft({...cr})}
 function applyCrop(){if(!img||!draft)return;const w=draft.w*img.fullW;if(w<1){setMessage({tone:"error",text:"The cropped picture would be too narrow. Keep more of it."});return}
  const full=draft.x<.001&&draft.y<.001&&draft.w>.999&&draft.h>.999;
  const {crop:_old,...rest}=plan.image!;
  change(latch({...plan,image:{...rest,x:img.fullX+draft.x*img.fullW,y:img.fullY+draft.y*img.fullH,width_m:w,...(full?{}:{crop:draft})}}));setDraft(null)}
 function renameRoom(id:string){setSel({kind:"room",id});setFocusRoom(id)}
 function addRoom(r?:Omit<FloorRoom,"id"|"name">){const id="r"+Date.now().toString(36),n=plan.rooms.length+1,x=Math.min(MAX-12*FT,Math.max(0,...plan.rooms.map(r=>r.x+r.w)));change({...plan,rooms:[...plan.rooms,{id,name:"Room "+n,...(r??{x,y:0,w:12*FT,h:10*FT})}]});setEditing(true);setTool("select");setSel({kind:"room",id});setFocusRoom(id)}
async function done(){if(await flush()||await confirm({title:"Leave without saving?",body:"Your latest changes could not be saved. They stay on this page until you leave it.",confirmLabel:"Leave",danger:true})){setEditing(false);setSel(null);setTool("select");setAdjust(false);setDraft(null)}}
 function nudge(k:string,big:boolean,resize:boolean){if(!sel)return;const s=big?1:0.1,dx=k==="arrowleft"?-s:k==="arrowright"?s:0,dy=k==="arrowup"?-s:k==="arrowdown"?s:0;
  if(sel.kind==="ap"){change({...plan,placements:plan.placements.map(a=>a.device_id===sel.id?{...a,x:clamp(a.x+dx,MAX),y:clamp(a.y+dy,MAX)}:a)});return}
  const cur=plan.rooms.find(r=>r.id===sel.id);if(!cur)return;
  const next=resize?{...cur,w:Math.min(MAX_SIZE,Math.max(MIN_SIZE,cur.w+dx)),h:Math.min(MAX_SIZE,Math.max(MIN_SIZE,cur.h+dy))}:{...cur,x:clamp(cur.x+dx,MAX-cur.w),y:clamp(cur.y+dy,MAX-cur.h)};
  if(isFree(next,plan.rooms))change({...plan,rooms:plan.rooms.map(r=>r.id===cur.id?next:r)})}
 // Keys while editing: V select, R draw, Ctrl+Z / Ctrl+Shift+Z undo and redo, Delete, arrows (Shift: 1 m, Alt: resize).
 useEffect(()=>{if(!editing)return;const on=(e:KeyboardEvent)=>{if((e.target as HTMLElement).closest("input,textarea,select,[contenteditable],[role=dialog],[role=menu]"))return;const k=e.key.toLowerCase(),mod=e.ctrlKey||e.metaKey;
  if(mod&&k==="z"){e.preventDefault();if(e.shiftKey)redo();else undo();return}
  if(mod&&k==="y"){e.preventDefault();redo();return}
  if(mod||(e.altKey&&!k.startsWith("arrow")))return;
  if(k==="v")setTool("select");else if(k==="r")setTool("draw");else if(k==="escape"){setSel(null);setTool("select")}
  else if((k==="delete"||k==="backspace")&&sel){e.preventDefault();if(sel.kind==="room")deleteRoom(sel.id);else removeAp(sel.id)}
  else if(k.startsWith("arrow")&&sel){e.preventDefault();nudge(k,e.shiftKey,e.altKey)}};
  window.addEventListener("keydown",on);return()=>window.removeEventListener("keydown",on)});
 function deleteRoom(id:string){change({...plan,rooms:plan.rooms.filter(r=>r.id!==id)});setSel(null)}
 function removeAp(id:string){change({...plan,placements:plan.placements.filter(a=>a.device_id!==id)});setSel(null)}
 function patchRoom(id:string,p:Partial<FloorRoom>){const next=plan.rooms.map(r=>r.id===id?{...r,...p}:r);if(!next.every(r=>isFree(r,next))){setMessage({tone:"error",text:"Rooms cannot overlap. Move the other room first or pick a smaller size."});return}change({...plan,rooms:next})}
 function placeDevice(id:string){const load=(r:FloorRoom)=>plan.placements.filter(a=>inRoom(r,a.x,a.y,EPS)).length,r=[...plan.rooms].sort((a,b)=>load(a)-load(b))[0],pos=r?{x:r.x+r.w/2,y:r.y}:{x:1,y:1};change({...plan,placements:[...plan.placements,{device_id:id,...pos}]});setSel({kind:"ap",id})}
 // Uploading stores the picture on the server at once; only its facts are merged here so
 // room edits that are not saved yet are kept.
 async function uploadImage(file:File){setImgBusy(true);setMessage(null);try{const r=await fetch("/api/floor-plan/image",{method:"PUT",headers:{"X-CSRF-Token":csrfToken()},body:file});const data=await r.json();if(!r.ok)throw Error(data.error||"Could not upload the image");set(p=>latch({...p,image:p.image&&data.image?{...data.image,...(p.rooms.length||p.placements.length?{x:p.image.x,y:p.image.y}:{x:0,y:0}),width_m:p.image.width_m}:data.image&&lastWidth?{...data.image,width_m:lastWidth}:data.image}),true);setDraft(null);setAdjust(true);setMessage({tone:"notice",text:"Plan image uploaded. Set its width or drag its corner so it lines up, then draw the rooms over it."})}catch(err){setMessage({tone:"error",text:err instanceof Error?err.message:"Could not upload the image"})}finally{setImgBusy(false)}}
 async function removeImage(){if(!await confirm({title:"Remove plan image?",body:"Remove the plan image? Rooms and access points stay.",confirmLabel:"Remove image",danger:true}))return;setImgBusy(true);try{const r=await apiFetch("/api/floor-plan/image","DELETE");if(!r.ok)throw Error();if(plan.image)setLastWidth(plan.image.width_m);set(p=>({...p,image:undefined}));setAdjust(false);setDraft(null)}catch{setMessage({tone:"error",text:"Could not remove the plan image."})}finally{setImgBusy(false)}}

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
  else if(focusClient)focusText=<>{focusName} is tracked but has no room on the map yet. Add the access point it uses with Edit map, Add access point.</>;
  else if(focusIsWired&&(wiredFocusState==="idle"||wiredFocusState==="loading"))focusText="Finding the device…";
  else if(wiredDot)focusText=<>Showing <b>{focusWiredName}</b> on the map. It is wired to <b>{wiredFocus!.deviceName}</b> ({wiredFocus!.port}), so it is placed in that device's room; wired devices have no signal estimate.</>;
  else if(wiredFocus)focusText=<>{focusWiredName} is wired to {wiredFocus.deviceName}, but that device is not placed on the map yet. Add it with Edit map, Add access point.</>;
  else if(!clientsOk)focusText="Could not read tracked devices.";
  else if(wiredFocusState==="missing"||focusIsClient)focusText=<>This device has no current position: it was not seen on Wi-Fi in the last 24 hours and it is not on a wired port now. Open a shorter Usage range or wait for the next poll.</>;
  else focusText=<>Open Usage, then click a device name to show it on the map.</>;
 }

 const desc=editing?"Draw rooms, set the plan picture and place access points. Changes save by themselves. Drawing only, nothing is changed on any router.":tab==="calibration"?"Stand in a room with a tracked device and press Calibrate. Needs two access points hearing it (usteer).":"Where your access points are and which devices are connected to them. Drawing only, nothing is changed on any router.";
 const tabs:{key:MapTab;label:string}[]=[{key:"map",label:"Map"},{key:"calibration",label:"Room calibration"}];
 return <section className={"audit-section fp fp-tab-"+tab+(editing?" fp-editing":"")}>
  <div className="section-head"><div><h2>Floor plan</h2><p>{desc}</p></div></div>
  {status==="error"&&<Callout tone="error">{error}</Callout>}
  {message&&<Callout tone={message.tone==="error"?"error":"ok"}>{message.text}<Button variant="secondary" size="sm" onClick={()=>setMessage(null)}>Dismiss</Button></Callout>}
  {canEdit&&<div className="fp-tabs"><Tabs items={tabs} value={tab} onChange={t=>{setTab(t);if(t!=="map")setEditing(false)}} label="Floor plan sections"/></div>}
  <div className="fp-grid">
   <div className="fp-card fp-map">
    {editing?<EditorToolbar {...{tool,setTool,canUndo,canRedo,undo,redo,unit,setUnit,status,dirty,done,unplaced,placeDevice}} retry={()=>void retry()} showPicture={()=>setSel(null)}/>:<div className="fp-toolbar">
     <div className="fp-legend"><span className="fp-chip"><i className="fp-dot on"/>Connected</span><span className="fp-chip"><i className="fp-dot off"/>Seen in the last 24 h</span><span className="fp-chip"><i className="fp-dot ap"/>Access point</span><span className="fp-chip"><i className="fp-dot wired"/>Wired (room of its port)</span></div>
     <div className="fp-view-opts"><span title="Typical indoor range of about 10 m (30 ft). Walls are not taken into account."><Toggle label="Show coverage" checked={showRange} onChange={setShowRange}/></span><Segmented label="Units" value={unit} onChange={v=>setUnit(v as Unit)} options={[{value:"m",label:"m"},{value:"ft",label:"ft"}]}/>{canEdit&&tab==="map"&&<Button variant="secondary" onClick={()=>setEditing(true)} icon={<Pencil size={14}/>}>Edit map</Button>}<TrackingSettings {...{tracking,isAdmin,settings,trackBusy,saveTracking}}/></div>
    </div>}
    {focusId&&<div className="fp-focus-note">
     <span role="status">{focusText}</span>
     <Button variant="secondary" type="button" className="fp-focus-clear" onClick={clearFocus}>Clear</Button>
    </div>}
    <div className="fp-stage">
    <PlanCanvas {...{svg,plan,img,adjust,cropping,draft,pz,px,P,scaleLen,unit,online,editing,tool,sel,select:setSel,showRange,hoverRoom,setHoverRoom,hover,setHover,focusId,dots,wiredDot,nameOf,renameRoom,ed}} guides={ed.guides} drawing={ed.draw}/>
    <ZoomControls pz={pz}/>
    </div>
    {plan.rooms.length===0&&!editing&&(canEdit?<EmptyState icon={<MapPinned size={22}/>} title="Set up your map in 2 minutes" action={<div className="fp-empty-actions"><Button variant="primary" onClick={()=>setWizard(true)}>Set up map</Button><Button variant="secondary" onClick={()=>addRoom()} icon={<Plus size={15}/>}>Add room</Button></div>}/>:<div className="fp-empty"><div>No floor plan has been drawn yet.</div></div>)}
    <Disclosure title="How placement works"><p className="fp-note">A device is shown in the room it was calibrated for or pinned to, else in the room its name suggests (br1 goes to Bedroom 1, br2 to Bedroom 2), else in the room of the access point that hears it best (or, without usteer, the one it is connected to). A wired device is placed in the room of the device whose port it is plugged into. Fainter dots are less certain. This is not a measured position.</p></Disclosure>
   </div>
   {editing?<Inspector {...{card,plan,sel,unit,nameOf,patchRoom,deleteRoom,removeAp,onTemplate:()=>setWizard(true)}} pic={{imgBusy,uploadImage,cropping,applyCrop,setDraft,canEdit,startCrop,change,adjust,setAdjust,removeImage}}/>:<DevicesPanel {...{clients,events,devices,plan,tracking,isAdmin,canEdit,nameOf,namedRoom,patchClient,clearClients}}/>}
  </div>
   {canEdit&&tab==="calibration"&&(plan.rooms.length>0?<div className="fp-card fp-cal-card"><RoomCalibration rooms={plan.rooms} clients={clients} dirty={dirty} onChanged={()=>void loadClients()}/></div>:<div className="fp-empty"><div>Add a room before calibrating.</div><Button variant="secondary" className="fp-gap-top" onClick={()=>{setTab("map");addRoom()}}><Plus size={15}/> Add room</Button></div>)}
   {tab==="map"&&presence}
   {wizard&&<SetupWizard devices={devices} unit={unit} hasRooms={plan.rooms.length>0} onApply={p=>change({...plan,...p})} onPicture={()=>{setWizard(false);setEditing(true);setSel(null)}} onEmpty={()=>{setWizard(false);setEditing(true);setTool("draw")}} onFineTune={()=>{setWizard(false);setEditing(true)}} onClose={()=>setWizard(false)}/>}
   {dialog}
 </section>;
}
