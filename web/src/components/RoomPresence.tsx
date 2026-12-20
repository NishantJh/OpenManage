import { BrandBadge, Button, Callout, Card, DataTable, Select, shortTime } from "./ui";
import { useEffect, useState } from "react";
import { Clock, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { RoomStays } from "../types";

const RANGES: [string, string, number][] = [
  ["24h", "Last 24 hours", 24],
  ["7d", "Last 7 days", 168],
  ["30d", "Last 30 days", 720],
];
const dur = (s: number) => {
  const m = Math.round(s / 60);
  if (m < 1) return s > 0 ? "under 1 min" : "0 min";
  if (m < 60) return m + " min";
  const h = Math.floor(m / 60);
  return h + " h" + (m % 60 ? " " + (m % 60) + " min" : "");
};
const at = (iso: string) => shortTime(iso);

// Time spent in each room, from the placement the floor plan already shows (the room of the
// access point that hears a device best, after the hold that stops flicker). Read-only; any
// signed-in role can see it. Devices appear by their label and masked address only.
export default function RoomPresence() {
  const [range, setRange] = useState("24h"),
    [data, setData] = useState<RoomStays | null>(null),
    [client, setClient] = useState(""),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(true);
  async function load() {
    setLoading(true);
    setError("");
    try {
      const hours = RANGES.find((r) => r[0] === range)?.[2] ?? 24,
        to = new Date(),
        from = new Date(to.getTime() - hours * 3600000);
      const q = new URLSearchParams({ from: from.toISOString(), to: to.toISOString() });
      if (client) q.set("client", client);
      setData(
        await apiJSON<RoomStays>(
          "/api/wifi/room-stays?" + q.toString(),
          "GET",
          undefined,
          "Could not load room history",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load room history");
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, [range, client]);
  const picked = data?.clients.find((c) => c.id === client);
  return (
    <Card
      className="room-presence"
      icon={<Clock size={16} />}
      tone="teal"
      title="Time in rooms"
      subtitle="How long each tracked device stayed in each room over the selected period, from its room calibration and the access points that heard it. Read-only."
      action={
        <div className="tools">
          <Select
            ariaLabel="Range"
            value={range}
            onChange={setRange}
            options={RANGES.map((r) => ({ value: r[0], label: r[1] }))}
          />
          <Button variant="secondary" onClick={() => void load()} disabled={loading}>
            <RefreshCw size={14} /> Refresh
          </Button>
        </div>
      }
    >
      <p className="muted">
        Times add up across devices, so a room can exceed the range. History is kept 30 days.
      </p>
      {error ? (
        <Callout tone="error">{error}</Callout>
      ) : data && data.rooms.length === 0 && !loading ? (
        <Callout tone="info" icon={<Clock size={14} />}>
          No room history in this range yet. Turn on device tracking and draw rooms with access
          points on the floor plan.
        </Callout>
      ) : null}
      {data && data.rooms.length > 0 && <h3 className="ui-subhead">By room</h3>}
      {data && data.rooms.length > 0 && (
        <DataTable<(typeof data.rooms)[number]>
          ariaLabel="Time spent per room"
          rowKey={(r) => r.room_id}
          rows={data.rooms}
          columns={[
            { key: "room", label: "Room", render: (r) => r.room_name },
            { key: "time", label: "Time (all devices)", render: (r) => dur(r.seconds) },
            { key: "visits", label: "Visits", render: (r) => r.entries },
            { key: "devices", label: "Devices", render: (r) => r.clients },
          ]}
        />
      )}
      {data && data.clients.length > 0 && <h3 className="ui-subhead">By device</h3>}
      {data && data.clients.length > 0 && (
        <DataTable<(typeof data.clients)[number]>
          ariaLabel="Time spent per device"
          rowKey={(c) => c.id}
          rows={data.clients}
          columns={[
            {
              key: "device",
              label: "Device",
              render: (c) => (
                <>
                  {c.label || "Unknown device"} <BrandBadge vendor={c.vendor} size={16} />{" "}
                  <small>{c.mac ?? c.mac_hint}</small>
                </>
              ),
            },
            {
              key: "rooms",
              label: "Rooms",
              render: (c) => c.rooms.map((r) => r.room_name + " " + dur(r.seconds)).join(", "),
            },
            { key: "time", label: "Time", render: (c) => dur(c.seconds) },
            { key: "visits", label: "Visits", render: (c) => c.entries },
            {
              key: "actions",
              label: "",
              render: (c) => (
                <Button
                  variant="secondary"
                  ariaPressed={client === c.id}
                  onClick={() => setClient(client === c.id ? "" : c.id)}
                >
                  {client === c.id ? "Hide timeline" : "Timeline"}
                </Button>
              ),
            },
          ]}
        />
      )}
      {client && data && (
        <div className="room-timeline">
          <b>Timeline{picked ? ": " + (picked.label || "Unknown device") : ""}</b>
          {data.timeline.length === 0 ? (
            <p>
              <small>No stays in this range.</small>
            </p>
          ) : (
            <ul aria-label="Room timeline">
              {data.timeline.map((s, i) => (
                <li key={i}>
                  {s.room_name}: {at(s.started_at)} to {s.ended_at ? at(s.ended_at) : "now"} (
                  {dur(s.seconds)})
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </Card>
  );
}
