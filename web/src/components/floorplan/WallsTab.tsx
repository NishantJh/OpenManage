import { useState } from "react";
import { Button, Field, Select } from "../ui";
import type { FloorRoom, WallMaterial } from "../../types";
import {
  WALL_SIDES,
  planBulkWallChange,
  wallChoices,
  wallMaterial,
  wallScopeChoices,
  wallSideName,
} from "./geometry";
import type { WallScope } from "./geometry";

// Walls tab of the Map side panel (UX10d follow-up, M2): bulk floor defaults at top, then per-room side selects.
// Both write through the same floor-plan save path; there is no separate route.
export default function WallsTab({
  rooms,
  floorName,
  roomId,
  defaultWall,
  canEdit,
  onPick,
  patchRoom,
  onApplyAll,
  onDefaultWall,
  onAddRoom,
}: {
  rooms: FloorRoom[];
  floorName: string;
  roomId: string;
  defaultWall: WallMaterial;
  canEdit: boolean;
  onPick: (id: string) => void;
  patchRoom: (id: string, p: Partial<FloorRoom>) => void;
  onApplyAll: (scope: WallScope, material: WallMaterial) => void;
  onDefaultWall: (material: WallMaterial) => void;
  onAddRoom: () => void;
}) {
  const [bulkWall, setBulkWall] = useState<WallMaterial>("drywall");
  const [scope, setScope] = useState<WallScope>("outside");
  const preview = planBulkWallChange(rooms, scope, bulkWall);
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
              options={rooms.map((r) => ({ value: r.id, label: r.name }))}
              ariaLabel="Room to set wall types for"
            />
          </Field>
          <div className="fp-wall-grid">
            {WALL_SIDES.map((side) => {
              const material = wallMaterial(room, side);
              return (
                <Field key={side} label={wallSideName[side]}>
                  <span className="fp-wall-choice">
                    <span className={"fp-wall-swatch fp-wall-" + material} aria-hidden="true" />
                    <Select<WallMaterial>
                      value={material}
                      onChange={(value) =>
                        patchRoom(room.id, { walls: { ...room.walls, [side]: value } })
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
            Estimates are a guide, not a measurement. A shared wall uses the stronger of the two
            rooms.
          </p>
        </>
      )}
    </aside>
  );
}
