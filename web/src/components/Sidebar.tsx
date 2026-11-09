import { navigate, pathOf, sectionOf, sections, usePage } from "../nav";
import type { SectionKey } from "../nav";
import { House, Router, MapPinned, Download, Wifi, History, Users, BarChart3 } from "lucide-react";
import type { ReactNode } from "react";
import SupportLinks from "./SupportLinks";

const roleLabel:Record<string,string>={admin:"Administrator",operator:"Operator",readonly:"Read-only"};
export const sectionIcons:Record<SectionKey,ReactNode>={home:<House size={18}/>,devices:<Router size={18}/>,usage:<BarChart3 size={18}/>,map:<MapPinned size={18}/>,updates:<Download size={18}/>,wifi:<Wifi size={18}/>,people:<Users size={18}/>,activity:<History size={18}/>};

export default function Sidebar({deviceCount,username,role}:{deviceCount:number;username:string;role:string}){
 const section=sectionOf(usePage());
 return <aside className="sidebar"><div className="brand"><a className="brand-link" href="/" title="OpenManage home" onClick={e=>{if(e.metaKey||e.ctrlKey||e.shiftKey||e.button!==0)return;e.preventDefault();navigate("/")}}><div className="brand-icon"><Router size={21}/></div><div><b>OpenManage</b><small>YOUR OPENWRT DEVICES</small></div></a></div>
  <nav aria-label="Main">{sections.map(s=>{const to=pathOf(s.pages[0]);return <a key={s.key} href={to} className={s.key===section.key?"active":""} aria-current={s.key===section.key?"page":undefined} onClick={e=>{if(e.metaKey||e.ctrlKey||e.shiftKey||e.button!==0)return;e.preventDefault();navigate(to)}}>{sectionIcons[s.key]} {s.label}{s.key==="devices"&&<span className="count">{deviceCount}</span>}</a>})}</nav>
  <div className="sidebar-bottom"><div className="support"><small>Free and open source</small><SupportLinks/></div><div className="profile"><span className="avatar">{username.slice(0,2).toUpperCase()}</span><div><b>{username}</b><small>{roleLabel[role]??role}</small></div></div></div></aside>;
}
