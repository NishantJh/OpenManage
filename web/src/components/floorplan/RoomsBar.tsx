import { Check } from "lucide-react";
import { Menu } from "../ui";
import type { FloorRoom } from "../../types";

// One menu per room under the map: calibrate it, or reset its calibration.
export default function RoomsBar({
  rooms,
  ready,
  calibrate,
  reset,
}: {
  rooms: FloorRoom[];
  ready: Set<string>;
  calibrate: (id: string) => void;
  reset: (id: string) => void;
}) {
  return (
    <div className="fp-rooms-bar" role="group" aria-label="Rooms">
      {rooms.map((r) => (
        <Menu
          key={r.id}
          className="fp-room-menu"
          ariaLabel={"Actions for " + r.name + " (room)"}
          label={
            <>
              {ready.has(r.id) && <Check size={13} aria-label="Calibrated" />}
              {r.name}
            </>
          }
          items={[
            { label: "Calibrate this room", onSelect: () => calibrate(r.id) },
            { label: "Reset calibration", onSelect: () => reset(r.id), disabled: !ready.has(r.id) },
          ]}
        />
      ))}
    </div>
  );
}
