import { useState } from "react";
import { Info } from "lucide-react";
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
      <p className="muted wifi-snapshot-hint">
        No snapshot yet.{" "}
        <Button variant="link" onClick={onOpenNetworks}>
          Take one on Networks
        </Button>
        .
      </p>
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
    <Callout tone="info" icon={<Info size={14} />}>
      No snapshot yet for: {missing.join(", ")}.
      <span className="tools">
        {missing.map((name) => (
          <Button key={name} size="sm" busy={busy === name} onClick={() => void capture(name)}>
            Take snapshot
          </Button>
        ))}
      </span>
      {error && <small>{error}</small>}
    </Callout>
  );
}
