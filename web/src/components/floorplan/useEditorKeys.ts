import { useEffect } from "react";
import type { FloorPlan as Plan } from "../../types";
import {
  MAX,
  MAX_SIZE,
  MIN_SIZE,
  clamp,
  clampDoorToExposed,
  clampDoorsForRoom,
  groupParts,
  isFree,
  isGroupConnected,
  isGroupFree,
  sanitizeGroupDoors,
} from "./geometry";
import type { Sel, Tool } from "./useDragEdit";

// Keys while editing: V select, R draw, D door, Ctrl+Z / Ctrl+Shift+Z undo and redo, Delete, arrows (Shift: 1 m, Alt: resize).
export function useEditorKeys({
  editing,
  sel,
  plan,
  firstFloor = "",
  change,
  undo,
  redo,
  setTool,
  setSel,
  deleteRoom,
  removeAp,
  deleteDoor,
  deleteWall,
}: {
  editing: boolean;
  sel: Sel;
  plan: Plan;
  firstFloor?: string;
  change: (p: Plan) => void;
  undo: () => void;
  redo: () => void;
  setTool: (t: Tool) => void;
  setSel: (s: Sel) => void;
  deleteRoom: (id: string) => void;
  removeAp: (id: string) => void;
  deleteDoor: (id: string) => void;
  deleteWall: (id: string) => void;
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
    if (sel.kind === "wall") {
      const m = (v: number) => clamp(v, MAX);
      change({
        ...plan,
        walls: (plan.walls ?? []).map((w) =>
          w.id === sel.id
            ? { ...w, x1: m(w.x1 + dx), y1: m(w.y1 + dy), x2: m(w.x2 + dx), y2: m(w.y2 + dy) }
            : w,
        ),
      });
      return;
    }
    if (sel.kind === "door") {
      const door = (plan.doors ?? []).find((d) => d.id === sel.id);
      const room = door ? plan.rooms.find((r) => r.id === door.room) : undefined;
      if (!door || !room) return;
      const delta = door.side === "n" || door.side === "s" ? dx : dy;
      if (delta === 0) return;
      const { at } = clampDoorToExposed(
        room,
        door.side,
        door.at + delta,
        door.width,
        plan.rooms,
        firstFloor,
      );
      change({
        ...plan,
        doors: (plan.doors ?? []).map((d) => (d.id === door.id ? { ...d, at } : d)),
      });
      return;
    }
    const cur = plan.rooms.find((r) => r.id === sel.id);
    if (!cur) return;
    if (resize) {
      const next = {
        ...cur,
        w: Math.min(MAX_SIZE, Math.max(MIN_SIZE, cur.w + dx)),
        h: Math.min(MAX_SIZE, Math.max(MIN_SIZE, cur.h + dy)),
      };
      const nextRooms = plan.rooms.map((r) => (r.id === cur.id ? next : r));
      const groupOk =
        !cur.group || isGroupConnected(groupParts(nextRooms, next, firstFloor), firstFloor);
      if (isFree(next, plan.rooms) && next.x + next.w <= MAX && next.y + next.h <= MAX && groupOk) {
        const clamped = plan.doors?.length ? clampDoorsForRoom(plan.doors, next) : undefined;
        change({
          ...plan,
          rooms: nextRooms,
          doors: sanitizeGroupDoors(clamped, nextRooms, firstFloor),
        });
      }
      return;
    }
    const members = groupParts(plan.rooms, cur, firstFloor);
    const memberIds = new Set(members.map((m) => m.id));
    const moved = members.map((m) => ({ ...m, x: m.x + dx, y: m.y + dy }));
    if (isGroupFree(moved, plan.rooms, firstFloor)) {
      change({
        ...plan,
        rooms: plan.rooms.map((r) =>
          memberIds.has(r.id) ? { ...r, x: r.x + dx, y: r.y + dy } : r,
        ),
      });
    }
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
      else if (k === "w") setTool("wall");
      else if (k === "escape") {
        setSel(null);
        setTool("select");
      } else if ((k === "delete" || k === "backspace") && sel) {
        e.preventDefault();
        if (sel.kind === "room") deleteRoom(sel.id);
        else if (sel.kind === "door") deleteDoor(sel.id);
        else if (sel.kind === "wall") deleteWall(sel.id);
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
