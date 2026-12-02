import { useState } from "react";
import { Button, Field, Select } from "../ui";
import type { FloorRoom, LossOverride, MapFloor, ReachFit, WallMaterial } from "../../types";
import WallsExpert from "./WallsExpert";
import {
  WALL_SIDES,
  effectiveWallMaterial,
  groupParts,
  planBulkWallChange,
  sideJoinState,
  wallChoices,
  wallScopeChoices,
  wallSideName,
} from "./geometry";
import type { WallScope, WallSide } from "./geometry";

// Walls tab of the Map side panel (UX10d follow-up, M2, M4): bulk floor defaults at top, then per-room side selects.
// Both write through the same floor-plan save path; there is no separate route.
export default function WallsTab({
  rooms,
  floorName,
  firstFloor = "",
  roomId,
  defaultWall,
  canEdit,
  onPick,
  patchRoom,
  onSetWall,
  onApplyAll,
  onDefaultWall,
  onAddRoom,
  expert = false,
  fit,
  overrides,
  onOverrides,
  floors = [],
  onSlab,
  placed,
  nameOf,
  onRead,
}: {
  rooms: FloorRoom[];
  floorName: string;
  firstFloor?: string;
  roomId: string;
  defaultWall: WallMaterial;
  canEdit: boolean;
  onPick: (id: string) => void;
  patchRoom: (id: string, p: Partial<FloorRoom>) => void;
  onSetWall?: (id: string, side: WallSide, value: WallMaterial) => void;
  onApplyAll: (scope: WallScope, material: WallMaterial) => void;
  onDefaultWall: (material: WallMaterial) => void;
  onAddRoom: () => void;
  expert?: boolean;
  fit?: ReachFit;
  overrides?: Record<string, LossOverride>;
  onOverrides?: (next: Record<string, LossOverride> | undefined) => void;
  floors?: MapFloor[];
  onSlab?: (id: string, slab: "concrete" | "wood") => void;
  placed?: number;
  nameOf?: (id: string) => string;
  onRead?: () => void;
}) {
  const [bulkWall, setBulkWall] = useState<WallMaterial>("drywall");
  const [scope, setScope] = useState<WallScope>("outside");
  const preview = planBulkWallChange(rooms, scope, bulkWall, firstFloor);
  const room = rooms.find((r) => r.id === roomId) ?? rooms[0];
  return (
    <aside className="fp-card fp-side fp-walls-tab" aria-label="Wall types">
      <div className="fp-side-head">
        <div>
          <h3>Walls</h3>
          <small>Used only to estimate Wi-Fi reach.</small>
        </div>
      </div>
      {canEdit && (
        <div className="fp-walls-bulk">
          <b>All walls</b>
          {rooms.length > 0 && (
            <>
              <div className="fp-wall-grid">
                <Field label="Set to">
                  <span className="fp-wall-choice">
                    <span className={"fp-wall-swatch fp-wall-" + bulkWall} aria-hidden="true" />
                    <Select<WallMaterial>
                      value={bulkWall}
                      onChange={setBulkWall}
                      options={wallChoices}
                      ariaLabel="Set walls to material"
                    />
                  </span>
                </Field>
                <Field label="Which walls">
                  <Select<WallScope>
                    value={scope}
                    onChange={setScope}
                    options={wallScopeChoices}
                    ariaLabel="Which walls to change"
                  />
                </Field>
              </div>
              <div className="fp-walls-bulk-foot">
                <Button
                  variant="secondary"
                  disabled={preview.walls === 0}
                  onClick={() => onApplyAll(scope, bulkWall)}
                >
                  Apply to this floor
                </Button>
                <small>
                  {preview.walls > 0
                    ? `Changes ${preview.walls} ${preview.walls === 1 ? "wall" : "walls"} in ${preview.rooms} ${preview.rooms === 1 ? "room" : "rooms"} on ${floorName}.`
                    : `Every matching wall on ${floorName} already uses that type.`}
                </small>
              </div>
            </>
          )}
          <Field label="New rooms start as" help="Applied to rooms you draw next.">
            <span className="fp-wall-choice">
              <span className={"fp-wall-swatch fp-wall-" + defaultWall} aria-hidden="true" />
              <Select<WallMaterial>
                value={defaultWall}
                onChange={onDefaultWall}
                options={wallChoices}
                ariaLabel="Default wall type for new rooms"
              />
            </span>
          </Field>
        </div>
      )}
      {!room ? (
        <div className="fp-detail-block">
          <p className="fp-detail-empty">Draw a room first, then set its wall types.</p>
          {canEdit && (
            <Button variant="secondary" onClick={onAddRoom}>
              Add room
            </Button>
          )}
        </div>
      ) : (
        <>
          <Field label="Room">
            <Select
              value={room.id}
              onChange={onPick}
              options={rooms.map((r) => {
                const parts = groupParts(rooms, r, firstFloor);
                const idx = parts.findIndex((p) => p.id === r.id);
                return {
                  value: r.id,
                  label: parts.length > 1 ? `${r.name} (part ${idx + 1})` : r.name,
                };
              })}
              ariaLabel="Room to set wall types for"
            />
          </Field>
          <div className="fp-wall-grid">
            {WALL_SIDES.map((side) => {
              const joinState = sideJoinState(room, side, rooms, firstFloor);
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
                rooms,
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
                  <span className="fp-wall-choice">
                    <span className={"fp-wall-swatch fp-wall-" + material} aria-hidden="true" />
                    <Select<WallMaterial>
                      value={material}
                      onChange={(value) =>
                        onSetWall
                          ? onSetWall(room.id, side, value)
                          : patchRoom(room.id, { walls: { ...room.walls, [side]: value } })
                      }
                      options={wallChoices}
                      disabled={!canEdit}
                      ariaLabel={room.name + " " + wallSideName[side] + " wall"}
                    />
                  </span>
                </Field>
              );
            })}
          </div>
          <p className="fp-note">
            Estimates are a guide, not a measurement. Shared walls stay in sync between rooms.
          </p>
        </>
      )}
      {expert && onOverrides && onSlab && (
        <WallsExpert
          fit={fit}
          overrides={overrides}
          onOverrides={onOverrides}
          floors={floors}
          onSlab={onSlab}
          canEdit={canEdit}
          placed={placed}
          nameOf={nameOf}
          onRead={onRead}
        />
      )}
    </aside>
  );
}
