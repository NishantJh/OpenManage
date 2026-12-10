import { useState } from "react";
import type { PointerEvent, RefObject } from "react";
import type { FloorPlan as Plan, FloorRoom, ImageCrop } from "../../types";
import {
  CROP_MIN,
  FREE_WALL_MIN,
  MAX,
  MAX_SIZE,
  MIN_SIZE,
  clamp,
  clampDoorsForRoom,
  doorAtFromPoint,
  edgeSnap,
  groupParts,
  isFree,
  isGroupConnected,
  isGroupFree,
  sanitizeGroupDoors,
  snapQ,
  snapToWall,
  wallsOf,
  wallsOutsideGroup,
} from "./geometry";
import type { Drag, DragKind, Guides, Handle, ImgView } from "./geometry";
import type { PanZoom } from "./usePanZoom";

export type Tool = "select" | "draw" | "door" | "wall";
export type Sel = { kind: "room" | "ap" | "door" | "wall"; id: string } | null;
export type WallDraft = { x1: number; y1: number; x2: number; y2: number; ok: boolean };
export type Draft = { x: number; y: number; w: number; h: number; ok: boolean };
type A = {
  svg: RefObject<SVGSVGElement | null>;
  pz: PanZoom;
  plan: Plan;
  firstFloor?: string;
  change: (p: Plan) => void;
  begin: () => void;
  end: () => void;
  editing: boolean;
  tool: Tool;
  drag: Drag | null;
  setDrag: (d: Drag | null) => void;
  fit: { x: number; y: number };
  select: (s: Sel) => void;
  img: ImgView | null;
  draft: ImageCrop | null;
  setDraft: (d: ImageCrop | null) => void;
  addRoom: (r: Omit<FloorRoom, "id" | "name">) => void;
  addDoor: (x: number, y: number) => void;
  addWall: (x1: number, y1: number, x2: number, y2: number) => void;
};

