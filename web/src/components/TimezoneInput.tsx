import { COMMON_ZONES, normalizeTimezone } from "../timezone";

// City picker plus a free-text POSIX/UTC-offset field. City and offset input is
// converted to the POSIX string the device needs when the field loses focus.
export default function TimezoneInput({value,onChange,disabled}:{value:string;onChange:(value:string)=>void;disabled?:boolean}){
 const selected=COMMON_ZONES.find(z=>z.posix===value.trim())?.id??"";
 return <div className="tz-input">
  <select aria-label="Common time zones" className="secondary" value={selected} disabled={disabled} onChange={e=>{const zone=COMMON_ZONES.find(z=>z.id===e.target.value);if(zone)onChange(zone.posix)}}>
   <option value="">Common city...</option>
   {COMMON_ZONES.map(z=><option key={z.id} value={z.id}>{z.label}</option>)}
  </select>
  <input aria-label="Value" value={value} disabled={disabled} placeholder="POSIX TZ, city, or UTC+5:30" onChange={e=>onChange(e.target.value)} onBlur={()=>{const next=normalizeTimezone(value);if(!next.error&&next.value!==value)onChange(next.value)}}/>
 </div>;
}
