import { Wifi } from "lucide-react";
import { Button } from "../ui";
import type { FloorRoom } from "../../types";
import { wallMaterial, wallSideName, WALL_SIDES } from "./geometry";
import { areaText } from "./units";
import type { Unit } from "./units";

// The card that slides in while the camera is zoomed to a room. It answers "what is in here?" and
// offers the two actions that belong to a room (calibration and wall types) without leaving the map.
export default function RoomDetail({
  room,
  unit,
  aps,
  devices,
  canEdit,
  onCalibrate,
  onEditWalls,
}: {
  room: FloorRoom;
  unit: Unit;
  aps: { id: string; name: string }[];
  devices: { id: string; name: string; connected: boolean }[];
  canEdit: boolean;
  onCalibrate: () => void;
  onEditWalls: () => void;
}) {
  return (
    <aside className="fp-card fp-side fp-room-detail">
      <div className="fp-room-detail-head">
        <div>
          <small>Room</small>
          <h3>{room.name}</h3>
          <span>{areaText(room.w, room.h, unit)}</span>
        </div>
      </div>
      <div className="fp-detail-block">
        <b>Access points</b>
        {aps.length ? (
          <ul className="fp-detail-list">
            {aps.map((a) => (
              <li key={a.id}>
                <Wifi size={14} />
                <span>{a.name}</span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="fp-detail-empty">No access point is placed in this room.</p>
        )}
      </div>
      <div className="fp-detail-block">
        <b>Devices now here</b>
        {devices.length ? (
          <ul className="fp-detail-list">
            {devices.map((d) => (
              <li key={d.id}>
                <i className={"fp-dot " + (d.connected ? "on" : "off")} />
                <span>{d.name}</span>
                <span className="sr-only">
                  {d.connected ? "Connected" : "Seen in the last 24 hours"}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="fp-detail-empty">No tracked device is in this room right now.</p>
        )}
      </div>
      <div className="fp-detail-block">
        <b>Wall types</b>
        <ul className="fp-wall-list">
          {WALL_SIDES.map((side) => {
            const material = wallMaterial(room, side);
            return (
              <li key={side}>
                <span>{wallSideName[side]}</span>
                <span className={"fp-wall-swatch fp-wall-" + material} aria-hidden="true" />
                <span className="fp-wall-name">{material}</span>
              </li>
            );
          })}
        </ul>
        <p className="fp-detail-empty">
          Used only to estimate Wi-Fi reach. Estimates are a guide, not a measurement.
        </p>
      </div>
      <div className="fp-detail-actions">
        {canEdit && (
          <>
            <Button variant="secondary" onClick={onCalibrate}>
              Calibrate this room
            </Button>
            <Button variant="ghost" onClick={onEditWalls}>
              Set wall types
            </Button>
          </>
        )}
      </div>
    </aside>
  );
}
