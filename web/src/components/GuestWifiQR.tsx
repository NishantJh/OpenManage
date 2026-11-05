import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { QrCode, EyeOff, AlertTriangle, Send } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import GuestPassPreview from "./GuestPassPreview";
import type { ChatDestination, Device, GuestWifiAP, GuestWifiList } from "../types";

// Shows a join-Wi-Fi QR for an existing guest network, from the device's latest stored
// snapshot. Nothing is sent to the device. The image is held only as a blob URL in memory
// while shown; the passphrase is inside the image and is never displayed as text.
export default function GuestWifiQR({devices,role}:{devices:Device[];role:string}){
 const [deviceID,setDeviceID]=useState(""),[list,setList]=useState<GuestWifiList|null>(null),[error,setError]=useState(""),[loading,setLoading]=useState(false);
 const [shown,setShown]=useState<{section:string;url:string}|null>(null),[busy,setBusy]=useState("");
 const choices=devices.filter(d=>d.has_key);
 // Send-to-chat dialog state. Nothing here is persisted; closing the dialog discards it.
 const [sendAP,setSendAP]=useState<GuestWifiAP|null>(null),[dests,setDests]=useState<ChatDestination[]|null>(null),[destID,setDestID]=useState(""),[confirmLeaves,setConfirmLeaves]=useState(false),[withText,setWithText]=useState(false),[sending,setSending]=useState(false),[sendError,setSendError]=useState(""),[sendDone,setSendDone]=useState("");
 async function openSend(ap:GuestWifiAP){
  setSendAP(ap);setDests(null);setDestID("");setConfirmLeaves(false);setWithText(false);setSendError("");setSendDone("");
  try{
   const list=await apiJSON<ChatDestination[]>("/api/chat-destinations","GET",undefined,"Could not load chat destinations");
   setDests(list.filter(d=>!d.disabled));
  }catch(e){setDests([]);setSendError(e instanceof Error?e.message:"Could not load chat destinations")}
 }
 function closeSend(){setSendAP(null);setConfirmLeaves(false);setWithText(false)}
 async function doSend(ev:FormEvent){
  ev.preventDefault();if(!sendAP||!destID||!confirmLeaves)return;
  setSending(true);setSendError("");
  try{
   await apiJSON("/api/devices/"+encodeURIComponent(deviceID)+"/guest-wifi/"+encodeURIComponent(sendAP.section)+"/send","POST",{destination_id:destID,confirm_passphrase_leaves_network:true,include_passphrase_text:withText},"Could not send the QR code");
   setSendDone("Sent. The QR code is now in that chat.");setConfirmLeaves(false);
  }catch(e){setSendError(e instanceof Error?e.message:"Could not send the QR code")}
  finally{setSending(false)}
 }

 function hide(){setShown(null)}
 // Revoke the blob URL whenever it is replaced, hidden, or the panel unmounts.
 useEffect(()=>{const url=shown?.url;return()=>{if(url)URL.revokeObjectURL(url)}},[shown]);

 async function pick(id:string){
  hide();setDeviceID(id);setList(null);setError("");
  if(!id)return;
  setLoading(true);
  try{setList(await apiJSON<GuestWifiList>("/api/devices/"+encodeURIComponent(id)+"/guest-wifi","GET",undefined,"Could not load guest networks"))}
  catch(e){setError(e instanceof Error?e.message:"Could not load guest networks")}
  finally{setLoading(false)}
 }
 async function show(ap:GuestWifiAP){
  hide();setBusy(ap.section);setError("");
  try{
   const r=await apiFetch("/api/devices/"+encodeURIComponent(deviceID)+"/guest-wifi/"+encodeURIComponent(ap.section)+"/qr.svg");
   if(!r.ok){let m="Could not make the QR code";try{m=(await r.json()).error||m}catch{/* keep default */}throw Error(m)}
   const blob=await r.blob();
   setShown({section:ap.section,url:URL.createObjectURL(blob)});
  }catch(e){setError(e instanceof Error?e.message:"Could not make the QR code")}
  finally{setBusy("")}
 }
 return <div className="table-card guest-wifi-qr">
  <div className="table-meta"><span>Pick a device, then show the code for one of its guest networks.</span></div>
  <div className="notice"><AlertTriangle size={14}/> Anyone who scans this code gets the Wi-Fi password.</div>
  <label>Device <select value={deviceID} onChange={e=>void pick(e.target.value)}><option value="">Choose a device</option>{choices.map(d=><option key={d.id} value={d.id}>{d.name}</option>)}</select></label>
  {error&&<div className="error">{error}</div>}
  {loading&&<small>Loading...</small>}
  {list&&<>
   <small>Built from the latest stored snapshot{list.snapshot_captured_at&&<> ({new Date(list.snapshot_captured_at).toLocaleString()})</>}, not read from the device now. If the guest Wi-Fi changed since, capture a new snapshot first.</small>
   {list.note&&<div className="notice">{list.note}</div>}
   {list.networks.map(ap=><div className="roaming-network" key={ap.section}>
    <div className="roaming-head"><b>{ap.ssid||"(no name)"}</b><small>{ap.network} · {ap.security}{ap.hidden?" · hidden":""}{ap.disabled?" · turned off":""}</small></div>
    {ap.qr_supported
     ?(shown?.section===ap.section
       ?<div><img src={shown.url} alt={"Wi-Fi QR code for "+ap.ssid} width={256} height={256}/><div><button className="secondary" onClick={hide}><EyeOff size={14}/> Hide QR</button></div></div>
       :<div className="tools"><button disabled={busy!==""} onClick={()=>void show(ap)}><QrCode size={14}/> {busy===ap.section?"Making...":"Show QR"}</button> <button className="secondary" onClick={()=>void openSend(ap)}><Send size={14}/> Send to chat…</button></div>)
     :<div className="notice">{ap.qr_unsupported_reason||"A QR code is not available for this network."}</div>}
   </div>)}
  </>}
  {deviceID&&<GuestPassPreview deviceID={deviceID}/>}
  {sendAP&&<div className="overlay" onMouseDown={e=>{if(e.target===e.currentTarget)closeSend()}}><form className="modal" onSubmit={doSend}>
   <div className="modal-head"><div><div className="eyebrow">GUEST WI-FI</div><h2>Send to chat</h2><p>Sends the join QR code for <b>{sendAP.ssid}</b> as a picture.</p></div><button type="button" className="close" onClick={closeSend}>×</button></div>
   {dests===null?<small>Loading...</small>:dests.length===0
    ?<div className="notice">{role==="admin"?"Add a chat destination in Settings (the Chat destinations panel on this page).":"No chat destination is set up. Ask an administrator."}</div>
    :<label>Send to<select required value={destID} onChange={e=>setDestID(e.target.value)}><option value="">Choose a chat</option>{dests.filter(d=>d.kind==="telegram"||d.kind==="discord").map(d=><option key={d.id} value={d.id}>{d.label} ({d.kind==="telegram"?"Telegram":"Discord"})</option>)}</select></label>}
   <div className="notice"><AlertTriangle size={14}/> The chat service (Telegram/Discord) will store this Wi-Fi password. Anyone in that chat can join your guest network.</div>
   <label className="settings-risk-ack"><input type="checkbox" required checked={confirmLeaves} onChange={e=>setConfirmLeaves(e.target.checked)}/> I understand the Wi-Fi password leaves my network</label>
   <label className="settings-risk-ack"><input type="checkbox" checked={withText} onChange={e=>setWithText(e.target.checked)}/> Also send the password as text</label>
   {sendError&&<div className="error">{sendError}</div>}
   {sendDone&&<div className="notice">{sendDone}</div>}
   <div className="modal-actions"><button type="button" className="secondary" onClick={closeSend}>{sendDone?"Close":"Cancel"}</button><button className="primary" disabled={sending||!destID||!confirmLeaves}>{sending?"Sending…":<><Send size={15}/> Send</>}</button></div>
  </form></div>}
 </div>;
}
