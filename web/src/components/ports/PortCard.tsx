import type { KeyboardEvent } from "react";
import { Cable, EthernetPort, Wifi } from "lucide-react";

export type PortKind = "ethernet" | "wan" | "uplink" | "radio";
export type PortStatus = "connected" | "nolink" | "unread";

// One port or radio. Presentational only: the grid decides every text, this draws it.
// With onEdit the card is clickable and opens the note editor.
export default function PortCard({ label, kind, status, title, meta, number, tip, editName, onEdit }:
  { label: string; kind: PortKind; status: PortStatus; title: string; meta?: string; number?: string; tip?: string; editName?: string; onEdit?: () => void }) {
  const className = "usage-port" + (kind === "wan" ? " wan" : "") + (kind === "radio" ? " wifi" : "") + (kind === "uplink" ? " uplink" : "")
    + (status === "unread" ? " unknown" : status === "nolink" ? " idle" : "") + (onEdit ? " editable" : "") + (label ? "" : " no-label");
  const editLabel = `Edit the note for ${editName}`;
  return <div className={className} title={onEdit ? editLabel : tip}
    {...(onEdit ? {
      role: "button", tabIndex: 0, "aria-label": editLabel,
      onClick: onEdit,
      onKeyDown: (e: KeyboardEvent) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onEdit() } },
    } : {})}>
    <span className={"usage-led " + (status === "connected" ? "on" : status === "unread" ? "unknown" : "idle")} />
    {number && <span className="usage-port-no" aria-hidden="true">{number}</span>}
    {kind === "radio" ? <Wifi size={18} /> : kind === "wan" || kind === "uplink" ? <Cable size={18} /> : <EthernetPort size={18} />}
    {label && <small>{label}</small>}
    <em>{title}</em>
    {meta && <span className="usage-port-sub">{meta}</span>}
  </div>;
}
