import { Maximize2, Minus, Plus } from "lucide-react";
import { Button } from "../ui";
import { MAX_ZOOM } from "./usePanZoom";
import type { PanZoom } from "./usePanZoom";

// Zoom buttons at the bottom-right of the plan. Wheel, pinch and drag do the same.
export default function ZoomControls({pz}:{pz:PanZoom}){
 return <div className="fp-zoom" role="group" aria-label="Zoom the plan">
  <Button variant="icon" ariaLabel="Zoom in" title="Zoom in" disabled={pz.k>=MAX_ZOOM} onClick={pz.zoomIn} icon={<Plus size={16}/>}/>
  <Button variant="icon" ariaLabel="Zoom out" title="Zoom out" disabled={pz.k<=1} onClick={pz.zoomOut} icon={<Minus size={16}/>}/>
  <Button variant="icon" ariaLabel="Fit to plan" title="Fit to plan" disabled={pz.k<=1} onClick={pz.fit} icon={<Maximize2 size={15}/>}/>
 </div>;
}
