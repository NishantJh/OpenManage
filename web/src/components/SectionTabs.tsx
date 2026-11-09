import { navigate, pages, pathOf, sectionOf, useDeviceRoute, usePage } from "../nav";
import type { PageKey } from "../nav";

const adminOnly:PageKey[]=["deviceSettings","settings","people"];

// Tabs for the pages inside one sidebar section. Pages only administrators can use are hidden for everyone else.
export default function SectionTabs({role}:{role:string}){
 const page=usePage(),section=sectionOf(page),route=useDeviceRoute();
 const keys=(section.tabs??section.pages).filter(k=>k!=="device"&&(role==="admin"||!adminOnly.includes(k)));
 if(route)return null;
 if(keys.length<2)return null;
 return <div role="navigation" className="section-tabs" aria-label={section.label+" pages"}>{keys.map(k=>{const label=pages.find(p=>p.key===k)!.label;return <a key={k} href={pathOf(k)} className={k===page?"active":""} aria-current={k===page?"page":undefined} onClick={e=>{if(e.metaKey||e.ctrlKey||e.shiftKey||e.button!==0)return;e.preventDefault();navigate(pathOf(k))}}>{label}</a>})}</div>;
}
