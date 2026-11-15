import { Button } from "../ui";
import { Cable, EthernetPort, Pencil, Wifi } from "lucide-react";

export type PortKind = "ethernet" | "wan" | "uplink" | "radio";
export type PortStatus = "connected" | "nolink" | "unread";

const statusText: Record<PortStatus, string> = {
  connected: "Connected",
  nolink: "No link",
  unread: "Not read",
};

// One port or radio. Presentational only: the grid decides every text, this draws it.
// With onEdit the whole card is a button that opens the note editor.
export default function PortCard({
  label,
  kind,
  status,
  live = false,
  title,
  meta,
  tip,
  editName,
  onEdit,
}: {
  label: string;
  kind: PortKind;
  status: PortStatus;
  live?: boolean;
  title: string;
  meta?: string;
  tip?: string;
  editName?: string;
  onEdit?: () => void;
}) {
  const Icon = kind === "radio" ? Wifi : kind === "wan" || kind === "uplink" ? Cable : EthernetPort;
  const body = (
    <>
      <span className="port-card-head">
        <Icon size={18} aria-hidden="true" />
        <span>{label}</span>
        {onEdit && <Pencil size={14} className="port-edit-icon" aria-hidden="true" />}
      </span>
      <span className="port-card-title" title={title}>
        {title}
      </span>
      <span className="port-card-meta">
        <span className={"port-led " + status + (live ? " live" : "")} aria-hidden="true" />
        {statusText[status]}
      </span>
      {meta && <span className="port-card-meta">{meta}</span>}
    </>
  );
  // With onEdit, a kit Button covers the whole card, so it is one real button with a clear name.
  return (
    <div
      className={"port-card" + (onEdit ? " editable" : "")}
      data-kind={kind}
      data-status={status}
      title={onEdit ? undefined : tip}
    >
      {body}
      {onEdit && (
        <Button
          variant="tile"
          className="port-hit"
          ariaLabel={`Edit note for ${editName}`}
          title={`Edit note for ${editName}`}
          onClick={onEdit}
        />
      )}
    </div>
  );
}
