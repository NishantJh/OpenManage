import { bandChannel } from "../../bandChannel";
import type { ReactNode, RefObject } from "react";
import { useRef, useState } from "react";
import { timeAgo } from "../ui";
import type { FloorPlan as Plan, ImageCrop } from "../../types";
import type { CoverageRoom, CoverageView, ReachView } from "../../types";
import CoverageLayer from "../coverage/CoverageLayer";
import ReachLayer from "../coverage/ReachLayer";
import { groupReachBand, reachChipLayout, withOtherFloorAPs } from "../coverage/reach";
import { Check, Router, Wifi } from "lucide-react";
import {
  HANDLES,
  PAD,
  handlePos,
  clusterDots,
  confidenceOpacity,
  confidenceText,
  doorGeometry,
  doorIsOpen,
  doorLabel,
  doorMaterialOf,
  fitRoomName,
  freeWallSegments,
  placedAt,
  roomGroups,
  unionOutlinePath,
  wallLines,
  type ForeignRouterMapNode,
} from "./geometry";
import { areaText, lenText } from "./units";
import ScaleBar from "./ScaleBar";
import type { PanZoom } from "./usePanZoom";
import type { Unit } from "./units";
import type { Dot, DragKind, Guides, ImgView, WiredFocus } from "./geometry";
import type { Draft, Sel, Tool, WallDraft } from "./useDragEdit";
import { canDragPlanImage } from "./editorMode";
type StartFn = (e: React.PointerEvent, kind: DragKind, key: string, ox: number, oy: number) => void;

// A hover card placed at a point of the plan (fx, fy are fractions of the canvas).
function Tip({ fx, fy, children }: { fx: number; fy: number; children: ReactNode }) {
  return (
    <div
      className="fp-tip"
      role="status"
      style={{
        left: fx * 100 + "%",
        top: fy * 100 + "%",
        transform: `translate(${fx > 0.6 ? "calc(-100% - 14px)" : "14px"},${fy < 0.2 ? "-15%" : fy > 0.8 ? "-85%" : "-50%"})`,
      }}
    >
      {children}
    </div>
  );
}

const off = (fx: number, fy: number) => fx < 0 || fx > 1 || fy < 0 || fy > 1; // a hover card for a point scrolled out of view is hidden

