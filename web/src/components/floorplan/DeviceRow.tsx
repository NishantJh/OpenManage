import { useState } from "react";
import { MoreHorizontal } from "lucide-react";
import { Button, Menu, Select, TextInput, timeAgo } from "../ui";
import type { FloorRoom, WifiClient } from "../../types";
import PlacementDetail from "./PlacementDetail";
import { bars } from "./geometry";

type Change = { label?: string; hidden?: boolean; pinned_room_id?: string };

// One tracked device: dot, name, where it is, signal and age. Rename, usual room and hide live in
// the row menu, so nothing is an open form until it is asked for.
export default function DeviceRow({
  c,
  rooms,
  canEdit,
  apName,
  namedRoom,
  patchClient,
}: {
  c: WifiClient;
  rooms: FloorRoom[];
  canEdit: boolean;
  apName: string;
  namedRoom: FloorRoom | undefined;
  patchClient: (c: WifiClient, change: Change) => Promise<void>;
}) {
  const [mode, setMode] = useState<"view" | "name" | "room">("view"),
    [draft, setDraft] = useState("");
  const shown = c.label || c.name || "Unknown device";
  const room = rooms.find((r) => r.id === (c.pinned_room_id || c.room_id)) ?? namedRoom;
  const commitName = () => {
    setMode("view");
    const t = draft.trim();
    if (t !== c.label) void patchClient(c, { label: t });
  };
  return (
    <li className={c.hidden ? "hidden" : ""}>
      <i
        className={"fp-dot " + (c.connected ? "on" : "off")}
        title={c.connected ? "Connected" : "Not connected"}
      />
      <div className="fp-device-main">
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
        ) : (
          <b>{shown}</b>
        )}
        <small>
          {c.connected ? apName : "Last on " + apName}
          {room ? " · " + room.name : ""} · {c.mac ?? c.mac_hint}
        </small>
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
              onSelect: () => void patchClient(c, { hidden: !c.hidden }),
            },
          ]}
        />
      )}
      {mode === "room" && (
        <div className="fp-pin">
          <Select
            size="sm"
            ariaLabel={"Room for " + shown}
            value={c.pinned_room_id || namedRoom?.id || ""}
            onChange={(v) => {
              setMode("view");
              void patchClient(c, { pinned_room_id: v });
            }}
            options={[
              { value: "", label: "no room" },
              ...rooms.map((r) => ({ value: r.id, label: r.name })),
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
