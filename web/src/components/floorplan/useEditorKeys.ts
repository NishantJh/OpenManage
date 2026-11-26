import { useEffect } from "react";
import type { FloorPlan as Plan } from "../../types";
import { MAX, MAX_SIZE, MIN_SIZE, clamp, clampDoorsForRoom, isFree, roomSideLen } from "./geometry";
import type { Sel, Tool } from "./useDragEdit";

// Keys while editing: V select, R draw, D door, Ctrl+Z / Ctrl+Shift+Z undo and redo, Delete, arrows (Shift: 1 m, Alt: resize).
export function useEditorKeys({
  editing,
  sel,
  plan,
  change,
  undo,
  redo,
  setTool,
  setSel,
  deleteRoom,
  removeAp,
  deleteDoor,
}: {
  editing: boolean;
  sel: Sel;
  plan: Plan;
  change: (p: Plan) => void;
  undo: () => void;
  redo: () => void;
  setTool: (t: Tool) => void;
  setSel: (s: Sel) => void;
  deleteRoom: (id: string) => void;
  removeAp: (id: string) => void;
  deleteDoor: (id: string) => void;
}) {
  const nudge = (k: string, big: boolean, resize: boolean) => {
    if (!sel) return;
    const s = big ? 1 : 0.1,
      dx = k === "arrowleft" ? -s : k === "arrowright" ? s : 0,
      dy = k === "arrowup" ? -s : k === "arrowdown" ? s : 0;
    if (sel.kind === "ap") {
      change({
        ...plan,
        placements: plan.placements.map((a) =>
          a.device_id === sel.id ? { ...a, x: clamp(a.x + dx, MAX), y: clamp(a.y + dy, MAX) } : a,
        ),
      });
      return;
    }
    if (sel.kind === "door") {
      const door = (plan.doors ?? []).find((d) => d.id === sel.id);
      const room = door ? plan.rooms.find((r) => r.id === door.room) : undefined;
      if (!door || !room) return;
      const sideLen = roomSideLen(room, door.side);
      const delta = door.side === "n" || door.side === "s" ? dx : dy;
      if (delta === 0) return;
      const at = Math.min(Math.max(0, door.at + delta), Math.max(0, sideLen - door.width));
      change({
        ...plan,
        doors: (plan.doors ?? []).map((d) => (d.id === door.id ? { ...d, at } : d)),
      });
      return;
    }
    const cur = plan.rooms.find((r) => r.id === sel.id);
    if (!cur) return;
    const next = resize
      ? {
          ...cur,
          w: Math.min(MAX_SIZE, Math.max(MIN_SIZE, cur.w + dx)),
          h: Math.min(MAX_SIZE, Math.max(MIN_SIZE, cur.h + dy)),
        }
      : { ...cur, x: clamp(cur.x + dx, MAX - cur.w), y: clamp(cur.y + dy, MAX - cur.h) };
    if (isFree(next, plan.rooms))
      change({
        ...plan,
        rooms: plan.rooms.map((r) => (r.id === cur.id ? next : r)),
        ...(resize && plan.doors?.length ? { doors: clampDoorsForRoom(plan.doors, next) } : {}),
      });
  };

  useEffect(() => {
    if (!editing) return;
    const on = (e: KeyboardEvent) => {
      if (
        (e.target as HTMLElement).closest(
          "input,textarea,select,[contenteditable],[role=dialog],[role=menu]",
        )
      )
        return;
      const k = e.key.toLowerCase(),
        mod = e.ctrlKey || e.metaKey;
      if (mod && k === "z") {
        e.preventDefault();
        if (e.shiftKey) redo();
        else undo();
        return;
      }
      if (mod && k === "y") {
        e.preventDefault();
        redo();
        return;
      }
      if (mod || (e.altKey && !k.startsWith("arrow"))) return;
      if (k === "v") setTool("select");
      else if (k === "r") setTool("draw");
      else if (k === "d") setTool("door");
      else if (k === "escape") {
        setSel(null);
        setTool("select");
      } else if ((k === "delete" || k === "backspace") && sel) {
        e.preventDefault();
        if (sel.kind === "room") deleteRoom(sel.id);
        else if (sel.kind === "door") deleteDoor(sel.id);
        else removeAp(sel.id);
      } else if (k.startsWith("arrow") && sel) {
        e.preventDefault();
        nudge(k, e.shiftKey, e.altKey);
      }
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  });
}
