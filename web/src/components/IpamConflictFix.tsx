import { useState } from "react";
import { Button, Callout, Select } from "./ui";
import type { IpamAddress, IpamConflict } from "../types";
import type { ReservationDraft } from "./IpamReservations";
import { planFix } from "./ipamFix";

// One guided card for one address problem: plain-words cause, a recommended choice already
// picked, then the normal reservation preview. Nothing is written here; the reservation form
// still needs Preview, the client-impact tickbox where it applies, and Apply.
export default function IpamConflictFix({conflict,addresses,routerFor,onDraft,onClose}:{conflict:IpamConflict;addresses:IpamAddress[];routerFor:(a:IpamAddress)=>string;onDraft:(d:ReservationDraft)=>void;onClose:()=>void}){
 const plan=planFix(conflict,addresses);
 const [pick,setPick]=useState(plan?.recommended??"");
 if(!plan)return null;
 const opt=plan.options.find(o=>o.key===pick);
 const row=opt?addresses.find(a=>a.ip===opt.ip):undefined;
 const go=()=>{
  if(!opt||!row)return;
  const base={deviceId:row.reservation_device_id??routerFor(row),ip:opt.ip,name:row.hostname,macs:"",fromIP:opt.ip,fromPrefixes:opt.prefixes.length?opt.prefixes:undefined};
  onDraft(row.reservation_device_id?{...base,op:"edit",targetIP:opt.ip}:{...base,op:"add"});
 };
 return <Callout tone="info" className="ipam-fix" title={plan.title}>
  <p>{plan.cause}</p>
  {plan.nothing&&<p><strong>{plan.nothing}</strong></p>}
  {plan.options.length>0&&<>
   {plan.options.length>1&&<Select label="Which one should keep the address?" value={pick} onChange={setPick} options={plan.options.map(o=>({value:o.key,label:o.label}))}/>}
   <p className="muted">Next you see a preview. Nothing changes until you press Apply, and nobody is disconnected.</p>
  </>}
  <div className="tools">
   {plan.options.length>0&&<Button onClick={go} disabled={!opt||!row}>{plan.options.length===1?plan.options[0].label+" – preview":"Preview this fix"}</Button>}
   <Button variant="secondary" onClick={onClose}>{plan.options.length>0?"Not now":"Got it"}</Button>
  </div>
 </Callout>;
}
