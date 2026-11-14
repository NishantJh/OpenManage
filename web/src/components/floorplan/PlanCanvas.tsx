import type { RefObject } from "react";
import { timeAgo } from "../ui";
import type { FloorPlan as Plan, ImageCrop } from "../../types";
import { FT, PAD, RANGE_M, confidenceOpacity, confidenceText, fitRoomName, placedAt, toFt } from "./geometry";
import type { Dot, Drag, ImgView, StartFn, WiredFocus } from "./geometry";

// The floor plan drawing: picture, rooms, access points, device dots, scale bar and hover cards.
export default function PlanCanvas({svg,plan,img,adjust,cropping,draft,drag,setDrag,extentX,extentY,px,P,scaleFt,canEdit,showRange,hoverRoom,setHoverRoom,hover,setHover,focusId,dots,wiredDot,nameOf,move,start,renameRoom}:{svg:RefObject<SVGSVGElement|null>;plan:Plan;img:ImgView|null;adjust:boolean;cropping:boolean;draft:ImageCrop|null;drag:Drag|null;setDrag:(d:null)=>void;extentX:number;extentY:number;px:number;P:(n:number)=>number;scaleFt:number;canEdit:boolean;showRange:boolean;hoverRoom:string;setHoverRoom:(id:string)=>void;hover:string;setHover:(id:string)=>void;focusId:string;dots:Dot[];wiredDot:(WiredFocus&{x:number;y:number;room:string})|undefined;nameOf:(id:string)=>string;move:(e:React.PointerEvent)=>void;start:StartFn;renameRoom:(id:string)=>void}){
 return <>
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
      <text x={r.x+P(12)} y={r.y+r.h-P(12)} className="fp-room-size" style={{fontSize:P(10)}} clipPath={"url(#"+clipId+")"}>{Math.round(toFt(r.w)*10)/10} × {Math.round(toFt(r.h)*10)/10} ft</text>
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
 </>;
}
