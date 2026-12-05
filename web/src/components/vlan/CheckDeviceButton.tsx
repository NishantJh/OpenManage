import { useState } from "react";
import { apiJSON } from "../../api";
import { Button } from "../ui";

// For a plan finding that says OpenManage could not match an access point to a port: reaching
// the device once makes the router see its address, which is the "ping" the finding asks for.
// Then the plan is built again.
export function needsReach(code: string, deviceId: string | undefined) {
  return code === "ap_path_unknown" && Boolean(deviceId);
}

export default function CheckDeviceButton({
  deviceId,
  deviceName,
  onDone,
}: {
  deviceId: string;
  deviceName?: string;
  onDone: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function run() {
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + deviceId + "/health-check",
        "POST",
        undefined,
        "Could not reach the device",
      );
      onDone();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not reach the device");
    } finally {
      setBusy(false);
    }
  }
  return (
    <span className="check-device">
      <Button size="sm" variant="secondary" busy={busy} onClick={() => void run()}>
        {deviceName ? "Reach " + deviceName + " and plan again" : "Reach it and plan again"}
      </Button>
      {error && <small className="field-help"> {error}</small>}
    </span>
  );
}
