import { useState } from "react";
import { Trash2, Wifi } from "lucide-react";
import { BrandBadge, Button, Chevron, Segmented, timeAgo } from "../ui";
import ApPollStatus from "../ApPollStatus";
import type {
  Device,
  FloorPlan as Plan,
  FloorRoom,
  ReachView,
  WifiClient,
  WifiClientEvent,
} from "../../types";
import DeviceRow from "./DeviceRow";
import { reachRadius } from "../coverage/reach";
import { lenText } from "./units";
import type { Unit } from "./units";

type Panel = "devices" | "roaming";
const panelFromURL = (): Panel =>
  new URLSearchParams(window.location.search).get("panel") === "roaming" ? "roaming" : "devices";

// The side panel beside the map: Devices (compact rows) and Roaming history. On a phone it becomes
// a bottom sheet above the page switcher, closed until the handle is tapped.
export default function DevicesPanel({
  clients,
  events,
  devices,
  plan,
  firstFloor = "",
  tracking,
  isAdmin,
  canEdit,
  nameOf,
  namedRoom,
  patchClient,
  clearClients,
  phone,
  calibrated,
  calibrateNext,
  reach,
  onOpenClient,
}: {
  clients: WifiClient[];
  events: WifiClientEvent[];
  devices: Device[];
  plan: Plan;
  firstFloor?: string;
  tracking: boolean;
  isAdmin: boolean;
  canEdit: boolean;
  nameOf: (id: string) => string;
  namedRoom: (c: WifiClient) => FloorRoom | undefined;
  patchClient: (
    c: WifiClient,
    change: { label?: string; hidden?: boolean; pinned_room_id?: string },
  ) => Promise<void>;
  clearClients: () => Promise<void>;
  phone: boolean;
  calibrated: { done: number; total: number };
  calibrateNext?: () => void;
  reach?: { view: ReachView; unit: Unit } | null;
  onOpenClient?: (c: WifiClient) => void;
}) {
  const [panel, setPanelState] = useState<Panel>(panelFromURL),
    [open, setOpen] = useState(false);
  const setPanel = (p: Panel) => {
    setPanelState(p);
    const u = new URL(window.location.href);
    if (p === "devices") u.searchParams.delete("panel");
    else u.searchParams.set("panel", p);
    window.history.replaceState(null, "", u.pathname + u.search);
  };
  const connectedCount = clients.filter((c) => c.connected).length;
  const eventText = (e: WifiClientEvent) =>
    e.kind === "roam"
      ? "roamed" +
        (e.from_device_id ? " from " + nameOf(e.from_device_id) : "") +
        " to " +
        (e.to_device_id ? nameOf(e.to_device_id) : "another AP")
      : e.kind === "connect"
        ? "joined " + (e.to_device_id ? nameOf(e.to_device_id) : "the network")
        : "left " + (e.from_device_id ? nameOf(e.from_device_id) : "the network");
  const body = (
    <>
      <Segmented
        label="Map side panel"
        value={panel}
        onChange={setPanel}
        options={[
          { value: "devices", label: `Devices (${clients.length})` },
          { value: "roaming", label: `Roaming (${events.length})` },
        ]}
      />
      <ApPollStatus devices={devices} tracking={tracking} />
      {reach && (
        <div className="fp-reach-side">
          <div className="fp-side-head">
            <small>Wi-Fi reach · {reach.view.band} GHz</small>
          </div>
          {reach.view.aps.length === 0 ? (
            <p className="muted">
              No placed access points have an active {reach.view.band} GHz radio.
            </p>
          ) : (
            <ul>
              {reach.view.aps.map((ap) => (
                <li key={ap.device_id}>
                  <b>{nameOf(ap.device_id)}</b>
                  <span>
                    {lenText(reachRadius(ap.rays.strong), reach.unit)} strong ·{" "}
                    {lenText(reachRadius(ap.rays.usable), reach.unit)} good ·{" "}
                    {lenText(reachRadius(ap.rays.weak), reach.unit)} weak
                  </span>
                  {ap.adjusted_by > 0 && (
                    <small>
                      Adjusted by {ap.adjusted_by} {ap.adjusted_by === 1 ? "reading" : "readings"}
                    </small>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
      {panel === "devices" ? (
        <>
          <div className="fp-side-head">
            <small>
              {clients.length === 0
                ? tracking
                  ? "Waiting for the first poll"
                  : "Tracking is off"
                : connectedCount + " connected · " + clients.length + " seen in 24 h"}
            </small>
            {isAdmin && clients.length > 0 && (
              <Button
                variant="ghost"
                size="sm"
                ariaLabel="Clear tracked devices"
                title="Clear device data"
                onClick={() => void clearClients()}
              >
                <Trash2 size={14} /> Clear tracked devices
              </Button>
            )}
          </div>
          {canEdit && calibrated.total > 0 && (
            <div className="fp-cal-sum">
              <small>
                {calibrated.done} of {calibrated.total} rooms calibrated
              </small>
              {calibrateNext && (
                <Button variant="link" onClick={calibrateNext}>
                  Calibrate next room
                </Button>
              )}
            </div>
          )}
          {clients.length === 0 && (
            <div className="fp-blank">
              <Wifi size={22} />
              <p>
                {tracking
                  ? "Connected devices will appear here after the next poll."
                  : "Turn on tracking to see which devices are connected to which access point, and where they roamed."}
              </p>
            </div>
          )}
          <ul className="fp-devices">
            {clients.map((c) => (
              <DeviceRow
                key={c.id}
                c={c}
                rooms={plan.rooms}
                firstFloor={firstFloor}
                canEdit={canEdit}
                apName={nameOf(c.device_id)}
                namedRoom={namedRoom(c)}
                patchClient={patchClient}
                onOpenClient={onOpenClient}
              />
            ))}
          </ul>
        </>
      ) : events.length > 0 ? (
        <ul className="fp-timeline">
          {events.map((e) => (
            <li key={e.id} className={e.kind}>
              <i />
              <div>
                <span>
                  <b>
                    {e.label || "Unknown device"} <BrandBadge vendor={e.vendor} size={14} />
                  </b>{" "}
                  {eventText(e)}
                </span>
                <small>
                  {timeAgo(e.at)}
                  {e.signal_dbm !== null ? " · " + e.signal_dbm + " dBm" : ""}
                </small>
              </div>
            </li>
          ))}
        </ul>
      ) : (
        <div className="fp-blank">
          <p>No roaming yet. Moves between access points appear here.</p>
        </div>
      )}
    </>
  );
  if (phone)
    return (
      <aside className={"fp-card fp-side fp-sheet" + (open ? " open" : "")}>
        <Button
          variant="ghost"
          className="fp-sheet-handle"
          ariaExpanded={open}
          onClick={() => setOpen(!open)}
        >
          <span>{clients.length === 1 ? "1 device" : clients.length + " devices"}</span>
          <Chevron up />
        </Button>
        <div id="fp-sheet-body" className="fp-sheet-body">
          {body}
        </div>
      </aside>
    );
  return <aside className="fp-card fp-side">{body}</aside>;
}