// Pointer logic of the map editor: move and resize rooms (snapping to other walls), drag access points and
// the picture, draw a new room. Nothing here talks to the server; `change` hands the new plan to usePlan.
export function useDragEdit({
  svg,
  pz,
  plan,
  firstFloor = "",
  change,
  begin,
  end,
  editing,
  tool,
  drag,
  setDrag,
  fit,
  select,
  img,
  draft,
  setDraft,
  addRoom,
  addDoor,
  addWall,
}: A) {
  const [guides, setGuides] = useState<Guides>({}),
    [draw, setDraw] = useState<Draft | null>(null),
    [wallDraft, setWallDraft] = useState<WallDraft | null>(null);
  function toPlan(e: { clientX: number; clientY: number }) {
    const r = svg.current!.getBoundingClientRect();
    return {
      x: ((e.clientX - r.left) / r.width) * pz.vw + pz.vx,
      y: ((e.clientY - r.top) / r.height) * pz.vh + pz.vy,
    };
  }
  function start(e: PointerEvent, kind: DragKind, key: string, ox: number, oy: number) {
    if (!editing || e.button === 1) return;
    const p = toPlan(e);
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
    if (kind === "room" || kind === "ap" || kind === "door" || kind === "wall")
      select({ kind, id: key.split("|")[0] });
    begin();
    setDrag({ kind, key, dx: p.x - ox, dy: p.y - oy, extent: fit });
  }
  // Pointer down on empty canvas: begin drawing a room in Draw tool, or place a door in Door tool.
  function down(e: PointerEvent<SVGSVGElement>) {
    if (!editing || e.button !== 0 || drag) return;
    const p = toPlan(e);
    if (tool === "door") {
      addDoor(p.x, p.y);
      return;
    }
    if (tool === "wall") {
      const x = clamp(snapQ(p.x), MAX),
        y = clamp(snapQ(p.y), MAX);
      e.currentTarget.setPointerCapture(e.pointerId);
      setDrag({ kind: "wall", key: "", dx: x, dy: y, extent: fit });
      setWallDraft({ x1: x, y1: y, x2: x, y2: y, ok: false });
      return;
    }
    if (tool !== "draw") return;
    const sx = Math.max(0, snapQ(p.x)),
      sy = Math.max(0, snapQ(p.y));
    e.currentTarget.setPointerCapture(e.pointerId);
    setDrag({ kind: "draw", key: "", dx: sx, dy: sy, extent: fit });
    setDraw({ x: sx, y: sy, w: 0, h: 0, ok: false });
  }
  function move(e: PointerEvent) {
    if (!drag) return;
    const p = toPlan(e),
      snap = (v: number) => (e.shiftKey ? v : snapQ(v));
    if (drag.kind === "image" && plan.image)
      change({
        ...plan,
        image: { ...plan.image, x: clamp(p.x - drag.dx, MAX), y: clamp(p.y - drag.dy, MAX) },
      });
    else if ((drag.kind === "cropa" || drag.kind === "cropb") && img && draft) {
      const fx = Math.min(1, Math.max(0, (p.x - img.fullX) / img.fullW)),
        fy = Math.min(1, Math.max(0, (p.y - img.fullY) / img.fullH));
      if (drag.kind === "cropa") {
        const nx = Math.min(fx, draft.x + draft.w - CROP_MIN),
          ny = Math.min(fy, draft.y + draft.h - CROP_MIN);
        setDraft({ x: nx, y: ny, w: draft.x + draft.w - nx, h: draft.y + draft.h - ny });
      } else
        setDraft({
          ...draft,
          w: Math.max(CROP_MIN, fx - draft.x),
          h: Math.max(CROP_MIN, fy - draft.y),
        });
    } else if (drag.kind === "imgsize" && plan.image)
      change({
        ...plan,
        image: { ...plan.image, width_m: Math.min(MAX_SIZE, Math.max(1, p.x - plan.image.x)) },
      });
    else if (drag.kind === "wall" && drag.key) {
      const w = (plan.walls ?? []).find((x) => x.id === drag.key);
      if (!w) return;
      const cx = (w.x1 + w.x2) / 2,
        cy = (w.y1 + w.y2) / 2;
      const ddx = snap(p.x - drag.dx) - cx,
        ddy = snap(p.y - drag.dy) - cy;
      const minX = Math.min(w.x1, w.x2),
        minY = Math.min(w.y1, w.y2),
        maxX = Math.max(w.x1, w.x2),
        maxY = Math.max(w.y1, w.y2);
      const sx = Math.min(Math.max(ddx, -minX), MAX - maxX),
        sy = Math.min(Math.max(ddy, -minY), MAX - maxY);
      change({
        ...plan,
        walls: (plan.walls ?? []).map((x) =>
          x.id === w.id ? { ...x, x1: x.x1 + sx, y1: x.y1 + sy, x2: x.x2 + sx, y2: x.y2 + sy } : x,
        ),
      });
    } else if (drag.kind === "wall") {
      // Hold Shift for a free angle; otherwise a line snaps to horizontal or vertical when close.
      let x2 = clamp(snap(p.x), MAX),
        y2 = clamp(snap(p.y), MAX);
      if (!e.shiftKey) {
        if (Math.abs(x2 - drag.dx) < 0.25) x2 = drag.dx;
        if (Math.abs(y2 - drag.dy) < 0.25) y2 = drag.dy;
      }
      setWallDraft({
        x1: drag.dx,
        y1: drag.dy,
        x2,
        y2,
        ok: Math.hypot(x2 - drag.dx, y2 - drag.dy) >= FREE_WALL_MIN,
      });
    } else if (drag.kind === "draw") {
      const w = wallsOf(plan.rooms, ""),
        sx = edgeSnap([snap(p.x)], w.xs),
        sy = edgeSnap([snap(p.y)], w.ys),
        ex = Math.max(0, snap(p.x) + (sx && !e.shiftKey ? sx.d : 0)),
        ey = Math.max(0, snap(p.y) + (sy && !e.shiftKey ? sy.d : 0));
      const r = {
        x: Math.min(drag.dx, ex),
        y: Math.min(drag.dy, ey),
        w: Math.abs(ex - drag.dx),
        h: Math.abs(ey - drag.dy),
      };
      setGuides({
        x: sx && !e.shiftKey ? sx.at : undefined,
        y: sy && !e.shiftKey ? sy.at : undefined,
      });
      setDraw({
        ...r,
        ok:
          r.w >= MIN_SIZE &&
          r.h >= MIN_SIZE &&
          r.w <= MAX_SIZE &&
          r.h <= MAX_SIZE &&
          r.x + r.w <= MAX &&
          r.y + r.h <= MAX &&
          isFree({ id: "", name: "", ...r }, plan.rooms),
      });
    } else if (drag.kind === "rhandle") {
      const [id, h] = drag.key.split("|") as [string, Handle],
        cur = plan.rooms.find((r) => r.id === id);
      if (!cur) return;
      const w = wallsOf(plan.rooms, id),
        nudge = (v: number, to: number[]) => {
          const s = e.shiftKey ? null : edgeSnap([v], to);
          return { v: v + (s?.d ?? 0), at: s?.at };
        };
      let x1 = cur.x,
        y1 = cur.y,
        x2 = cur.x + cur.w,
        y2 = cur.y + cur.h,
        gx: number | undefined,
        gy: number | undefined;
      if (h.includes("w")) {
        const s = nudge(snap(p.x), w.xs);
        x1 = Math.max(0, Math.min(s.v, x2 - MIN_SIZE));
        gx = s.at;
      } else if (h.includes("e")) {
        const s = nudge(snap(p.x), w.xs);
        x2 = Math.max(s.v, x1 + MIN_SIZE);
        gx = s.at;
      }
      if (h.includes("n")) {
        const s = nudge(snap(p.y), w.ys);
        y1 = Math.max(0, Math.min(s.v, y2 - MIN_SIZE));
        gy = s.at;
      } else if (h.includes("s")) {
        const s = nudge(snap(p.y), w.ys);
        y2 = Math.max(s.v, y1 + MIN_SIZE);
        gy = s.at;
      }
      const next = {
        ...cur,
        x: x1,
        y: y1,
        w: Math.min(MAX_SIZE, x2 - x1),
        h: Math.min(MAX_SIZE, y2 - y1),
      };
      setGuides({ x: gx, y: gy });
      const nextRooms = plan.rooms.map((r) => (r.id === id ? next : r));
      const groupOk =
        !cur.group || isGroupConnected(groupParts(nextRooms, next, firstFloor), firstFloor);
      if (isFree(next, plan.rooms) && next.x + next.w <= MAX && next.y + next.h <= MAX && groupOk) {
        const clampedDoors = plan.doors?.length ? clampDoorsForRoom(plan.doors, next) : undefined;
        const doors = sanitizeGroupDoors(clampedDoors, nextRooms, firstFloor);
        change({
          ...plan,
          rooms: nextRooms,
          doors,
        });
      }
    } else if (drag.kind === "room") {
      const cur = plan.rooms.find((r) => r.id === drag.key);
      if (!cur) return;
      const members = groupParts(plan.rooms, cur, firstFloor);
      const memberIds = new Set(members.map((m) => m.id));
      const minX = Math.min(...members.map((m) => m.x));
      const minY = Math.min(...members.map((m) => m.y));
      const maxX = Math.max(...members.map((m) => m.x + m.w));
      const maxY = Math.max(...members.map((m) => m.y + m.h));
      let ddx = Math.min(Math.max(snap(p.x - drag.dx) - cur.x, -minX), MAX - maxX),
        ddy = Math.min(Math.max(snap(p.y - drag.dy) - cur.y, -minY), MAX - maxY),
        gx: number | undefined,
        gy: number | undefined;
      if (!e.shiftKey) {
        const w = wallsOutsideGroup(plan.rooms, memberIds),
          sx = edgeSnap([cur.x + ddx, cur.x + cur.w + ddx], w.xs),
          sy = edgeSnap([cur.y + ddy, cur.y + cur.h + ddy], w.ys);
        if (sx) {
          const snapped = ddx + sx.d;
          if (snapped >= -minX && snapped <= MAX - maxX) {
            ddx = snapped;
            gx = sx.at;
          }
        }
        if (sy) {
          const snapped = ddy + sy.d;
          if (snapped >= -minY && snapped <= MAX - maxY) {
            ddy = snapped;
            gy = sy.at;
          }
        }
      }
      // Try the full move first, then each axis alone so a room or joined group slides cleanly.
      const ok = [
        { dx: ddx, dy: ddy },
        { dx: ddx, dy: 0 },
        { dx: 0, dy: ddy },
      ].find((t) =>
        isGroupFree(
          members.map((m) => ({ ...m, x: m.x + t.dx, y: m.y + t.dy })),
          plan.rooms,
          firstFloor,
        ),
      );
      setGuides({ x: gx, y: gy });
      if (ok) {
        change({
          ...plan,
          rooms: plan.rooms.map((r) =>
            memberIds.has(r.id) ? { ...r, x: r.x + ok.dx, y: r.y + ok.dy } : r,
          ),
        });
      }
    } else if (drag.kind === "ap") {
      const curAp = plan.placements.find((a) => a.device_id === drag.key);
      const apFloor = curAp?.floor || firstFloor;
      const sameFloorRooms = plan.rooms.filter((r) => (r.floor || firstFloor) === apFloor);
      const pos = snapToWall(
        sameFloorRooms,
        clamp(snap(p.x - drag.dx), MAX),
        clamp(snap(p.y - drag.dy), MAX),
      );
      change({
        ...plan,
        placements: plan.placements.map((a) => (a.device_id === drag.key ? { ...a, ...pos } : a)),
      });
    } else if (drag.kind === "door") {
      const door = (plan.doors ?? []).find((d) => d.id === drag.key);
      const room = door ? plan.rooms.find((r) => r.id === door.room) : undefined;
      if (!door || !room) return;
      const at = doorAtFromPoint(
        room,
        door.side,
        p.x - drag.dx,
        p.y - drag.dy,
        door.width,
        !e.shiftKey,
        plan.rooms,
        firstFloor,
      );
      change({
        ...plan,
        doors: (plan.doors ?? []).map((d) => (d.id === door.id ? { ...d, at } : d)),
      });
    }
  }
  function up() {
    if (drag?.kind === "wall" && !drag.key && wallDraft?.ok)
      addWall(wallDraft.x1, wallDraft.y1, wallDraft.x2, wallDraft.y2);
    if (drag?.kind === "draw" && draw?.ok) addRoom({ x: draw.x, y: draw.y, w: draw.w, h: draw.h });
    end();
    setDrag(null);
    setDraw(null);
    setWallDraft(null);
    setGuides({});
  }
  return { start, down, move, up, guides, draw, wallDraft };
}
