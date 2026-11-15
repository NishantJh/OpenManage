import { Wifi } from "lucide-react";
import { Button } from "../ui";
import type { FloorRoom } from "../../types";
import { areaText } from "./units";
import type { Unit } from "./units";

// The card that slides in while the camera is zoomed to a room. It answers "what is in here?" and
// offers the one action that belongs to a room (calibration) without leaving the map.
export default function RoomDetail({
  room,
  unit,
  aps,
  devices,
  canEdit,
  onCalibrate,
}: {
  room: FloorRoom;
  unit: Unit;
  aps: { id: string; name: string }[];
  devices: { id: string; name: string; connected: boolean }[];
  canEdit: boolean;
  onCalibrate: () => void;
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
      {canEdit && (
        <Button variant="secondary" onClick={onCalibrate}>
          Calibrate this room
        </Button>
      )}
    </aside>
  );
}
