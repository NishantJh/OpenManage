import { useState } from "react";
import { MoreHorizontal } from "lucide-react";
import { BrandBadge, Button, ClientTypeIcon, Menu, Select, TextInput, timeAgo } from "../ui";
import type { FloorRoom, WifiClient } from "../../types";
import { bandChannel } from "../../bandChannel";
import PlacementDetail from "./PlacementDetail";
import { bars, canonicalRoom, roomGroups } from "./geometry";

type Change = { label?: string; hidden?: boolean; pinned_room_id?: string };

// One tracked device: dot, name, where it is, signal and age. Rename, usual room and hide live in
// the row menu, so nothing is an open form until it is asked for.
export default function DeviceRow({
  c,
  rooms,
  firstFloor = "",
  canEdit,
  apName,
  namedRoom,
  patchClient,
  onOpenClient,
}: {
  c: WifiClient;
  rooms: FloorRoom[];
  firstFloor?: string;
  canEdit: boolean;
  apName: string;
  namedRoom: FloorRoom | undefined;
  patchClient: (c: WifiClient, change: Change) => Promise<void>;
  onOpenClient?: (c: WifiClient) => void;
}) {
  const [mode, setMode] = useState<"view" | "name" | "room">("view"),
    [draft, setDraft] = useState("");
  const shown = c.label || c.name || "Unknown device";
  const logicalRooms = roomGroups(rooms, firstFloor).map((g) => g.primary);
  const rawRoomId = c.pinned_room_id || c.room_id || "";
  const room =
    (rawRoomId ? canonicalRoom(rawRoomId, rooms, firstFloor) : undefined) ??
    (namedRoom ? (canonicalRoom(namedRoom.id, rooms, firstFloor) ?? namedRoom) : undefined);
  const pinTargetId =
    (c.pinned_room_id ? canonicalRoom(c.pinned_room_id, rooms, firstFloor)?.id : undefined) ||
    (namedRoom
      ? (canonicalRoom(namedRoom.id, rooms, firstFloor)?.id ?? namedRoom.id)
      : undefined) ||
    "";
  const commitName = () => {
    setMode("view");
    const t = draft.trim();
    if (t !== c.label) void patchClient(c, { label: t });
  };
  const onAir = bandChannel(c);
  const sub = `${c.connected ? apName : "Last on " + apName}${onAir ? " · " + onAir : ""}${room ? " · " + room.name : ""} · ${c.mac ?? c.mac_hint}`;
  return (
    <li className={c.hidden ? "hidden" : ""}>
      <i
        className={"fp-dot " + (c.connected ? "on" : "off")}
        title={c.connected ? "Connected" : "Not connected"}
      />
      <div className="fp-device-main">
        <div className="fp-device-title">
          <ClientTypeIcon type={c.type} size={13} />
          {mode === "name" ? (
            <TextInput
              size="sm"
              autoFocus
              ariaLabel={"Name for " + c.mac_hint}
              maxLength={60}
              value={draft}
              placeholder={c.name || "Unknown device"}
              onChange={setDraft}
              onBlur={commitName}
              onKeyDown={(e) => {
                if (e.key === "Enter") commitName();
                if (e.key === "Escape") {
                  setDraft(c.label);
                  setMode("view");
                }
              }}
            />
          ) : onOpenClient ? (
            <Button
              variant="link"
              linkTone="inherit"
              className="ui-btn-link-nowrap"
              onClick={() => onOpenClient(c)}
            >
              {shown}
            </Button>
          ) : (
            <b>{shown}</b>
          )}
          <BrandBadge vendor={c.vendor} />
        </div>
        <small title={sub}>{sub}</small>
      </div>
      <div className="fp-device-meta">
        {c.connected && (
          <span
            className="fp-bars"
            title={c.signal_dbm !== null ? c.signal_dbm + " dBm" : "No signal reading"}
          >
            {[1, 2, 3, 4].map((n) => (
              <i
                key={n}
                className={n <= bars(c.signal_dbm) ? "on" : ""}
                style={{ height: 3 + n * 3 }}
              />
            ))}
          </span>
        )}
        <small>{c.connected ? "now" : timeAgo(c.last_seen)}</small>
      </div>
      {canEdit && (
        <Menu
          label=""
          icon={<MoreHorizontal size={14} />}
          ariaLabel={"Actions for " + shown}
          items={[
            {
              label: "Rename",
              onSelect: () => {
                setDraft(c.label);
                setMode("name");
              },
            },
            {
              label: "Move to room",
              onSelect: () => setMode("room"),
              disabled: rooms.length === 0,
            },
            {
              label: c.hidden ? "Show on map" : "Hide from map",
              onSelect: () => patchClient(c, { hidden: !c.hidden }),
            },
          ]}
        />
      )}
      {mode === "room" && (
        <div className="fp-pin">
          <Select
            size="sm"
            ariaLabel={"Room for " + shown}
            value={pinTargetId}
            onChange={(v) => {
              setMode("view");
              void patchClient(c, { pinned_room_id: v });
            }}
            options={[
              { value: "", label: "no room" },
              ...logicalRooms.map((r) => ({ value: r.id, label: r.name })),
            ]}
          />
          <Button size="sm" variant="ghost" onClick={() => setMode("view")}>
            Cancel
          </Button>
        </div>
      )}
      <PlacementDetail c={c} />
      {c.hidden && <small className="fp-room-src">Hidden from the map</small>}
      {c.room_source === "calibrated" && (
        <small className="fp-room-src">Room matched from calibration</small>
      )}
      {c.room_source === "home_assistant" && (
        <small className="fp-room-src">Room set in Home Assistant</small>
      )}
      {c.room_source === "pin" && (
        <small className="fp-room-src">Room set by you (Usually in)</small>
      )}
      {namedRoom && <small className="fp-room-src">Room guessed from its name</small>}
    </li>
  );
}
