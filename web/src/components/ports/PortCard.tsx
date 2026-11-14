import { Cable, EthernetPort, Pencil, Wifi } from "lucide-react";

export type PortKind = "ethernet" | "wan" | "uplink" | "radio";
export type PortStatus = "connected" | "nolink" | "unread";

const statusText: Record<PortStatus, string> = { connected: "Connected", nolink: "No link", unread: "Not read" };

// One port or radio. Presentational only: the grid decides every text, this draws it.
// With onEdit the whole card is a button that opens the note editor.
export default function PortCard({ label, kind, status, live = false, title, meta, tip, editName, onEdit }:
  { label: string; kind: PortKind; status: PortStatus; live?: boolean; title: string; meta?: string; tip?: string; editName?: string; onEdit?: () => void }) {
  const Icon = kind === "radio" ? Wifi : kind === "wan" || kind === "uplink" ? Cable : EthernetPort;
  const body = <>
    <span className="port-card-head"><Icon size={18} aria-hidden="true" /><span>{label}</span>{onEdit && <Pencil size={14} className="port-edit-icon" aria-hidden="true" />}</span>
    <span className="port-card-title" title={title}>{title}</span>
    <span className="port-card-meta"><span className={"port-led " + status + (live ? " live" : "")} aria-hidden="true" />{statusText[status]}</span>
    {meta && <span className="port-card-meta">{meta}</span>}
  </>;
  return onEdit
    ? <button type="button" className="port-card" data-kind={kind} data-status={status} aria-label={`Edit note for ${editName}`} title={`Edit note for ${editName}`} onClick={onEdit}>{body}</button>
    : <div className="port-card" data-kind={kind} data-status={status} title={tip}>{body}</div>;
}