// The floor plan drawing: picture, rooms, access points, device dots, scale bar and hover cards.
export default function PlanCanvas({
  svg,
  plan,
  img,
  adjust,
  cropping,
  draft,
  pz,
  px,
  P,
  scaleLen,
  unit,
  online,
  wifiAbsent,
  editing,
  tool,
  sel,
  select,
  guides,
  drawing,
  ed,
  hoverRoom,
  setHoverRoom,
  hover,
  setHover,
  focusId,
  dots,
  wiredDot,
  nameOf,
  renameRoom,
  calibrated,
  zoomRoom,
  zoom,
  onRoomPick,
  firstFloor = "",
  joinTargetId = "",
  onJoinPick,
  wallsOn = false,
  reach = null,
  readoutAt,
  coverage,
  foreignRouter = null,
  onToggleDoor,
  wallDraft = null,
  onOpenClient,
}: {
  svg: RefObject<SVGSVGElement | null>;
  plan: Plan;
  img: ImgView | null;
  adjust: boolean;
  cropping: boolean;
  draft: ImageCrop | null;
  pz: PanZoom;
  px: number;
  P: (n: number) => number;
  scaleLen: number;
  unit: Unit;
  online: (id: string) => boolean;
  wifiAbsent?: (id: string) => boolean;
  editing: boolean;
  tool: Tool;
  sel: Sel;
  select: (s: Sel) => void;
  guides: Guides;
  drawing: Draft | null;
  ed: {
    start: StartFn;
    down: (e: React.PointerEvent<SVGSVGElement>) => void;
    move: (e: React.PointerEvent) => void;
    up: () => void;
  };
  hoverRoom: string;
  setHoverRoom: (id: string) => void;
  hover: string;
  setHover: (id: string) => void;
  focusId: string;
  dots: Dot[];
  wiredDot: (WiredFocus & { x: number; y: number; room: string }) | undefined;
  nameOf: (id: string) => string;
  renameRoom: (id: string) => void;
  calibrated: Set<string>;
  zoomRoom: string;
  zoom: (id: string) => void;
  // While the Walls tab is open a room click selects that room instead of zooming to it.
  onRoomPick?: (id: string) => void;
  firstFloor?: string;
  joinTargetId?: string;
  onJoinPick?: (id: string) => void;
  wallsOn?: boolean;
  reach?: { view: ReachView; animate: boolean } | null;
  readoutAt?: (x: number, y: number) => string | null;
  coverage: {
    view: CoverageView;
    selected?: string;
    onPick: (room: CoverageRoom) => void;
    onZoom: (id: string) => void;
  } | null;
  foreignRouter?: ForeignRouterMapNode | null;
  // View mode: click a door to flip it open or closed (the range redraws).
  onToggleDoor?: (id: string) => void;
  wallDraft?: WallDraft | null;
  onOpenClient?: (c: Dot["c"]) => void;
}) {
  const downAt = useRef<{ x: number; y: number } | null>(null);
  const [read, setRead] = useState<{ fx: number; fy: number; text: string } | null>(null);
  // Plan coordinates under the pointer, for the reach readout (the SVG viewBox maps 1:1).
  const planPoint = (e: { clientX: number; clientY: number }) => {
    const el = svg.current;
    if (!el) return null;
    const r = el.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    return {
      x: pz.vx + ((e.clientX - r.left) / r.width) * pz.vw,
      y: pz.vy + ((e.clientY - r.top) / r.height) * pz.vh,
    };
  };
  const showReadout = (e: { clientX: number; clientY: number }) => {
    const at = readoutAt ? planPoint(e) : null,
      text = at ? readoutAt!(at.x, at.y) : null;
    if (!at || !text) {
      setRead(null);
      return;
    }
    const fx = (at.x - pz.vx) / pz.vw,
      fy = (at.y - pz.vy) / pz.vh;
    setRead(off(fx, fy) ? null : { fx, fy, text });
  };
  const roomClick = (id: string) => (e: { clientX: number; clientY: number }) => {
    if (editing) return;
    const d = downAt.current;
    if (d && Math.hypot(e.clientX - d.x, e.clientY - d.y) > 6) return;
    if (onRoomPick) onRoomPick(id);
    else if (!coverage) zoom(id);
  };
  const groups = roomGroups(plan.rooms, firstFloor);
  const zoomedGroup = zoomRoom
    ? groups.find((g) => g.parts.some((p) => p.id === zoomRoom))
    : undefined;
  const selGroup =
    sel?.kind === "room" ? groups.find((g) => g.parts.some((p) => p.id === sel.id)) : undefined;
  const hoverGroup = hoverRoom
    ? groups.find((g) => g.parts.some((p) => p.id === hoverRoom))
    : undefined;
  const onlinePlacements = plan.placements.filter(
    (a) => online(a.device_id) && !wifiAbsent?.(a.device_id),
  );
  const reachPlacements = reach
    ? withOtherFloorAPs(reach.view, onlinePlacements, (id) => online(id) && !wifiAbsent?.(id))
    : onlinePlacements;
  const reachBounds = {
    x: -PAD,
    y: -PAD,
    w:
      Math.max(...plan.rooms.map((r) => r.x + r.w), ...plan.placements.map((a) => a.x), 4) +
      PAD * 2,
    h:
      Math.max(...plan.rooms.map((r) => r.y + r.h), ...plan.placements.map((a) => a.y), 4) +
      PAD * 2,
  };
  const apItems = (() => {
    const labels: { x0: number; x1: number; y: number }[] = [];
    const obstacles: { x: number; y: number; w: number; h: number }[] = [];
    const list = plan.placements.map((a) => {
      const name = nameOf(a.device_id),
        w = P(name.length * 6.6 + 16),
        on = online(a.device_id),
        noWifi = Boolean(wifiAbsent?.(a.device_id));
      let ly = a.y + P(22);
      while (
        labels.some((l) => Math.abs(l.y - ly) < P(18) && a.x - w / 2 < l.x1 && a.x + w / 2 > l.x0)
      )
        ly += P(14);
      labels.push({ x0: a.x - w / 2, x1: a.x + w / 2, y: ly });
      obstacles.push(
        { x: a.x - P(14), y: a.y - P(14), w: P(28), h: P(28) },
        { x: a.x - w / 2, y: ly - P(9), w, h: P(18) },
      );
      return { a, name, w, ly, on, noWifi };
    });
    return { list, obstacles };
  })();
  return (
    <>
      <svg
        ref={svg}
        viewBox={`${pz.vx} ${pz.vy} ${pz.vw} ${pz.vh}`}
        className={
          "fp-svg" +
          (editing && (tool === "draw" || tool === "door" || tool === "wall") ? " drawing" : "") +
          (pz.k > 1 ? " zoomed" : "") +
          (!editing && pz.k === 1 ? " fp-touch-pan" : "") +
          (plan.image ? " has-image" : "") +
          (reach ? " has-reach" : "") +
          ((adjust || cropping) && img ? " adjusting" : "")
        }
        onPointerDown={(e) => {
          downAt.current = { x: e.clientX, y: e.clientY };
          pz.down(e);
          ed.down(e);
          if (
            editing &&
            tool === "select" &&
            !(e.target as Element).closest(
              ".fp-room,.fp-room-part,.fp-room-name,.fp-ap-g,.fp-handle,.fp-door-g,.fp-free-wall",
            )
          )
            select(null);
        }}
        onPointerMove={(e) => {
          const moved = pz.move(e);
          if (!moved) ed.move(e);
          if (reach && !editing && !moved) showReadout(e);
          else if (moved) setRead(null);
        }}
        onPointerLeave={(e) => {
          // A touch tap lifts the finger and fires pointerleave at once; keep its readout.
          if (e.pointerType !== "touch") setRead(null);
        }}
        onPointerUp={(e) => {
          pz.up(e);
          ed.up();
          // A tap (not a pan or a drag) leaves the readout on the plan for touch screens, where
          // there is no hover. Desktop hover already sets it.
          if (reach && !editing) {
            const d = downAt.current;
            if (!d || Math.hypot(e.clientX - d.x, e.clientY - d.y) <= 6) showReadout(e);
          }
        }}
        onPointerCancel={(e) => {
          pz.up(e);
          ed.up();
          // The browser took the gesture over (a scroll swipe): drop any readout it set.
          setRead(null);
        }}
        role="group"
        aria-label="Floor plan"
      >
        <defs>
          <pattern id="fp-grid" width="1" height="1" patternUnits="userSpaceOnUse">
            <path d="M1 0H0V1" fill="none" stroke="var(--line-soft)" strokeWidth="0.02" />
          </pattern>
          <radialGradient id="fp-glow-on">
            <stop offset="0" stopColor="var(--green-01)" stopOpacity=".6" />
            <stop offset=".5" stopColor="var(--green-01)" stopOpacity=".18" />
            <stop offset="1" stopColor="var(--green-01)" stopOpacity="0" />
          </radialGradient>
          <radialGradient id="fp-glow-off">
            <stop offset="0" stopColor="var(--red-04)" stopOpacity=".35" />
            <stop offset="1" stopColor="var(--red-04)" stopOpacity="0" />
          </radialGradient>
          <radialGradient id="fp-glow-focus">
            <stop offset="0" stopColor="var(--orange)" stopOpacity=".55" />
            <stop offset=".5" stopColor="var(--orange)" stopOpacity=".18" />
            <stop offset="1" stopColor="var(--orange)" stopOpacity="0" />
          </radialGradient>
        </defs>
        <rect x={pz.vx} y={pz.vy} width={pz.vw} height={pz.vh} fill="url(#fp-grid)" />
        {img && (
          <g>
            {cropping && draft ? (
              <>
                <image
                  href={"/api/floor-plan/image?v=" + (img.version ?? "")}
                  x={img.fullX}
                  y={img.fullY}
                  width={img.fullW}
                  height={img.fullH}
                  preserveAspectRatio="none"
                  opacity=".55"
                  pointerEvents="none"
                />
                <rect
                  x={img.fullX}
                  y={img.fullY}
                  width={img.fullW}
                  height={img.fullH}
                  className="fp-image-frame"
                  pointerEvents="none"
                />
                <svg
                  x={img.fullX + draft.x * img.fullW}
                  y={img.fullY + draft.y * img.fullH}
                  width={draft.w * img.fullW}
                  height={draft.h * img.fullH}
                  overflow="hidden"
                  pointerEvents="none"
                >
                  <image
                    href={"/api/floor-plan/image?v=" + (img.version ?? "")}
                    x={-draft.x * img.fullW}
                    y={-draft.y * img.fullH}
                    width={img.fullW}
                    height={img.fullH}
                    preserveAspectRatio="none"
                  />
                </svg>
                <rect
                  x={img.fullX + draft.x * img.fullW}
                  y={img.fullY + draft.y * img.fullH}
                  width={draft.w * img.fullW}
                  height={draft.h * img.fullH}
                  className="fp-crop-box"
                  pointerEvents="none"
                />
                <rect
                  x={img.fullX + draft.x * img.fullW - P(5)}
                  y={img.fullY + draft.y * img.fullH - P(5)}
                  width={P(10)}
                  height={P(10)}
                  rx={P(2)}
                  className="fp-handle show img"
                  onPointerDown={(e) => {
                    e.stopPropagation();
                    ed.start(e, "cropa", "crop", 0, 0);
                  }}
                >
                  <title>Drag to move the top-left edge of the crop</title>
                </rect>
                <rect
                  x={img.fullX + (draft.x + draft.w) * img.fullW - P(5)}
                  y={img.fullY + (draft.y + draft.h) * img.fullH - P(5)}
                  width={P(10)}
                  height={P(10)}
                  rx={P(2)}
                  className="fp-handle show img"
                  onPointerDown={(e) => {
                    e.stopPropagation();
                    ed.start(e, "cropb", "crop", 0, 0);
                  }}
                >
                  <title>Drag to move the bottom-right edge of the crop</title>
                </rect>
              </>
            ) : (
              <>
                <svg
                  x={img.x}
                  y={img.y}
                  width={img.width_m}
                  height={img.h}
                  overflow="hidden"
                  className="fp-plan-image"
                  onPointerDown={(e) => {
                    if (canDragPlanImage({ adjust, cropping, tool })) {
                      e.stopPropagation();
                      ed.start(e, "image", "img", img.x, img.y);
                    }
                  }}
                >
                  <image
                    href={"/api/floor-plan/image?v=" + (img.version ?? "")}
                    x={-img.cr.x * img.fullW}
                    y={-img.cr.y * img.fullH}
                    width={img.fullW}
                    height={img.fullH}
                    preserveAspectRatio="none"
                  />
                </svg>
                {editing && adjust && (
                  <>
                    <rect
                      x={img.x}
                      y={img.y}
                      width={img.width_m}
                      height={img.h}
                      className="fp-image-frame"
                      pointerEvents="none"
                    />
                    <rect
                      x={img.x + img.width_m - P(5)}
                      y={img.y + img.h - P(5)}
                      width={P(10)}
                      height={P(10)}
                      rx={P(2)}
                      className="fp-handle show img"
                      onPointerDown={(e) => {
                        e.stopPropagation();
                        ed.start(e, "imgsize", "img", 0, 0);
                      }}
                    >
                      <title>Drag to scale the image</title>
                    </rect>
                  </>
                )}
              </>
            )}
          </g>
        )}
        {(editing || wallsOn) && (
          <g className="fp-walls" pointerEvents="none">
            {(() => {
              const { own, shared } = wallLines(plan.rooms, plan.doors ?? [], firstFloor);
              return (
                <>
                  {own.map((w, i) => (
                    <line
                      key={"w" + i}
                      x1={w.x1}
                      y1={w.y1}
                      x2={w.x2}
                      y2={w.y2}
                      className={"fp-wall fp-wall-" + w.material}
                    />
                  ))}
                  {shared.map((w, i) => (
                    <line
                      key={"s" + i}
                      x1={w.x1}
                      y1={w.y1}
                      x2={w.x2}
                      y2={w.y2}
                      className={"fp-wall fp-wall-shared fp-wall-" + w.material}
                    />
                  ))}
                </>
              );
            })()}
          </g>
        )}
        {groups.map((g, gi) => {
          const r = g.primary,
            isMulti = g.parts.length > 1,
            clipId = "fp-room-" + gi,
            isGroupSel = selGroup?.key === g.key,
            isGroupZoom = zoomedGroup?.key === g.key,
            focusable = editing ? tool === "select" : !coverage,
            partPointerDown =
              (partId: string, px0: number, py0: number) => (e: React.PointerEvent) => {
                if (tool !== "select") return;
                if (
                  e.shiftKey &&
                  editing &&
                  sel?.kind === "room" &&
                  sel.id !== partId &&
                  onJoinPick
                ) {
                  e.stopPropagation();
                  onJoinPick(partId);
                  return;
                }
                ed.start(e, "room", partId, px0, py0);
              };
          return (
            <g
              key={g.key}
              className={"fp-room-g" + (zoomedGroup ? (isGroupZoom ? " zoom" : " dim") : "")}
              onPointerEnter={() => setHoverRoom(r.id)}
              onPointerLeave={() => setHoverRoom("")}
            >
              <clipPath id={clipId}>
                <rect x={r.x} y={r.y} width={r.w} height={r.h} rx={P(6)} />
              </clipPath>
              {isMulti ? (
                <>
                  <path
                    d={unionOutlinePath(g.parts)}
                    fillRule="evenodd"
                    className={
                      "fp-room" +
                      (editing ? " editing" : coverage ? "" : " click") +
                      (isGroupSel ? " sel" : "")
                    }
                    data-tint={reach ? undefined : gi % 6}
                    pointerEvents={editing ? "none" : "auto"}
                    onClick={roomClick(r.id)}
                    onDoubleClick={editing || onRoomPick ? undefined : () => zoom(r.id)}
                    data-room={editing ? undefined : r.id}
                    tabIndex={!editing && focusable ? 0 : undefined}
                    role={!editing && focusable ? "button" : undefined}
                    aria-label={
                      !editing && focusable
                        ? onRoomPick
                          ? g.name + ", room. Press Enter to set its wall types"
                          : g.name + ", room. Press Enter to zoom in"
                        : undefined
                    }
                    aria-pressed={!editing ? isGroupZoom : undefined}
                    onKeyDown={
                      !editing && focusable
                        ? (e) => {
                            if (e.key === "Enter" || e.key === " ") {
                              e.preventDefault();
                              if (onRoomPick) onRoomPick(r.id);
                              else zoom(r.id);
                            }
                          }
                        : undefined
                    }
                  >
                    <title>{g.name}</title>
                  </path>
                  {editing &&
                    g.parts.map((p) => {
                      const isPartSel = sel?.kind === "room" && sel.id === p.id;
                      return (
                        <rect
                          key={p.id}
                          x={p.x}
                          y={p.y}
                          width={p.w}
                          height={p.h}
                          rx={P(4)}
                          data-room={p.id}
                          className={
                            "fp-room-part" +
                            (tool === "select" ? " editing" : "") +
                            (isPartSel ? " sel" : "") +
                            (joinTargetId === p.id ? " join-sel" : "")
                          }
                          pointerEvents={tool === "select" ? "auto" : "none"}
                          tabIndex={tool === "select" ? 0 : undefined}
                          role={tool === "select" ? "button" : undefined}
                          aria-label={
                            tool === "select"
                              ? `${g.name}, joined part. Press Enter to select`
                              : undefined
                          }
                          aria-pressed={tool === "select" ? isPartSel : undefined}
                          onPointerDown={partPointerDown(p.id, p.x, p.y)}
                          onKeyDown={
                            tool === "select"
                              ? (e) => {
                                  if (e.key === "Enter" || e.key === " ") {
                                    e.preventDefault();
                                    select({ kind: "room", id: p.id });
                                  }
                                }
                              : undefined
                          }
                        >
                          <title>{g.name}</title>
                        </rect>
                      );
                    })}
                </>
              ) : (
                <rect
                  x={r.x}
                  y={r.y}
                  width={r.w}
                  height={r.h}
                  rx={P(6)}
                  className={
                    "fp-room" +
                    (editing ? " editing" : coverage ? "" : " click") +
                    (isGroupSel ? " sel" : "") +
                    (joinTargetId === r.id ? " join-sel" : "")
                  }
                  data-tint={reach ? undefined : gi % 6}
                  onPointerDown={partPointerDown(r.id, r.x, r.y)}
                  onClick={roomClick(r.id)}
                  onDoubleClick={editing || onRoomPick ? undefined : () => zoom(r.id)}
                  data-room={r.id}
                  tabIndex={focusable ? 0 : undefined}
                  role={focusable ? "button" : undefined}
                  aria-label={
                    focusable
                      ? editing
                        ? r.name + ", room. Press Enter to select"
                        : onRoomPick
                          ? r.name + ", room. Press Enter to set its wall types"
                          : r.name + ", room. Press Enter to zoom in"
                      : undefined
                  }
                  aria-pressed={editing ? isGroupSel : isGroupZoom}
                  onKeyDown={
                    focusable
                      ? (e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            if (editing) select({ kind: "room", id: r.id });
                            else if (onRoomPick) onRoomPick(r.id);
                            else zoom(r.id);
                          }
                        }
                      : undefined
                  }
                >
                  <title>{r.name}</title>
                </rect>
              )}
            </g>
          );
        })}
        {(plan.walls ?? []).length > 0 && (
          <g className="fp-free-walls">
            {(plan.walls ?? []).map((w) => {
              const isSel = sel?.kind === "wall" && sel.id === w.id;
              const pickable = editing && tool === "select";
              return (
                <g
                  key={w.id}
                  data-wall={w.id}
                  className={"fp-free-wall" + (isSel ? " sel" : "") + (pickable ? " editing" : "")}
                  tabIndex={pickable ? 0 : undefined}
                  role={pickable ? "button" : undefined}
                  aria-label={
                    pickable ? "Wall. Press Enter to select, Delete to remove" : undefined
                  }
                  onPointerDown={(e) => {
                    if (!pickable) return;
                    e.stopPropagation();
                    ed.start(e, "wall", w.id, (w.x1 + w.x2) / 2, (w.y1 + w.y2) / 2);
                  }}
                  onKeyDown={
                    pickable
                      ? (e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            select({ kind: "wall", id: w.id });
                          }
                        }
                      : undefined
                  }
                >
                  <title>{"Wall: " + w.material.replace("_", " ")}</title>
                  {freeWallSegments(w, plan.doors ?? [], plan.rooms).map((seg, i) => (
                    <line
                      key={i}
                      x1={seg.x1}
                      y1={seg.y1}
                      x2={seg.x2}
                      y2={seg.y2}
                      className={"fp-wall fp-wall-shared fp-wall-" + w.material}
                      pointerEvents="none"
                    />
                  ))}
                  <line
                    x1={w.x1}
                    y1={w.y1}
                    x2={w.x2}
                    y2={w.y2}
                    stroke="transparent"
                    strokeWidth={P(14)}
                    pointerEvents={pickable ? "stroke" : "none"}
                  />
                </g>
              );
            })}
          </g>
        )}
        {coverage && (
          <CoverageLayer
            rooms={plan.rooms}
            firstFloor={firstFloor}
            view={coverage.view}
            P={P}
            selected={coverage.selected}
            onPick={coverage.onPick}
            onZoom={coverage.onZoom}
          />
        )}
        {reach && (
          <ReachLayer
            view={reach.view}
            placements={reachPlacements}
            rooms={plan.rooms}
            firstFloor={firstFloor}
            P={P}
            animate={reach.animate}
            bounds={reachBounds}
          />
        )}
        {/* Room outlines above the reach heat, so walls and labels stay readable. */}
        <g pointerEvents="none">
          {groups.map((g) =>
            g.parts.length === 1 ? (
              <rect
                key={"outline-" + g.primary.id}
                x={g.primary.x}
                y={g.primary.y}
                width={g.primary.w}
                height={g.primary.h}
                rx={P(6)}
                className="fp-room-outline"
              />
            ) : (
              <path
                key={"outline-" + g.key}
                d={unionOutlinePath(g.parts)}
                fill="none"
                className="fp-room-outline"
              />
            ),
          )}
        </g>
        {(plan.doors ?? []).map((d) => {
          const g = doorGeometry(d, plan.rooms);
          if (!g) return null;
          const len = Math.hypot(g.x2 - g.x1, g.y2 - g.y1);
          const lx = g.x1 + g.nx * len;
          const ly = g.y1 + g.ny * len;
          const sweep = g.nx * (g.y2 - g.y1) - g.ny * (g.x2 - g.x1) > 0 ? 1 : 0;
          const tick = P(3);
          const isSel = sel?.kind === "door" && sel.id === d.id;
          const material = doorMaterialOf(d),
            open = doorIsOpen(d),
            canToggle = !editing && Boolean(onToggleDoor) && material !== "none";
          const focusable = (editing && tool === "select") || canToggle;
          const kindLabel = doorLabel(d);
          return (
            <g
              key={d.id}
              data-door={d.id}
              className={
                "fp-door-g fp-door-" +
                material +
                (editing ? " editing" : "") +
                (canToggle ? " toggle" : "") +
                (isSel ? " sel" : "")
              }
              tabIndex={focusable ? 0 : undefined}
              role={focusable ? "button" : undefined}
              aria-label={
                canToggle
                  ? `${kindLabel}. Press Enter to ${open ? "close" : "open"} it`
                  : focusable
                    ? `${kindLabel}. Press Enter to select, Delete to remove`
                    : undefined
              }
              aria-pressed={canToggle ? !open : focusable ? isSel : undefined}
              onClick={canToggle ? () => onToggleDoor?.(d.id) : undefined}
              onPointerDown={(e) => {
                if (canToggle) e.stopPropagation();
                if (!editing || tool !== "select") return;
                e.stopPropagation();
                ed.start(e, "door", d.id, g.cx, g.cy);
              }}
              onKeyDown={
                focusable
                  ? (e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        if (canToggle) onToggleDoor?.(d.id);
                        else select({ kind: "door", id: d.id });
                      }
                    }
                  : undefined
              }
            >
              <title>{kindLabel}</title>
              <line
                x1={g.x1}
                y1={g.y1}
                x2={g.x2}
                y2={g.y2}
                className="fp-door-gap"
                pointerEvents="none"
              />
              <line
                x1={g.x1 - g.nx * tick}
                y1={g.y1 - g.ny * tick}
                x2={g.x1 + g.nx * tick}
                y2={g.y1 + g.ny * tick}
                className="fp-door-jamb"
                pointerEvents="none"
              />
              <line
                x1={g.x2 - g.nx * tick}
                y1={g.y2 - g.ny * tick}
                x2={g.x2 + g.nx * tick}
                y2={g.y2 + g.ny * tick}
                className="fp-door-jamb"
                pointerEvents="none"
              />
              {material !== "none" && !open && (
                <line
                  x1={g.x1}
                  y1={g.y1}
                  x2={g.x2}
                  y2={g.y2}
                  className={"fp-door-shut fp-door-shut-" + material}
                  pointerEvents="none"
                />
              )}
              {material !== "none" && open && (
                <>
                  <path
                    d={`M${g.x1},${g.y1} L${lx},${ly} A${len},${len} 0 0 ${sweep} ${g.x2},${g.y2} Z`}
                    fill="transparent"
                  />
                  <line
                    x1={g.x1}
                    y1={g.y1}
                    x2={lx}
                    y2={ly}
                    className="fp-door-leaf"
                    pointerEvents="none"
                  />
                  <path
                    d={`M${lx},${ly} A${len},${len} 0 0 ${sweep} ${g.x2},${g.y2}`}
                    className="fp-door-arc"
                    pointerEvents="none"
                  />
                </>
              )}
              <line
                x1={g.x1}
                y1={g.y1}
                x2={g.x2}
                y2={g.y2}
                stroke="transparent"
                strokeWidth={P(16)}
                pointerEvents={editing || canToggle ? "stroke" : "none"}
              />
            </g>
          );
        })}
        {groups.map((g, gi) => {
          const r = g.primary,
            clipId = "fp-room-" + gi,
            wpx = r.w / px,
            hpx = r.h / px,
            showName = wpx >= 50 || (!editing && hoverGroup?.key === g.key),
            showArea = wpx >= 90 && hpx >= 44,
            { fontPx, lines } = fitRoomName(g.name, Math.max(18, wpx - 16)),
            cx = r.x + r.w / 2,
            half = ((lines.length - 1) * P(fontPx * 1.25)) / 2,
            y0 = r.y + P(14) + P(fontPx * 0.6),
            isZoom = zoomedGroup?.key === g.key,
            isSelLabel = selGroup?.key === g.key,
            isCal = g.parts.some((p) => calibrated.has(p.id)),
            chipW = Math.min(
              r.w,
              P(Math.max(1, ...lines.map((l) => l.length)) * fontPx * 0.62 + 14),
            ),
            chipH = P(fontPx * 1.45),
            topUsedPx = showName ? 14 + lines.length * fontPx * 1.25 + (showArea ? 18 : 4) : 8,
            band = reach ? groupReachBand(reach.view, reachPlacements, g.parts) : null,
            bandChip = band
              ? reachChipLayout(r, band.label, px, topUsedPx, apItems.obstacles)
              : null;
          return (
            <g
              key={"labels-" + g.key}
              className={"fp-room-labels" + (zoomedGroup ? (isZoom ? " zoom" : " dim") : "")}
              onPointerEnter={() => setHoverRoom(r.id)}
              onPointerLeave={() => setHoverRoom("")}
            >
              {showName && isSelLabel && (
                <rect
                  x={cx - chipW / 2}
                  y={y0 - P(fontPx * 1.1)}
                  width={chipW}
                  height={chipH}
                  rx={P(6)}
                  className="fp-room-name-chip"
                  pointerEvents="none"
                />
              )}
              {showName && (
                <text
                  x={cx}
                  y={y0}
                  textAnchor="middle"
                  className={
                    (editing ? "fp-room-name edit" : "fp-room-name" + (coverage ? "" : " click")) +
                    (isSelLabel ? " sel" : "")
                  }
                  style={{ fontSize: P(fontPx) }}
                  clipPath={"url(#" + clipId + ")"}
                  onClick={editing || coverage ? undefined : roomClick(r.id)}
                  onDoubleClick={() => editing && renameRoom(r.id)}
                >
                  {editing && <title>Double-click to rename</title>}
                  {!editing && <title>Show {g.name}</title>}
                  {lines.map((line, i) => (
                    <tspan key={i} x={cx} dy={i === 0 ? 0 : P(fontPx * 1.25)}>
                      {line}
                    </tspan>
                  ))}
                </text>
              )}
              {isCal && wpx >= 40 && (
                <g className="fp-cal-badge" pointerEvents="none">
                  <circle cx={r.x + r.w - P(12)} cy={r.y + P(12)} r={P(8)} />
                  <Check x={r.x + r.w - P(17)} y={r.y + P(7)} width={P(10)} height={P(10)} />
                  <title>Calibrated</title>
                </g>
              )}
              {showName && showArea && (
                <text
                  x={cx}
                  y={y0 + half + P(15)}
                  textAnchor="middle"
                  className="fp-room-size"
                  style={{ fontSize: P(11) }}
                  clipPath={"url(#" + clipId + ")"}
                >
                  {areaText(g.area, 1, unit)}
                </text>
              )}
              {band && bandChip && (
                <g className="fp-reach-chip-g" pointerEvents="none">
                  <rect
                    x={bandChip.cx - bandChip.w / 2}
                    y={bandChip.cy - bandChip.h / 2}
                    width={bandChip.w}
                    height={bandChip.h}
                    rx={P(10)}
                    className={`fp-reach-chip fp-reach-chip-${band.key}`}
                  />
                  <text
                    x={bandChip.cx}
                    y={bandChip.cy + P(4)}
                    textAnchor="middle"
                    fontSize={P(11)}
                    className={`fp-reach-chip-text fp-reach-chip-text-${band.key}`}
                  >
                    {band.label}
                  </text>
                </g>
              )}
            </g>
          );
        })}
        {apItems.list.map(({ a, name, w, ly, on, noWifi }) => (
          <g
            key={a.device_id}
            className={
              "fp-ap-g" +
              (editing ? " editing" : "") +
              (sel?.kind === "ap" && sel.id === a.device_id ? " sel" : "")
            }
            onPointerDown={(e) => tool === "select" && ed.start(e, "ap", a.device_id, a.x, a.y)}
          >
            {noWifi && <title>{`${name} (router, no Wi-Fi)`}</title>}
            <circle
              cx={a.x}
              cy={a.y}
              r={P(14)}
              className={(on ? "fp-ap online" : "fp-ap offline") + (noWifi ? " fp-ap-router" : "")}
            />
            {noWifi ? (
              <Router
                x={a.x - P(7)}
                y={a.y - P(7)}
                width={P(14)}
                height={P(14)}
                className={(on ? "fp-ap-icon" : "fp-ap-icon off") + " fp-ap-router"}
                pointerEvents="none"
              />
            ) : (
              <Wifi
                x={a.x - P(7)}
                y={a.y - P(7)}
                width={P(14)}
                height={P(14)}
                className={on ? "fp-ap-icon" : "fp-ap-icon off"}
                pointerEvents="none"
              />
            )}
            <rect
              x={a.x - w / 2}
              y={ly - P(9)}
              width={w}
              height={P(18)}
              rx={P(9)}
              className="fp-ap-pill"
              pointerEvents="none"
            />
            <text
              x={a.x}
              y={ly + P(4)}
              textAnchor="middle"
              className="fp-ap-name"
              style={{ fontSize: P(12) }}
              pointerEvents="none"
            >
              {name}
            </text>
          </g>
        ))}
        {foreignRouter && (
          <g className="fp-foreign-router" aria-label={foreignRouter.name} pointerEvents="none">
            <title>{foreignRouter.detail}</title>
            <circle
              cx={foreignRouter.x}
              cy={foreignRouter.y}
              r={P(14)}
              className="fp-router-unmanaged"
            />
            <Router
              x={foreignRouter.x - P(7)}
              y={foreignRouter.y - P(7)}
              width={P(14)}
              height={P(14)}
              className="fp-router-icon"
              pointerEvents="none"
            />
            <rect
              x={foreignRouter.x - P(foreignRouter.name.length * 6.5 + 18) / 2}
              y={foreignRouter.y + P(14)}
              width={P(foreignRouter.name.length * 6.5 + 18)}
              height={P(18)}
              rx={P(9)}
              className="fp-router-pill"
            />
            <text
              x={foreignRouter.x}
              y={foreignRouter.y + P(27)}
              textAnchor="middle"
              className="fp-router-name"
              fontSize={P(12)}
            >
              {foreignRouter.name}
            </text>
          </g>
        )}
        {(() => {
          const { singles, clusters } = clusterDots(dots, P(12), focusId);
          return (
            <>
              {singles.map(({ c, x, y }) => (
                <g
                  key={c.id}
                  opacity={confidenceOpacity[c.placement_confidence] ?? 1}
                  onPointerEnter={() => setHover(c.id)}
                  onPointerLeave={() => setHover("")}
                  onClick={
                    !editing && onOpenClient
                      ? (e) => {
                          if (
                            downAt.current &&
                            Math.hypot(e.clientX - downAt.current.x, e.clientY - downAt.current.y) >
                              5
                          ) {
                            return;
                          }
                          e.stopPropagation();
                          onOpenClient(c);
                        }
                      : undefined
                  }
                >
                  <circle
                    cx={x}
                    cy={y}
                    r={P(c.connected ? 11 : 7)}
                    fill={
                      c.id === focusId
                        ? "url(#fp-glow-focus)"
                        : c.connected
                          ? "url(#fp-glow-on)"
                          : "url(#fp-glow-off)"
                    }
                    pointerEvents="none"
                  />
                  <circle
                    cx={x}
                    cy={y}
                    r={P(5)}
                    data-client={c.id}
                    className={
                      (c.connected ? "fp-client on" : "fp-client off") +
                      (c.id === focusId ? " focus" : "")
                    }
                    pointerEvents="none"
                  />
                  <circle cx={x} cy={y} r={P(9)} fill="transparent" className="fp-hit" />
                </g>
              ))}
              {clusters.map((k) => (
                <g
                  key={"k" + k.dots[0].c.id}
                  onPointerEnter={() => setHover("cluster:" + k.dots[0].c.id)}
                  onPointerLeave={() => setHover("")}
                >
                  <circle cx={k.x} cy={k.y} r={P(11)} className="fp-cluster" />
                  <text
                    x={k.x}
                    y={k.y + P(4)}
                    textAnchor="middle"
                    className="fp-cluster-n"
                    fontSize={P(11)}
                    pointerEvents="none"
                  >
                    {k.dots.length}
                  </text>
                </g>
              ))}
            </>
          );
        })()}
        {wiredDot && (
          <g
            className="fp-wired-g"
            onPointerEnter={() => setHover(wiredDot.id)}
            onPointerLeave={() => setHover("")}
          >
            <circle
              cx={wiredDot.x}
              cy={wiredDot.y}
              r={P(9)}
              fill="url(#fp-glow-focus)"
              pointerEvents="none"
            />
            <rect
              x={wiredDot.x - P(2.4)}
              y={wiredDot.y - P(2.4)}
              width={P(4.8)}
              height={P(4.8)}
              rx={P(1)}
              className="fp-client wired focus"
              pointerEvents="none"
            />
            <circle
              cx={wiredDot.x}
              cy={wiredDot.y}
              r={P(9)}
              fill="transparent"
              className="fp-hit"
            />
          </g>
        )}
        {guides.x !== undefined && (
          <line
            className="fp-guide"
            x1={guides.x}
            x2={guides.x}
            y1={pz.vy}
            y2={pz.vy + pz.vh}
            pointerEvents="none"
          />
        )}
        {guides.y !== undefined && (
          <line
            className="fp-guide"
            y1={guides.y}
            y2={guides.y}
            x1={pz.vx}
            x2={pz.vx + pz.vw}
            pointerEvents="none"
          />
        )}
        {wallDraft && (
          <line
            x1={wallDraft.x1}
            y1={wallDraft.y1}
            x2={wallDraft.x2}
            y2={wallDraft.y2}
            className={"fp-wall-draft" + (wallDraft.ok ? "" : " bad")}
            pointerEvents="none"
          />
        )}
        {drawing && drawing.w > 0 && (
          <g pointerEvents="none">
            <rect
              x={drawing.x}
              y={drawing.y}
              width={drawing.w}
              height={drawing.h}
              rx={P(6)}
              className={"fp-draw" + (drawing.ok ? "" : " bad")}
            />
            <text
              x={drawing.x + drawing.w / 2}
              y={drawing.y + drawing.h / 2 + P(4)}
              textAnchor="middle"
              className="fp-draw-size"
              style={{ fontSize: P(12) }}
            >
              {lenText(drawing.w, unit)} × {lenText(drawing.h, unit)}
            </text>
          </g>
        )}
        {editing &&
          tool === "select" &&
          (() => {
            const r = sel?.kind === "room" ? plan.rooms.find((x) => x.id === sel.id) : undefined;
            return (
              r &&
              HANDLES.map((h) => {
                const c = handlePos(r, h);
                return (
                  <rect
                    key={h}
                    x={c.x - P(5)}
                    y={c.y - P(5)}
                    width={P(10)}
                    height={P(10)}
                    rx={P(2)}
                    className={"fp-handle show fp-h-" + h}
                    onPointerDown={(e) => ed.start(e, "rhandle", r.id + "|" + h, 0, 0)}
                  >
                    <title>Drag to resize (hold Shift to skip snapping)</title>
                  </rect>
                );
              })
            );
          })()}
        <ScaleBar x={pz.vx} y={pz.vy + pz.vh} P={P} len={scaleLen} unit={unit} />
        {read && (
          <Tip fx={read.fx} fy={read.fy}>
            <b>{read.text}</b>
          </Tip>
        )}
      </svg>
      {(() => {
        const d = dots.find((v) => v.c.id === hover);
        if (!d) return null;
        const c = d.c,
          fx = (d.x - pz.vx) / pz.vw,
          fy = (d.y - pz.vy) / pz.vh;
        if (off(fx, fy)) return null;
        return (
          <Tip fx={fx} fy={fy}>
            <b>{c.label || c.name || "Unknown device"}</b>
            <span>
              {nameOf(placedAt(c))}
              {c.band ? " · " + bandChannel(c) : ""}
              {d.room ? " · " + d.room : ""}
              {c.connected && c.signal_dbm !== null ? " · " + c.signal_dbm + " dBm" : ""}
            </span>
            <small>
              {c.mac ?? c.mac_hint} ·{" "}
              {c.connected ? "connected" : "last seen " + timeAgo(c.last_seen)} ·{" "}
              {confidenceText[c.placement_confidence] ?? ""}
            </small>
          </Tip>
        );
      })()}
      {hover.startsWith("cluster:") &&
        (() => {
          const k = clusterDots(dots, P(12), focusId).clusters.find(
            (x) => "cluster:" + x.dots[0].c.id === hover,
          );
          if (!k) return null;
          const fx = (k.x - pz.vx) / pz.vw,
            fy = (k.y - pz.vy) / pz.vh;
          if (off(fx, fy)) return null;
          return (
            <Tip fx={fx} fy={fy}>
              <b>{k.dots.length} devices here</b>
              <span>
                {k.dots
                  .slice(0, 8)
                  .map((d) => d.c.label || d.c.name || "Unknown device")
                  .join(", ")}
                {k.dots.length > 8 ? " …" : ""}
              </span>
            </Tip>
          );
        })()}
      {wiredDot &&
        hover === wiredDot.id &&
        (() => {
          const fx = (wiredDot.x - pz.vx) / pz.vw,
            fy = (wiredDot.y - pz.vy) / pz.vh;
          if (off(fx, fy)) return null;
          return (
            <Tip fx={fx} fy={fy}>
              <b>{wiredDot.name || wiredDot.macHint}</b>
              <span>
                Wired to {wiredDot.deviceName}
                {wiredDot.port ? " · " + wiredDot.port : ""}
                {wiredDot.room ? " · " + wiredDot.room : ""}
              </span>
              <small>{wiredDot.macHint} · room of the port, not a measured position</small>
            </Tip>
          );
        })()}
    </>
  );
}
