import { useState } from "react";
import { apiJSON } from "../../api";
import { Button, Callout, Modal, Select } from "../ui";
import type { CalibrationCapture, FloorRoom, WifiClient } from "../../types";
import CalibrateResult from "./CalibrateResult";
import type { Calibration } from "./useCalibration";

// Calibrate one room: pick the phone in your hand, stand in the room and press Capture three times from different spots.
// Each capture asks the access points what they hear from the phone right now and says what each answered.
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
  const tracked = clients.filter((c) => c.connected && !c.hidden);
  // Preselect the phone most recently heard by two or more access points.
  const best = [...tracked]
    .filter((c) => (c.signals?.length ?? 0) >= 2)
    .sort((a, b) => b.last_seen.localeCompare(a.last_seen))[0];
  const [client, setClient] = useState(best?.id ?? ""),
    [busy, setBusy] = useState(false),
    [err, setErr] = useState(""),
    [result, setResult] = useState<CalibrationCapture | null>(null);
  const picked = tracked.find((c) => c.id === client),
    n = cal.byId.get(room.id)?.samples ?? 0,
    weak = cal.byId.get(room.id)?.weak ?? 0,
    ready = Boolean(cal.byId.get(room.id)?.ready);
  async function capture() {
    if (!picked) return;
    setBusy(true);
    setErr("");
    setResult(null);
    try {
      const r = await apiJSON<CalibrationCapture>(
        "/api/wifi/calibration",
        "POST",
        { client, room_id: room.id },
        "Could not calibrate the room",
      );
      onChanged();
      await cal.load();
      setResult(r);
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
          onChange={(v) => {
            setClient(v);
            setResult(null);
          }}
          options={[
            { value: "", label: "Pick a phone…" },
            ...tracked.map((c) => ({
              value: c.id,
              label: c.label || c.name || c.mac_hint,
            })),
          ]}
        />
        {tracked.length === 0 ? (
          <Callout>
            No connected device is tracked right now. Turn on tracking and wait for the next poll.
          </Callout>
        ) : null}
        <p className="fp-cal-ask">
          <b>2.</b> Stand somewhere in {room.name}. Turn the phone's Wi-Fi off and on, wait 10
          seconds, then press Capture. Move and repeat.
        </p>
        <div className="fp-cal-capture">
          <Button
            variant="primary"
            busy={busy}
            disabled={!picked || saving}
            title={saving ? "Wait for the plan to save" : !picked ? "Pick a phone first" : ""}
            onClick={() => capture()}
          >
            {busy ? "Asking access points…" : "Capture"}
          </Button>
          <span className="fp-cal-dots" role="img" aria-label={Math.min(n, 3) + " of 3 captures"}>
            {[0, 1, 2].map((i) => (
              <i key={i} className={i < Math.min(n, 3) ? "on" : ""} />
            ))}
          </span>
        </div>
        {err && <Callout tone="error">{err}</Callout>}
        {result && <CalibrateResult result={result} />}
        {ready && (
          <Callout tone="ok" title={room.name + " is calibrated."}>
            {n} captures. More from other spots improve the match.
          </Callout>
        )}
        {weak > 0 && !ready && (
          <p className="fp-cal-ask">
            {weak} {weak === 1 ? "capture" : "captures"} from one access point only. These don't
            count towards the 3.
          </p>
        )}
        {n + weak > 0 && (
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
