import { useState } from "react";
import { apiJSON } from "../api";
import type { Device, RoamingReport } from "../types";
import { Button, Callout } from "./ui";

// One notice for every access point without a snapshot, with the action to fix it.
// It replaces the duplicate notices that used to sit inside Roaming and Best practice.
export default function WifiSnapshotNotice({
  report,
  devices,
  onCaptured,
  compact = false,
  onOpenNetworks,
}: {
  report: RoamingReport | null;
  devices: Device[];
  onCaptured: () => void;
  compact?: boolean;
  onOpenNetworks?: () => void;
}) {
  const [busy, setBusy] = useState(""),
    [error, setError] = useState("");
  const missing = report?.devices_without_snapshot ?? [];
  if (!missing.length) return null;
  if (compact)
    return (
      <Callout tone="info" className="wifi-snapshot-hint">
        {missing.length} access point{missing.length === 1 ? " has" : "s have"} no snapshot yet:{" "}
        {missing.join(", ")}.{" "}
        <Button variant="link" onClick={onOpenNetworks}>
          Take one on Networks
        </Button>
        .
      </Callout>
    );
  async function capture(name: string) {
    const device = devices.find((d) => d.name === name);
    if (!device) {
      setError("Could not match " + name + " to a device.");
      return;
    }
    setBusy(name);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + device.id + "/config-snapshots",
        "POST",
        undefined,
        "Could not take the snapshot",
      );
      onCaptured();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not take the snapshot");
    } finally {
      setBusy("");
    }
  }
  return (
    <div className="wifi-snapshot-note">
      <p className="muted">No snapshot yet for: {missing.join(", ")}.</p>
      <span className="wifi-snapshot-note-actions">
        {missing.map((name) => (
          <Button
            key={name}
            size="sm"
            variant="link"
            busy={busy === name}
            onClick={() => void capture(name)}
          >
            Take snapshot
          </Button>
        ))}
      </span>
      {error && <small className="muted">{error}</small>}
    </div>
  );
}
