import { navigate, pathOf, sectionOf, sections, usePage } from "../nav";
import type { SectionKey } from "../nav";
import { House, Router, MapPinned, Download, Wifi, History, Coffee, Heart } from "lucide-react";
import type { ReactNode } from "react";

const roleLabel:Record<string,string>={admin:"Administrator",operator:"Operator",readonly:"Read-only"};
export const sectionIcons:Record<SectionKey,ReactNode>={home:<House size={18}/>,devices:<Router size={18}/>,map:<MapPinned size={18}/>,updates:<Download size={18}/>,wifi:<Wifi size={18}/>,activity:<History size={18}/>};

export default function Sidebar({deviceCount,username,role}:{deviceCount:number;username:string;role:string}){
 const section=sectionOf(usePage());
 return <aside className="sidebar"><div className="brand"><div className="brand-icon"><Router size={21}/></div><div><b>openmanage</b><small>YOUR OPENWRT DEVICES</small></div></div>
  <nav aria-label="Main">{sections.map(s=>{const to=pathOf(s.pages[0]);return <a key={s.key} href={to} className={s.key===section.key?"active":""} aria-current={s.key===section.key?"page":undefined} onClick={e=>{if(e.metaKey||e.ctrlKey||e.shiftKey||e.button!==0)return;e.preventDefault();navigate(to)}}>{sectionIcons[s.key]} {s.label}{s.key==="devices"&&<span className="count">{deviceCount}</span>}</a>})}</nav>
  <div className="sidebar-bottom"><div className="support"><small>Free and open source</small><div className="support-links"><a className="support-btn kofi" href="https://ko-fi.com/nishant19836" target="_blank" rel="noopener noreferrer"><Coffee size={14}/> Ko-fi</a><a className="support-btn paypal" href="https://paypal.me/nishantjha1659" target="_blank" rel="noopener noreferrer"><Heart size={14}/> PayPal</a></div></div><div className="profile"><span className="avatar">{username.slice(0,2).toUpperCase()}</span><div><b>{username}</b><small>{roleLabel[role]??role}</small></div></div></div></aside>;
}
