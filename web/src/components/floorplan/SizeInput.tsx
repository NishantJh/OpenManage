import { useEffect, useState } from "react";
import { TextInput } from "../ui";
import { FT, MAX_FT, MIN_FT, toFt } from "./geometry";

// A feet field (the plan itself is in metres) that can be typed into freely (empty or
// half-typed values are kept as text) and only changes the plan once the text is a valid size.
export default function SizeInput({label,value,onCommit,minFt=MIN_FT}:{label:string;value:number;onCommit:(v:number)=>void;minFt?:number}){
 const [text,setText]=useState(String(toFt(value))),[focused,setFocused]=useState(false);
 useEffect(()=>{if(!focused)setText(String(toFt(value)))},[value,focused]);
 return <TextInput ariaLabel={label} type="number" inputMode="decimal" min={minFt} max={MAX_FT} step={0.25} size="sm" value={text} onFocus={()=>setFocused(true)} onBlur={()=>setFocused(false)} onChange={v=>{setText(v);const n=Number(v);if(v!==""&&n>=minFt&&n<=MAX_FT)onCommit(n*FT)}}/>;
}
