import type { ReactNode, RefObject } from "react";
import { timeAgo } from "../ui";
import type { FloorPlan as Plan, ImageCrop } from "../../types";
import { Wifi } from "lucide-react";
import { RANGE_M, clusterDots, confidenceOpacity, confidenceText, fitRoomName, placedAt } from "./geometry";
import { areaText } from "./units";
import ScaleBar from "./ScaleBar";
import type { PanZoom } from "./usePanZoom";
import type { Unit } from "./units";
import type { Dot, Drag, ImgView, StartFn, WiredFocus } from "./geometry";

// A hover card placed at a point of the plan (fx, fy are fractions of the canvas).
function Tip({fx,fy,children}:{fx:number;fy:number;children:ReactNode}){
 return <div className="fp-tip" role="status" style={{left:fx*100+"%",top:fy*100+"%",transform:`translate(${fx>0.6?"calc(-100% - 14px)":"14px"},${fy<0.2?"-15%":fy>0.8?"-85%":"-50%"})`}}>{children}</div>;
}

const off=(fx:number,fy:number)=>fx<0||fx>1||fy<0||fy>1; // a hover card for a point scrolled out of view is hidden

// The floor plan drawing: picture, rooms, access points, device dots, scale bar and hover cards.
export default function PlanCanvas({svg,plan,img,adjust,cropping,draft,drag,setDrag,pz,px,P,scaleLen,unit,online,canEdit,showRange,hoverRoom,setHoverRoom,hover,setHover,focusId,dots,wiredDot,nameOf,move,start,renameRoom}:{svg:RefObject<SVGSVGElement|null>;plan:Plan;img:ImgView|null;adjust:boolean;cropping:boolean;draft:ImageCrop|null;drag:Drag|null;setDrag:(d:null)=>void;pz:PanZoom;px:number;P:(n:number)=>number;scaleLen:number;unit:Unit;online:(id:string)=>boolean;canEdit:boolean;showRange:boolean;hoverRoom:string;setHoverRoom:(id:string)=>void;hover:string;setHover:(id:string)=>void;focusId:string;dots:Dot[];wiredDot:(WiredFocus&{x:number;y:number;room:string})|undefined;nameOf:(id:string)=>string;move:(e:React.PointerEvent)=>void;start:StartFn;renameRoom:(id:string)=>void}){
 return <>
    <svg ref={svg} viewBox={`${pz.vx} ${pz.vy} ${pz.vw} ${pz.vh}`} className={"fp-svg"+(pz.k>1?" zoomed":"")+(!canEdit&&pz.k===1?" fp-touch-pan":"")+(plan.image?" has-image":"")+((adjust||cropping)&&img?" adjusting":"")} onPointerDown={pz.down} onPointerMove={e=>{if(!pz.move(e))move(e)}} onPointerUp={e=>{pz.up(e);setDrag(null)}} onPointerCancel={pz.up} role="group" aria-label="Floor plan">
     <defs>
      <pattern id="fp-grid" width="1" height="1" patternUnits="userSpaceOnUse"><path d="M1 0H0V1" fill="none" stroke="var(--rgba-15-18-26-a0070)" strokeWidth="0.02"/></pattern>
      <radialGradient id="fp-coverage"><stop offset="0" stopColor="var(--violet-05)" stopOpacity=".16"/><stop offset=".45" stopColor="var(--violet-05)" stopOpacity=".07"/><stop offset="1" stopColor="var(--violet-05)" stopOpacity="0"/></radialGradient>
      <radialGradient id="fp-glow-on"><stop offset="0" stopColor="var(--green-01)" stopOpacity=".6"/><stop offset=".5" stopColor="var(--green-01)" stopOpacity=".18"/><stop offset="1" stopColor="var(--green-01)" stopOpacity="0"/></radialGradient>
      <radialGradient id="fp-glow-off"><stop offset="0" stopColor="var(--red-04)" stopOpacity=".35"/><stop offset="1" stopColor="var(--red-04)" stopOpacity="0"/></radialGradient>
      <radialGradient id="fp-glow-focus"><stop offset="0" stopColor="var(--orange)" stopOpacity=".55"/><stop offset=".5" stopColor="var(--orange)" stopOpacity=".18"/><stop offset="1" stopColor="var(--orange)" stopOpacity="0"/></radialGradient>
     </defs>
     <rect x={pz.vx} y={pz.vy} width={pz.vw} height={pz.vh} fill="url(#fp-grid)"/>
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
     {plan.rooms.map((r,ri)=>{const clipId="fp-room-"+ri,wpx=r.w/px,hpx=r.h/px,showName=wpx>=50,showArea=wpx>=90&&hpx>=44,{fontPx,lines}=fitRoomName(r.name,Math.max(18,wpx-16)),cx=r.x+r.w/2,half=(lines.length-1)*P(fontPx*1.25)/2,y0=r.y+P(14)+P(fontPx*.6);return <g key={r.id} onPointerEnter={()=>setHoverRoom(r.id)} onPointerLeave={()=>setHoverRoom("")}>
      <clipPath id={clipId}><rect x={r.x} y={r.y} width={r.w} height={r.h} rx={P(6)}/></clipPath><rect x={r.x} y={r.y} width={r.w} height={r.h} rx={P(6)} className="fp-room" data-tint={ri%6} onPointerDown={e=>start(e,"room",r.id,r.x,r.y)} style={{cursor:canEdit?"move":"default"}}><title>{r.name}</title></rect>
      {showName&&<text x={cx} y={y0} textAnchor="middle" className={canEdit?"fp-room-name edit":"fp-room-name"} style={{fontSize:P(fontPx)}} clipPath={"url(#"+clipId+")"} role={canEdit?"button":undefined} tabIndex={canEdit?0:undefined} aria-label={canEdit?"Rename "+r.name:undefined} onKeyDown={canEdit?(e=>{if(e.key==="Enter"||e.key===" "){e.preventDefault();renameRoom(r.id)}}):undefined} onClick={()=>canEdit&&renameRoom(r.id)}>{canEdit&&<title>Click to rename</title>}{lines.map((line,i)=><tspan key={i} x={cx} dy={i===0?0:P(fontPx*1.25)}>{line}</tspan>)}</text>}
      {showName&&showArea&&<text x={cx} y={y0+half+P(15)} textAnchor="middle" className="fp-room-size" style={{fontSize:P(11)}} clipPath={"url(#"+clipId+")"}>{areaText(r.w,r.h,unit)}</text>}
      {canEdit&&<rect x={r.x+r.w-P(5)} y={r.y+r.h-P(5)} width={P(10)} height={P(10)} rx={P(2)} className={hoverRoom===r.id||drag?.key===r.id?"fp-handle show":"fp-handle"} onPointerDown={e=>start(e,"size",r.id,0,0)}><title>Drag to resize (hold Shift for free sizing)</title></rect>}</g>})}
     {showRange&&plan.placements.map(a=><g key={"cov"+a.device_id} pointerEvents="none"><circle cx={a.x} cy={a.y} r={RANGE_M} fill="url(#fp-coverage)"/></g>)}
     {(()=>{const labels:{x0:number;x1:number;y:number}[]=[];return plan.placements.map(a=>{const name=nameOf(a.device_id),w=P(name.length*6.6+16),on=online(a.device_id);let ly=a.y+P(22);while(labels.some(l=>Math.abs(l.y-ly)<P(18)&&a.x-w/2<l.x1&&a.x+w/2>l.x0))ly+=P(14);labels.push({x0:a.x-w/2,x1:a.x+w/2,y:ly});
      return <g key={a.device_id} className="fp-ap-g" onPointerDown={e=>start(e,"ap",a.device_id,a.x,a.y)} style={{cursor:canEdit?"grab":"default"}}>
       <circle cx={a.x} cy={a.y} r={P(14)} className={on?"fp-ap online":"fp-ap offline"}/>
       <Wifi x={a.x-P(7)} y={a.y-P(7)} width={P(14)} height={P(14)} className={on?"fp-ap-icon":"fp-ap-icon off"} pointerEvents="none"/>
       <rect x={a.x-w/2} y={ly-P(9)} width={w} height={P(18)} rx={P(9)} className="fp-ap-pill" pointerEvents="none"/>
       <text x={a.x} y={ly+P(4)} textAnchor="middle" className="fp-ap-name" style={{fontSize:P(12)}} pointerEvents="none">{name}</text></g>})})()}
     {(()=>{const {singles,clusters}=clusterDots(dots,P(12),focusId);return <>
      {singles.map(({c,x,y})=><g key={c.id} opacity={confidenceOpacity[c.placement_confidence]??1} onPointerEnter={()=>setHover(c.id)} onPointerLeave={()=>setHover("")}>
       <circle cx={x} cy={y} r={P(c.connected?11:7)} fill={c.id===focusId?"url(#fp-glow-focus)":c.connected?"url(#fp-glow-on)":"url(#fp-glow-off)"} pointerEvents="none"/>
       <circle cx={x} cy={y} r={P(5)} className={(c.connected?"fp-client on":"fp-client off")+(c.id===focusId?" focus":"")} pointerEvents="none"/>
       <circle cx={x} cy={y} r={P(9)} fill="transparent" className="fp-hit"/></g>)}
      {clusters.map(k=><g key={"k"+k.dots[0].c.id} onPointerEnter={()=>setHover("cluster:"+k.dots[0].c.id)} onPointerLeave={()=>setHover("")}>
       <circle cx={k.x} cy={k.y} r={P(11)} className="fp-cluster"/><text x={k.x} y={k.y+P(4)} textAnchor="middle" className="fp-cluster-n" fontSize={P(11)} pointerEvents="none">{k.dots.length}</text></g>)}</>})()}
     {wiredDot&&<g className="fp-wired-g" onPointerEnter={()=>setHover(wiredDot.id)} onPointerLeave={()=>setHover("")}>
      <circle cx={wiredDot.x} cy={wiredDot.y} r={P(9)} fill="url(#fp-glow-focus)" pointerEvents="none"/>
      <rect x={wiredDot.x-P(2.4)} y={wiredDot.y-P(2.4)} width={P(4.8)} height={P(4.8)} rx={P(1)} className="fp-client wired focus" pointerEvents="none"/>
      <circle cx={wiredDot.x} cy={wiredDot.y} r={P(9)} fill="transparent" className="fp-hit"/></g>}
     <ScaleBar x={pz.vx} y={pz.vy+pz.vh} P={P} len={scaleLen} unit={unit}/>
    </svg>
    {(()=>{const d=dots.find(v=>v.c.id===hover);if(!d)return null;const c=d.c,fx=(d.x-pz.vx)/pz.vw,fy=(d.y-pz.vy)/pz.vh;if(off(fx,fy))return null;return <Tip fx={fx} fy={fy}><b>{c.label||c.name||"Unknown device"}</b><span>{nameOf(placedAt(c))}{d.room?" · "+d.room:""}{c.connected&&c.signal_dbm!==null?" · "+c.signal_dbm+" dBm":""}</span><small>{c.mac_hint} · {c.connected?"connected":"last seen "+timeAgo(c.last_seen)} · {confidenceText[c.placement_confidence]??""}</small></Tip>})()}
    {hover.startsWith("cluster:")&&(()=>{const k=clusterDots(dots,P(12),focusId).clusters.find(x=>"cluster:"+x.dots[0].c.id===hover);if(!k)return null;const fx=(k.x-pz.vx)/pz.vw,fy=(k.y-pz.vy)/pz.vh;if(off(fx,fy))return null;return <Tip fx={fx} fy={fy}><b>{k.dots.length} devices here</b><span>{k.dots.slice(0,8).map(d=>d.c.label||d.c.name||"Unknown device").join(", ")}{k.dots.length>8?" …":""}</span></Tip>})()}
    {wiredDot&&hover===wiredDot.id&&(()=>{const fx=(wiredDot.x-pz.vx)/pz.vw,fy=(wiredDot.y-pz.vy)/pz.vh;if(off(fx,fy))return null;return <Tip fx={fx} fy={fy}><b>{wiredDot.name||wiredDot.macHint}</b><span>Wired to {wiredDot.deviceName}{wiredDot.port?" · "+wiredDot.port:""}{wiredDot.room?" · "+wiredDot.room:""}</span><small>{wiredDot.macHint} · room of the port, not a measured position</small></Tip>})()}
 </>;
}
