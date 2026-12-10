import { useState } from "react";
import type { RefObject } from "react";
import { Combine, Split, Trash2 } from "lucide-react";
import { Button, Field, Segmented, Select, TextInput } from "../ui";
import type {
  DoorMaterial,
  FloorDoor,
  FloorPlan as Plan,
  FloorRoom,
  FreeWall,
  WallMaterial,
} from "../../types";
import PictureControls from "./PictureControls";
import SizeInput from "./SizeInput";
import {
  DOOR_MAX_W,
  DOOR_MIN_W,
  clampDoorToExposed,
  doorChoices,
  doorExposedBounds,
  doorMaterialOf,
  doorStateOf,
  wallBlocks,
  effectiveWallMaterial,
  groupParts,
  latch,
  placementRoom,
  roomGroups,
  sharedNeighbours,
  sideJoinState,
  touchingJoinCandidates,
  wallChoices,
  wallSideName,
  WALL_SIDES,
} from "./geometry";
import type { WallSide } from "./geometry";
import type { Sel, Tool } from "./useDragEdit";
import { areaText, lenText } from "./units";
import type { Unit } from "./units";

type Pic = Parameters<typeof PictureControls>[0];

// The panel beside the map while editing: the selected room, door, or access point, or the plan picture when nothing is selected.
export default function Inspector({
  card,
  plan,
  floorRooms,
  floorWalls = [],
  firstFloor = "",
  sel,
  tool,
  unit,
  nameOf,
  wifiAbsent,
  patchRoom,
  onSetWall,
  deleteRoom,
  joinTargetId = "",
  onJoinRooms,
  onSplitRoom,
  patchDoor,
  deleteDoor,
  patchWall,
  deleteWall,
  onSelectWall,
  removeAp,
  onSetApRoom,
  onTemplate,
  pic,
}: {
  card: RefObject<HTMLDivElement | null>;
  plan: Plan;
  floorRooms: FloorRoom[];
  floorWalls?: FreeWall[];
  firstFloor?: string;
  sel: Sel;
  tool: Tool;
  unit: Unit;
  nameOf: (id: string) => string;
  wifiAbsent?: (id: string) => boolean;
  patchRoom: (id: string, p: Partial<FloorRoom>) => void;
  onSetWall: (id: string, side: WallSide, value: WallMaterial) => void;
  deleteRoom: (id: string) => void;
  joinTargetId?: string;
  onJoinRooms?: (idA: string, idB: string) => void;
  onSplitRoom?: (id: string) => void;
  patchDoor: (id: string, p: Partial<FloorDoor>) => void;
  deleteDoor: (id: string) => void;
  patchWall: (id: string, p: Partial<FreeWall>) => void;
  deleteWall: (id: string) => void;
  onSelectWall?: (id: string) => void;
  removeAp: (id: string) => void;
  onSetApRoom?: (deviceId: string, roomId: string) => void;
  onTemplate: () => void;
  pic: Omit<Pic, "unit" | "plan" | "latch">;
}) {
  const [pickedJoin, setPickedJoin] = useState("");
  const room = sel?.kind === "room" ? plan.rooms.find((r) => r.id === sel.id) : undefined,
    door = sel?.kind === "door" ? (plan.doors ?? []).find((d) => d.id === sel.id) : undefined,
    wall = sel?.kind === "wall" ? (plan.walls ?? []).find((w) => w.id === sel.id) : undefined,
    doorRoom = door ? plan.rooms.find((r) => r.id === door.room) : undefined,
    ap = sel?.kind === "ap" ? plan.placements.find((a) => a.device_id === sel.id) : undefined;
  const members = room ? groupParts(floorRooms, room, firstFloor) : [];
  const totalArea = members.reduce((s, m) => s + m.w * m.h, 0);
  const candidates = room ? touchingJoinCandidates(room, floorRooms, firstFloor) : [];
  const joinChoice =
    candidates.find((c) => c.id === joinTargetId)?.id ??
    candidates.find((c) => c.id === pickedJoin)?.id ??
    candidates[0]?.id ??
    "";
  const logicalGroups = roomGroups(plan.rooms, firstFloor);
  return (
    <div ref={card} className="fp-card fp-inspector">
      {room ? (
        <>
          <h3>Room</h3>
          <TextInput
            label="Name"
            ariaLabel="Room name"
            dataRoom={room.id}
            maxLength={60}
            value={room.name}
            onChange={(v) => patchRoom(room.id, { name: v })}
          />
          <div className="fp-field-row">
            <Field label={"Width (" + unit + ")"}>
              <SizeInput
                unit={unit}
                label={room.name + " width"}
                value={room.w}
                onCommit={(w) => patchRoom(room.id, { w })}
              />
            </Field>
            <Field label={"Height (" + unit + ")"}>
              <SizeInput
                unit={unit}
                label={room.name + " height"}
                value={room.h}
                onCommit={(h) => patchRoom(room.id, { h })}
              />
            </Field>
          </div>
          <p className="fp-note">
            {members.length > 1 ? (
              <>
                Total area <b>{areaText(totalArea, 1, unit)}</b> ({members.length} joined parts) ·
                Part <b>{areaText(room.w, room.h, unit)}</b>
              </>
            ) : (
              <>
                Area <b>{areaText(room.w, room.h, unit)}</b>
              </>
            )}{" "}
            · Arrow keys move, Alt+arrows resize, Delete removes.
          </p>
          {(candidates.length > 0 || members.length > 1) && (
            <div className="fp-walls-editor">
              <b>Joined shape</b>
              <p className="fp-note">
                {candidates.length > 0
                  ? candidates.length === 1
                    ? `Touches ${candidates[0].name}. Join to open the wall between them.`
                    : "Pick a touching neighbour or Shift+click it on the map."
                  : "Part of one joined room. Split separates this part back out."}
              </p>
              {candidates.length > 1 && (
                <Field label="Join with">
                  <Select
                    value={joinChoice}
                    onChange={setPickedJoin}
                    options={candidates.map((c) => ({ value: c.id, label: c.name }))}
                    ariaLabel="Touching room to join"
                  />
                </Field>
              )}
              <div className="tools">
                {candidates.length > 0 && onJoinRooms && joinChoice && (
                  <Button
                    variant="secondary"
                    icon={<Combine size={14} />}
                    onClick={() => onJoinRooms(room.id, joinChoice)}
                  >
                    Join into one room
                  </Button>
                )}
                {members.length > 1 && onSplitRoom && (
                  <Button
                    variant="secondary"
                    icon={<Split size={14} />}
                    onClick={() => onSplitRoom(room.id)}
                  >
                    Split
                  </Button>
                )}
              </div>
            </div>
          )}
          <div className="fp-walls-editor">
            <b>Walls</b>
            <p className="fp-note">
              Wall type. Used only to estimate Wi-Fi reach. Estimates are a guide, not a
              measurement.
            </p>
            <div className="fp-wall-grid">
              {WALL_SIDES.map((side) => {
                const joinState = sideJoinState(room, side, floorRooms, firstFloor);
                if (joinState === "open") {
                  return (
                    <Field key={side} label={wallSideName[side]}>
                      <span className="fp-wall-choice">
                        <span className="fp-wall-swatch fp-wall-open" aria-hidden="true" />
                        <span className="fp-note">Open (joined)</span>
                      </span>
                    </Field>
                  );
                }
                const { material, differs, neighbours } = effectiveWallMaterial(
                  room,
                  side,
                  floorRooms,
                  firstFloor,
                );
                const sharedNames = Array.from(new Set(neighbours.map((n) => n.room.name))).join(
                  ", ",
                );
                const label = sharedNames
                  ? `${wallSideName[side]}: shared with ${sharedNames}`
                  : wallSideName[side];
                const help =
                  joinState === "partial"
                    ? differs
                      ? "Sides differ, fixed on next edit · applies outside the join"
                      : "Applies outside the join"
                    : differs
                      ? "Sides differ, fixed on next edit"
                      : undefined;
                return (
                  <Field key={side} label={label} help={help}>
                    <Select
                      value={material}
                      onChange={(value) => onSetWall(room.id, side, value)}
                      options={wallChoices}
                      ariaLabel={room.name + " " + wallSideName[side] + " wall"}
                    />
                  </Field>
                );
              })}
            </div>
          </div>
          <Button variant="ghost" onClick={() => deleteRoom(room.id)} icon={<Trash2 size={14} />}>
            Delete room
          </Button>
        </>
      ) : door && doorRoom ? (
        <>
          <h3>Door</h3>
          <p className="fp-note">
            {wallSideName[door.side]} wall of <b>{doorRoom.name}</b>
            {(() => {
              const nbs = sharedNeighbours(doorRoom, door.side, floorRooms, firstFloor);
              const names = Array.from(new Set(nbs.map((n) => n.room.name)));
              return names.length ? ` · shared with ${names.join(", ")}` : "";
            })()}
          </p>
          <Field label="What is it made of?">
            <Select<DoorMaterial>
              value={doorMaterialOf(door)}
              onChange={(material) =>
                patchDoor(door.id, { material, state: doorStateOf(door), kind: undefined })
              }
              options={doorChoices}
              ariaLabel="Door material"
            />
          </Field>
          {doorMaterialOf(door) !== "none" && (
            <Field label="Right now">
              <Segmented
                label="Door state"
                value={doorStateOf(door)}
                onChange={(v) =>
                  patchDoor(door.id, {
                    material: doorMaterialOf(door),
                    state: v as "open" | "closed",
                    kind: undefined,
                  })
                }
                options={[
                  { value: "open", label: "Open" },
                  { value: "closed", label: "Closed" },
                ]}
              />
            </Field>
          )}
          {(() => {
            const { lo, hi } = doorExposedBounds(
              doorRoom,
              door.side,
              door.at,
              door.width,
              floorRooms,
              firstFloor,
            );
            return (
              <Field label={"Width (" + unit + ")"}>
                <SizeInput
                  unit={unit}
                  label="Door width"
                  minM={DOOR_MIN_W}
                  maxM={Math.min(DOOR_MAX_W, Math.max(DOOR_MIN_W, hi - lo))}
                  value={door.width}
                  onCommit={(width) =>
                    patchDoor(
                      door.id,
                      clampDoorToExposed(
                        doorRoom,
                        door.side,
                        door.at,
                        width,
                        floorRooms,
                        firstFloor,
                      ),
                    )
                  }
                />
              </Field>
            );
          })()}
          <p className="fp-note">
            Drag along the wall to move, arrow keys nudge, Delete removes it.
          </p>
          <Button variant="ghost" onClick={() => deleteDoor(door.id)} icon={<Trash2 size={14} />}>
            Delete door
          </Button>
        </>
      ) : wall ? (
        <>
          <h3>Wall</h3>
          <p className="fp-note">A wall that is not a room edge, such as a partition.</p>
          <Field label="What is it made of?" help={wallBlocks[wall.material]}>
            <Select<WallMaterial>
              value={wall.material}
              onChange={(material) => patchWall(wall.id, { material })}
              options={wallChoices}
              ariaLabel="Wall material"
            />
          </Field>
          <p className="fp-note">Drag to move, arrow keys nudge, Delete removes it.</p>
          <Button variant="ghost" onClick={() => deleteWall(wall.id)} icon={<Trash2 size={14} />}>
            Delete wall
          </Button>
        </>
      ) : ap ? (
        <>
          <h3>{wifiAbsent?.(ap.device_id) ? "Router (no Wi-Fi)" : "Access point"}</h3>
          <p>
            <b>{nameOf(ap.device_id)}</b>
          </p>
          {wifiAbsent?.(ap.device_id) && (
            <p className="fp-note">Wired router — does not broadcast Wi-Fi.</p>
          )}
          {(() => {
            const floorGroups = roomGroups(floorRooms, firstFloor);
            const curRoom = placementRoom(ap, floorRooms, firstFloor);
            return onSetApRoom && floorGroups.length > 0 ? (
              <Field
                label="Room"
                help={
                  curRoom
                    ? `Placed inside ${curRoom.name}. Drag on the map to adjust its spot inside the room.`
                    : "Not assigned to a room. Pick a room so signal estimates know which side of the wall it is on."
                }
              >
                <Select
                  value={curRoom?.id ?? ""}
                  onChange={(roomId) => onSetApRoom(ap.device_id, roomId)}
                  options={[
                    { value: "", label: "Outside rooms (hallway / exterior)" },
                    ...floorGroups.map((g) => ({ value: g.id, label: g.name })),
                  ]}
                  ariaLabel="Room containing this access point"
                />
              </Field>
            ) : (
              <p className="fp-note">
                {curRoom ? "In " + curRoom.name + ". " : "Not inside a room. "}
                Drag it to a wall to move it.
              </p>
            );
          })()}
          <Button
            variant="ghost"
            ariaLabel={"Remove " + nameOf(ap.device_id) + " from the map"}
            onClick={() => removeAp(ap.device_id)}
            icon={<Trash2 size={14} />}
          >
            Remove from map
          </Button>
          <small className="muted">It stays in Devices.</small>
        </>
      ) : (
        <>
          <h3>Plan</h3>
          <p className="fp-note">
            {logicalGroups.length
              ? `${logicalGroups.length} room${logicalGroups.length === 1 ? "" : "s"}, ${areaText(
                  plan.rooms.reduce((a, r) => a + r.w * r.h, 0),
                  1,
                  unit,
                )} in all.`
              : "No rooms yet."}{" "}
            {tool === "draw"
              ? "Drag on the map to draw a room."
              : tool === "door"
                ? "Click a room wall to place a door."
                : tool === "wall"
                  ? "Drag on the map to draw a wall."
                  : "Pick Draw room and drag on the map, or click a room to change it."}
          </p>
          <PictureControls {...{ unit, plan, latch, ...pic }} />
          {floorWalls.length > 0 && (
            <div className="fp-walls-editor">
              <b>Drawn walls</b>
              <ul className="fp-wall-list">
                {floorWalls.map((w) => {
                  const matLabel =
                    wallChoices.find((c) => c.value === w.material)?.label ?? w.material;
                  const length = lenText(Math.hypot(w.x2 - w.x1, w.y2 - w.y1), unit);
                  return (
                    <li key={w.id} className="fp-wall-list-row">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => onSelectWall?.(w.id)}
                        ariaLabel={`Select ${matLabel} wall (${length})`}
                      >
                        <span
                          className={"fp-wall-swatch fp-wall-" + w.material}
                          aria-hidden="true"
                        />
                        <span>
                          {matLabel} · {length}
                        </span>
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        icon={<Trash2 size={14} />}
                        ariaLabel={`Delete ${matLabel} wall (${length})`}
                        onClick={() => deleteWall(w.id)}
                      >
                        Delete
                      </Button>
                    </li>
                  );
                })}
              </ul>
            </div>
          )}
          <Button variant="secondary" onClick={onTemplate}>
            Start over with a template
          </Button>
        </>
      )}
    </div>
  );
}
