import type { ConnectionLink } from "./types";
import type { ConnectionLinkInput } from "./connectionsApi";
import { flatten, type InfraModel, type InfraNode } from "./infraModel";

// Pick-and-drop fix for a wrong connection. Pure rules: what can move, where it may land, and
// the link row a drop saves. The row goes to the connections store as "You set this".

export type MoveTarget = { id: string; label: string; plug?: string };

export function parseNodeId(id: string): { kind: "device" | "switch"; id: string } | null {
  const m = /^(device|switch):((?!.*:radio:).+)$/.exec(id);
  return m ? { kind: m[1] as "device" | "switch", id: m[2] } : null;
}

function find(model: InfraModel, id: string): InfraNode | undefined {
  return flatten(model.root).find((n) => n.id === id);
}

// Only a device or a switch can be moved. The router is the root and stays put.
export function canMove(model: InfraModel, id: string): boolean {
  return !!parseNodeId(id) && id !== model.root.id;
}

// A card may not land on itself or on anything behind it.
export function canDropOn(model: InfraModel, dragId: string, targetId: string): boolean {
  if (!canMove(model, dragId) || dragId === targetId) return false;
  const dragged = find(model, dragId);
  if (dragged && flatten(dragged).some((n) => n.id === targetId)) return false;
  if (targetId.startsWith("port:")) return !!model.root.deviceId;
  const t = parseNodeId(targetId);
  return !!t && (t.kind === "switch" || find(model, targetId)?.kind === "ap");
}

// The link a drop saves. A plug target means the router's cabled port; a card target means that
// switch or access point, port unknown until someone picks it.
export function buildMove(
  model: InfraModel,
  dragId: string,
  targetId: string,
  prev?: ConnectionLink,
): ConnectionLinkInput | null {
  if (!canDropOn(model, dragId, targetId)) return null;
  const child = parseNodeId(dragId)!;
  const base = { child_kind: child.kind, child_id: child.id, child_port: prev?.child_port ?? "" };
  if (targetId.startsWith("port:")) {
    return {
      ...base,
      parent_kind: "device",
      parent_id: model.root.deviceId!,
      parent_port: targetId.slice("port:".length),
      medium: "cable",
    };
  }
  const t = parseNodeId(targetId)!;
  return { ...base, parent_kind: t.kind, parent_id: t.id, parent_port: "", medium: "cable" };
}

// True when the link already says what the move would save, so the drop is a no-op.
export function sameParent(a: ConnectionLinkInput, b?: ConnectionLink): boolean {
  return (
    !!b &&
    a.parent_kind === b.parent_kind &&
    a.parent_id === b.parent_id &&
    a.parent_port === b.parent_port
  );
}

// Places the "Move to" menu offers: every router cabled port, then every switch and access point
// that is not the card itself or behind it.
export function moveTargets(model: InfraModel, dragId: string): MoveTarget[] {
  const out: MoveTarget[] = [];
  for (const b of model.root.children) {
    if (b.kind === "port" && canDropOn(model, dragId, b.id))
      out.push({ id: b.id, label: `${model.root.title}: ${b.title}`, plug: b.id });
  }
  for (const n of flatten(model.root)) {
    if ((n.kind === "switch" || n.kind === "ap") && canDropOn(model, dragId, n.id))
      out.push({ id: n.id, label: n.title });
  }
  return out;
}
