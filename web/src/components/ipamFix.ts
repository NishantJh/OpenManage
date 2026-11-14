import type { IpamAddress, IpamConflict } from "../types";

// Plain-words cause and a recommended fix for one address problem. Pure: reads only the
// conflict (masked MACs, never full ones) and the address list. Nothing here writes anything.
export type FixOption={key:string;label:string;ip:string;prefixes:string[]};
export type FixPlan={title:string;cause:string;options:FixOption[];recommended:string;nothing?:string};

// A random "private" MAC has 2, 6, A or E as the second hex digit of its first byte (phones).
export const isPrivateMAC=(hint:string)=>"26ae".includes((hint[1]??"").toLowerCase());
const prefix=(hint:string)=>hint.slice(0,8).toLowerCase();

const srcName:Record<string,string>={lease:"DHCP lease",reservation:"reservation",neighbour:"seen on network",managed_device:"managed device",note:"note"};
const srcOf=(a?:IpamAddress)=>a?" – "+(a.sources.filter(x=>x!=="note").map(x=>srcName[x]??x).join(", ")||"no source"):"";

export function planFix(c:IpamConflict,addresses:IpamAddress[]):FixPlan|null{
 if(c.kind==="ip_multiple_macs"&&c.ip){
  const hints=[...new Set(c.mac_hints??[])];
  if(hints.length<2)return null;
  const priv=hints.filter(isPrivateMAC),stable=hints.filter(h=>!isPrivateMAC(h));
  const opt=(h:string):FixOption=>({key:h,label:`Keep ${c.ip} for the device ${h}`,ip:c.ip!,prefixes:[prefix(h)]});
  if(priv.length===hints.length)return {title:`${c.ip} was claimed by random private addresses`,
   cause:"Phones and laptops hide behind a random private address that changes. Most likely one device changed address and left an old lease behind.",
   options:[],recommended:"",nothing:"Nothing to fix. The old lease runs out by itself and this warning goes away."};
  if(stable.length===1&&priv.length>0)return {title:`${c.ip} is claimed by ${hints.length} devices`,
   cause:"One of them uses a random private address, so it is probably a phone with an old lease. The other has a fixed address.",
   options:[opt(stable[0])],recommended:stable[0]};
  const ouis=new Set(hints.map(prefix));
  if(ouis.size===1)return {title:`${c.ip} is claimed by ${hints.length} addresses from the same maker`,
   cause:"Same maker on both, so most likely one device connected by cable and Wi-Fi at the same time.",
   options:[{key:"both",label:`Keep ${c.ip} for both (one device)`,ip:c.ip,prefixes:[...ouis]}],recommended:"both"};
  return {title:`${c.ip} is claimed by ${hints.length} different devices`,
   cause:"Different makers, so two real devices want one address. Pick the one that should keep it.",
   options:hints.map(opt),recommended:hints[0]};
 }
 if(c.kind==="duplicate_hostname"&&c.ips&&c.ips.length>=2){
  const rows=c.ips.map(ip=>addresses.find(a=>a.ip===ip)).filter((a):a is IpamAddress=>!!a);
  const newest=[...rows].sort((a,b)=>(b.last_seen??"").localeCompare(a.last_seen??""))[0]?.ip??c.ips[0];
  return {title:`One name on ${c.ips.length} addresses`,
   cause:"Usually one device holding two leases, for example on cable and Wi-Fi, or after it changed address. The old lease runs out by itself.",
   options:c.ips.map(ip=>({key:ip,label:`Keep ${ip}`+srcOf(rows.find(a=>a.ip===ip))+(ip===newest?" (seen most recently)":""),ip,prefixes:[]})),recommended:newest};
 }
 return null;
}
