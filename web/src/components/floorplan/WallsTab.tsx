import { Button, Field, Select } from "../ui";
import type { FloorRoom, WallMaterial } from "../../types";
import { wallChoices, wallMaterial, wallSideName, WALL_SIDES } from "./geometry";

// Walls tab of the Map side panel (UX10d follow-up): pick a room, then set the type of each side.
// It writes through the same room save path as the room editor; there is no separate route.
export default function WallsTab({
  rooms,
  roomId,
  canEdit,
  onPick,
  patchRoom,
  onAddRoom,
}: {
  rooms: FloorRoom[];
  roomId: string;
  canEdit: boolean;
  onPick: (id: string) => void;
  patchRoom: (id: string, p: Partial<FloorRoom>) => void;
  onAddRoom: () => void;
}) {
  const room = rooms.find((r) => r.id === roomId) ?? rooms[0];
  return (
    <aside className="fp-card fp-side fp-walls-tab" aria-label="Wall types">
      <div className="fp-side-head">
        <div>
          <h3>Walls</h3>
          <small>Used only to estimate Wi-Fi reach.</small>
        </div>
      </div>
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
