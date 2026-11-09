import { navigate, pages, pathOf, sectionOf, useDeviceRoute, usePage } from "../nav";
import type { PageKey } from "../nav";
import { Tabs } from "./ui";

const adminOnly:PageKey[]=["deviceSettings","settings","people"];

// Tabs for the pages inside one sidebar section. Pages only administrators can use are hidden for everyone else.
export default function SectionTabs({role}:{role:string}){
 const page=usePage(),section=sectionOf(page),route=useDeviceRoute();
 const keys=(section.tabs??section.pages).filter(k=>k!=="device"&&(role==="admin"||!adminOnly.includes(k)));
 if(route)return null;
 if(keys.length<2)return null;
 return <Tabs items={keys.map(k=>({key:k,label:pages.find(p=>p.key===k)!.label}))} value={page} onChange={k=>navigate(pathOf(k))} label={section.label+" pages"}/>;
}
