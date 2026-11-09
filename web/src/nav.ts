import { useEffect, useState } from "react";

export const pages=[
 {path:"/",key:"overview",label:"Home"},
 {path:"/devices",key:"devices",label:"Devices"},
 {path:"/usage",key:"usage",label:"Usage"},
 {path:"/settings",key:"settings",label:"Device settings"},
 {path:"/backups",key:"backups",label:"Backups"},
 {path:"/monitoring",key:"monitoring",label:"Checks"},
 {path:"/addresses",key:"ipam",label:"Addresses"},
 {path:"/floor-plan",key:"floorplan",label:"Map"},
 {path:"/firmware",key:"firmware",label:"Firmware updates"},
 {path:"/firmware/advanced",key:"firmwareAdvanced",label:"Rollouts & software"},
 {path:"/configuration",key:"configuration",label:"Wi-Fi"},
 {path:"/people",key:"people",label:"People"},
 {path:"/activity",key:"activity",label:"Activity"},
 {path:"/devices/:id",key:"device",label:"Device"},
] as const;
export type PageKey=typeof pages[number]["key"];

export type SectionKey="home"|"devices"|"usage"|"map"|"updates"|"wifi"|"people"|"activity";
// The sidebar shows sections; a section with several pages shows them as tabs above the page.
export const sections:{key:SectionKey;label:string;pages:PageKey[]}[]=[
 {key:"home",label:"Home",pages:["overview"]},
 {key:"devices",label:"Devices",pages:["devices","settings","backups","monitoring","ipam","device"]},
 {key:"usage",label:"Usage",pages:["usage"]},
 {key:"map",label:"Map",pages:["floorplan"]},
 {key:"updates",label:"Firmware updates",pages:["firmware","firmwareAdvanced"]},
 {key:"wifi",label:"Wi-Fi",pages:["configuration"]},
 {key:"people",label:"People",pages:["people"]},
 {key:"activity",label:"Activity",pages:["activity"]},
];
export function sectionOf(page:PageKey){return sections.find(s=>s.pages.includes(page))!}
export function pathOf(page:PageKey){return pages.find(p=>p.key===page)!.path}

function currentPage():PageKey{
 if(window.location.pathname.replace(/\/+$/,"")==="/access")return "activity"; // old address of the audit log
 if(window.location.pathname.startsWith("/settings/"))return "settings";
 if(window.location.pathname.startsWith("/devices/"))return "device";
 const p=window.location.pathname.replace(/\/+$/,"")||"/";
 return pages.find(x=>x.path===p)?.key??"overview";
}

export function navigate(path:string){
 if(window.location.pathname!==path)window.history.pushState(null,"",path);
 window.dispatchEvent(new PopStateEvent("popstate"));
 window.scrollTo(0,0);
}

export function usePage():PageKey{
 const [page,setPage]=useState<PageKey>(currentPage);
 useEffect(()=>{const on=()=>setPage(currentPage());window.addEventListener("popstate",on);return()=>window.removeEventListener("popstate",on)},[]);
 return page;
}

export type DeviceTab="overview"|"settings"|"backups"|"updates";
export function deviceTabPath(id:string,tab:DeviceTab){return tab==="settings"?"/settings/"+id:"/devices/"+id+(tab==="overview"?"":"/"+tab)}
// The device page lives at /devices/<id>[/backups|/updates]; its settings tab keeps the existing /settings/<id> address.
export function useDeviceRoute():{id:string;tab:DeviceTab}|null{
 usePage();
 const parts=window.location.pathname.replace(/\/+$/,"").split("/").filter(Boolean).map(decodeURIComponent);
 if(parts[0]==="settings"&&parts.length===2)return {id:parts[1],tab:"settings"};
 if(parts[0]==="devices"&&parts.length>=2){const tab=parts[2]==="backups"||parts[2]==="updates"?parts[2]:"overview";return {id:parts[1],tab}}
 return null;
}
