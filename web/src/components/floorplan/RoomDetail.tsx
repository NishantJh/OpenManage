import { Router, Wifi } from "lucide-react";
import { Button, StatusPill } from "../ui";
import type { FloorRoom, RoomPresenceHint } from "../../types";
import { effectiveWallMaterial, sideJoinState, wallSideName, WALL_SIDES } from "./geometry";
import { areaText } from "./units";
import type { Unit } from "./units";

// The card that slides in while the camera is zoomed to a room. It answers "what is in here?" and
// offers the two actions that belong to a room (calibration and wall types) without leaving the map.
export default function RoomDetail({
  room,
  rooms,
  memberIds,
  totalArea,
  firstFloor = "",
  unit,
  aps,
  devices,
  presenceHint,
  canEdit,
  onCalibrate,
  onEditWalls,
}: {
  room: FloorRoom;
  rooms?: FloorRoom[];
  memberIds?: string[];
  totalArea?: number;
  firstFloor?: string;
  unit: Unit;
  aps: { id: string; name: string; wifiAbsent?: boolean }[];
  devices: { id: string; name: string; connected: boolean }[];
  presenceHint?: RoomPresenceHint;
  canEdit: boolean;
  onCalibrate: () => void;
  onEditWalls: () => void;
}) {
  const allRooms = rooms ?? [room];
  const parts =
    memberIds && memberIds.length > 1 ? allRooms.filter((r) => memberIds.includes(r.id)) : [room];
  const wallRows = parts.flatMap((part, pi) =>
    WALL_SIDES.filter((side) => sideJoinState(part, side, allRooms, firstFloor) !== "open").map(
      (side) => ({
        key: `${part.id}-${side}`,
        pi,
        side,
        ...effectiveWallMaterial(part, side, allRooms, firstFloor),
      }),
    ),
  );
  const sideCounts = wallRows.reduce<Record<string, number>>(
    (m, row) => ({ ...m, [row.side]: (m[row.side] ?? 0) + 1 }),
    {},
  );
  return (
    <aside className="fp-card fp-side fp-room-detail">
      <div className="fp-room-detail-head">
        <div>
          <small>Room</small>
          <h3>{room.name}</h3>
          <span>{areaText(totalArea ?? room.w * room.h, 1, unit)}</span>
        </div>
      </div>
      <div className="fp-detail-block">
        <b>Access points</b>
        {aps.length ? (
          <ul className="fp-detail-list">
            {aps.map((a) => (
              <li key={a.id}>
                {a.wifiAbsent ? <Router size={14} /> : <Wifi size={14} />}
                <span>
                  {a.name}
                  {a.wifiAbsent ? " (no Wi-Fi)" : ""}
                </span>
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
      {presenceHint && (
        <div className="fp-detail-block">
          <b>Zigbee presence hint</b>
          <div className="tools">
            <StatusPill tone={presenceHint.occupied ? "ok" : "mute"}>
              {presenceHint.occupied ? "Motion or occupancy detected" : "No motion detected"}
            </StatusPill>
          </div>
          {presenceHint.active_sensors && presenceHint.active_sensors.length > 0 && (
            <p className="fp-detail-empty">{presenceHint.active_sensors.join(", ")}</p>
          )}
          <p className="fp-detail-empty">
            From Home Assistant ({presenceHint.sensor_count} sensor
            {presenceHint.sensor_count === 1 ? "" : "s"}). Presence hint only; not used for Wi-Fi
            calibration.
          </p>
        </div>
      )}
      <div className="fp-detail-block">
        <b>Wall types</b>
        <ul className="fp-wall-list">
          {wallRows.map((row) => (
            <li key={row.key}>
              <span>
                {sideCounts[row.side] > 1
                  ? `${wallSideName[row.side]} (part ${row.pi + 1})`
                  : wallSideName[row.side]}
              </span>
              <span className={"fp-wall-swatch fp-wall-" + row.material} aria-hidden="true" />
              <span className="fp-wall-name">{row.material}</span>
            </li>
          ))}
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
