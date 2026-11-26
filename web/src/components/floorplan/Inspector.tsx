import type { RefObject } from "react";
import { Trash2 } from "lucide-react";
import { Button, Field, Select, TextInput } from "../ui";
import type { DoorKind, FloorDoor, FloorPlan as Plan, FloorRoom, WallMaterial } from "../../types";
import PictureControls from "./PictureControls";
import SizeInput from "./SizeInput";
import {
  DOOR_MAX_W,
  DOOR_MIN_W,
  doorChoices,
  effectiveWallMaterial,
  inRoom,
  latch,
  roomSideLen,
  sharedNeighbours,
  wallChoices,
  wallSideName,
  WALL_SIDES,
} from "./geometry";
import type { WallSide } from "./geometry";
import type { Sel } from "./useDragEdit";
import { areaText } from "./units";
import type { Unit } from "./units";

type Pic = Parameters<typeof PictureControls>[0];

// The panel beside the map while editing: the selected room, door, or access point, or the plan picture when nothing is selected.
export default function Inspector({
  card,
  plan,
  floorRooms,
  firstFloor = "",
  sel,
  unit,
  nameOf,
  patchRoom,
  onSetWall,
  deleteRoom,
  patchDoor,
  deleteDoor,
  removeAp,
  onTemplate,
  pic,
}: {
  card: RefObject<HTMLDivElement | null>;
  plan: Plan;
  floorRooms: FloorRoom[];
  firstFloor?: string;
  sel: Sel;
  unit: Unit;
  nameOf: (id: string) => string;
  patchRoom: (id: string, p: Partial<FloorRoom>) => void;
  onSetWall: (id: string, side: WallSide, value: WallMaterial) => void;
  deleteRoom: (id: string) => void;
  patchDoor: (id: string, p: Partial<FloorDoor>) => void;
  deleteDoor: (id: string) => void;
  removeAp: (id: string) => void;
  onTemplate: () => void;
  pic: Omit<Pic, "unit" | "plan" | "latch">;
}) {
  const room = sel?.kind === "room" ? plan.rooms.find((r) => r.id === sel.id) : undefined,
    door = sel?.kind === "door" ? (plan.doors ?? []).find((d) => d.id === sel.id) : undefined,
    doorRoom = door ? plan.rooms.find((r) => r.id === door.room) : undefined,
    ap = sel?.kind === "ap" ? plan.placements.find((a) => a.device_id === sel.id) : undefined;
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
            Area <b>{areaText(room.w, room.h, unit)}</b> · Arrow keys move the room, Alt+arrows
            resize it, Delete removes it.
          </p>
          <div className="fp-walls-editor">
            <b>Walls</b>
            <p className="fp-note">
              Wall type. Used only to estimate Wi-Fi reach. Estimates are a guide, not a
              measurement.
            </p>
            <div className="fp-wall-grid">
              {WALL_SIDES.map((side) => {
                const { material, differs, neighbours } = effectiveWallMaterial(
                  room,
                  side,
                  floorRooms,
                  firstFloor,
                );
                const sharedNames = neighbours.map((n) => n.room.name).join(", ");
                const label = sharedNames
                  ? `${wallSideName[side]}: shared with ${sharedNames}`
                  : wallSideName[side];
                return (
                  <Field
                    key={side}
                    label={label}
                    help={differs ? "Sides differ, fixed on next edit" : undefined}
                  >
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
              return nbs.length ? ` · shared with ${nbs.map((n) => n.room.name).join(", ")}` : "";
            })()}
          </p>
          <Field label="Type">
            <Select<DoorKind>
              value={door.kind}
              onChange={(kind) => patchDoor(door.id, { kind })}
              options={doorChoices}
              ariaLabel="Door type"
            />
          </Field>
          <Field label={"Width (" + unit + ")"}>
            <SizeInput
              unit={unit}
              label="Door width"
              minM={DOOR_MIN_W}
              maxM={Math.min(DOOR_MAX_W, roomSideLen(doorRoom, door.side))}
              value={door.width}
              onCommit={(width) => {
                const maxAt = Math.max(0, roomSideLen(doorRoom, door.side) - width);
                patchDoor(door.id, { width, at: Math.min(door.at, maxAt) });
              }}
            />
          </Field>
          <p className="fp-note">
            Drag along the wall to move, arrow keys nudge, Delete removes it.
          </p>
          <Button variant="ghost" onClick={() => deleteDoor(door.id)} icon={<Trash2 size={14} />}>
            Delete door
          </Button>
        </>
      ) : ap ? (
        <>
          <h3>Access point</h3>
          <p>
            <b>{nameOf(ap.device_id)}</b>
          </p>
          <p className="fp-note">
            {(() => {
              const r = plan.rooms.find((r) => inRoom(r, ap.x, ap.y, 0.01));
              return r ? "In " + r.name + ". " : "Not inside a room. ";
            })()}
            Drag it to a wall to move it.
          </p>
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
            {plan.rooms.length
              ? `${plan.rooms.length} room${plan.rooms.length === 1 ? "" : "s"}, ${areaText(
                  plan.rooms.reduce((a, r) => a + r.w * r.h, 0),
                  1,
                  unit,
                )} in all.`
              : "No rooms yet."}{" "}
            Pick Draw room and drag on the map, or click a room to change it.
          </p>
          <PictureControls {...{ unit, plan, latch, ...pic }} />
          <Button variant="secondary" onClick={onTemplate}>
            Start over with a template
          </Button>
        </>
      )}
    </div>
  );
}
