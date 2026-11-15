import { useState } from "react";
import { apiJSON } from "../../api";
import { Button, Callout, Modal, Select } from "../ui";
import type { FloorRoom, WifiClient } from "../../types";
import type { Calibration } from "./useCalibration";

// Calibrate one room: pick the phone in your hand, stand in the room and press Capture three times from different spots.
// Each capture stores what the access points hear from the phone (needs two access points, usteer).
export default function CalibrateDialog({
  room,
  clients,
  cal,
  saving,
  onChanged,
  onReset,
  onClose,
}: {
  room: FloorRoom;
  clients: WifiClient[];
  cal: Calibration;
  saving: boolean;
  onChanged: () => void;
  onReset: () => void;
  onClose: () => void;
}) {
  const tracked = clients.filter((c) => c.connected && !c.hidden),
    heard = (c: WifiClient) => c.signals?.length ?? 0;
  // Preselect the phone most recently seen by two or more access points.
  const best = [...tracked]
    .filter((c) => heard(c) >= 2)
    .sort((a, b) => b.last_seen.localeCompare(a.last_seen))[0];
  const [client, setClient] = useState(best?.id ?? ""),
    [busy, setBusy] = useState(false),
    [err, setErr] = useState(""),
    [captured, setCaptured] = useState(false);
  const picked = tracked.find((c) => c.id === client),
    n = cal.byId.get(room.id)?.samples ?? 0,
    ready = Boolean(cal.byId.get(room.id)?.ready);
  const apText = (k: number) => k + " AP" + (k === 1 ? "" : "s"),
    ok = Boolean(picked && heard(picked) >= 2 && !busy && !saving);
  async function capture() {
    if (!picked) return;
    setBusy(true);
    setErr("");
    setCaptured(false);
    try {
      await apiJSON(
        "/api/wifi/calibration",
        "POST",
        { client, room_id: room.id },
        "Could not calibrate the room",
      );
      onChanged();
      await cal.load();
      setCaptured(true);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not calibrate the room");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title={"Calibrate " + room.name}
      subtitle="Helps place devices in the right room. Changes nothing on any router."
      onClose={onClose}
      action={
        <Button variant="secondary" onClick={onClose}>
          Close
        </Button>
      }
    >
      <div className="fp-cal-step">
        <Select
          label="1. Which phone are you holding?"
          value={client}
          onChange={setClient}
          options={[
            { value: "", label: "Pick a phone…" },
            ...tracked.map((c) => ({
              value: c.id,
              label: (c.label || c.name || c.mac_hint) + " · " + apText(heard(c)),
            })),
          ]}
        />
        {tracked.length === 0 ? (
          <Callout>
            No connected device is tracked right now. Turn on tracking and wait for the next poll.
          </Callout>
        ) : picked && heard(picked) < 2 ? (
          <Callout tone="warn">
            {(picked.label || picked.name || "This phone") +
              " is heard by " +
              apText(heard(picked)) +
              ". Calibration needs two; another access point must report it."}
          </Callout>
        ) : null}
        <p className="fp-cal-ask">
          <b>2.</b> Stand somewhere in {room.name}. Press Capture. Then move and repeat.
        </p>
        <div className="fp-cal-capture">
          <Button
            variant="primary"
            busy={busy}
            disabled={!ok}
            title={saving ? "Wait for the plan to save" : !picked ? "Pick a phone first" : ""}
            onClick={() => void capture()}
          >
            Capture
          </Button>
          <span className="fp-cal-dots" role="img" aria-label={Math.min(n, 3) + " of 3 captures"}>
            {[0, 1, 2].map((i) => (
              <i key={i} className={i < Math.min(n, 3) ? "on" : ""} />
            ))}
          </span>
          {captured && (
            <span className="fp-cal-ok" role="status">
              Captured ✓
            </span>
          )}
        </div>
        {err && <Callout tone="error">{err}</Callout>}
        {ready && (
          <Callout tone="ok" title={room.name + " is calibrated."}>
            {n} captures. More from other spots improve the match.
          </Callout>
        )}
        {n > 0 && (
          <div>
            <Button variant="ghost" onClick={onReset}>
              Reset calibration
            </Button>
          </div>
        )}
      </div>
    </Modal>
  );
}
