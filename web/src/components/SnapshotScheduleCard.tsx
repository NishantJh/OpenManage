import { useEffect, useState } from "react";
import { FileClock } from "lucide-react";
import { apiJSON } from "../api";
import type { MonitoringSettings } from "../types";
import { Button, Callout, Card, StatusPill, Toggle, Select } from "./ui";

const intervals: [number, string][] = [
  [900, "Every 15 minutes"],
  [3600, "Every hour"],
  [21600, "Every 6 hours"],
  [86400, "Every 24 hours"],
];

// Scheduled configuration snapshots are opt-in and independent of health monitoring.
// The save sends the monitoring values as the server last returned them, so an
// unsaved monitoring interval in the toolbar is not saved by accident.
export default function SnapshotScheduleCard({
  settings,
  isAdmin,
  onSaved,
}: {
  settings: MonitoringSettings | null;
  isAdmin: boolean;
  onSaved: (s: MonitoringSettings) => void;
}) {
  const [snapInterval, setSnapInterval] = useState(3600),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState(""),
    [messageTone, setMessageTone] = useState<"info" | "warn">("info");
  useEffect(() => {
    if (settings) setSnapInterval(settings.snapshot_interval_seconds);
  }, [settings?.snapshot_interval_seconds]);
  const enabled = Boolean(settings?.snapshots_enabled);
  async function save(nextEnabled: boolean) {
    if (!settings) return;
    setBusy(true);
    setMessage("");
    setMessageTone("info");
    try {
      const data = await apiJSON<MonitoringSettings>(
        "/api/monitoring/settings",
        "PUT",
        {
          enabled: settings.enabled,
          interval_seconds: settings.interval_seconds,
          snapshots_enabled: nextEnabled,
          snapshot_interval_seconds: snapInterval,
        },
        "Could not save snapshot schedule",
      );
      onSaved(data);
      setMessage(
        data.snapshots_enabled ? "Scheduled snapshots saved." : "Scheduled snapshots disabled.",
      );
    } catch (e) {
      setMessageTone("warn");
      setMessage(e instanceof Error ? e.message : "Could not save snapshot schedule");
    } finally {
      setBusy(false);
    }
  }
  const label =
    intervals.find(([s]) => s === settings?.snapshot_interval_seconds)?.[1].toLowerCase() ??
    "on a custom interval";
  return (
    <Card
      icon={<FileClock size={20} />}
      title="Scheduled snapshots"
      focusId="snapshot-schedule"
      tone="blue"
      action={<StatusPill tone={enabled ? "ok" : "mute"}>{enabled ? "On" : "Off"}</StatusPill>}
    >
      <p>
        {enabled
          ? "Each enrolled device's configuration is exported " +
            label +
            " and compared with the last snapshot. Changes count as drift until an administrator reviews them."
          : "Scheduled snapshots are off. Turn them on to notice configuration drift without capturing by hand."}
      </p>
      {isAdmin && settings && (
        <div className="snapshot-controls">
          <Select
            ariaLabel="Snapshot interval"
            value={String(snapInterval)}
            onChange={(v) => setSnapInterval(Number(v))}
            disabled={busy}
            options={intervals.map(([v, l]) => ({ value: String(v), label: l }))}
          />
          {enabled && (
            <Button
              onClick={() => void save(true)}
              disabled={busy || snapInterval === settings.snapshot_interval_seconds}
            >
              Save interval
            </Button>
          )}
          <Toggle
            label="Scheduled snapshots"
            checked={enabled}
            onChange={(next) => void save(next)}
            disabled={busy}
            stateText={enabled ? "On" : "Off"}
          />
        </div>
      )}
      {message && <Callout tone={messageTone}>{message}</Callout>}
    </Card>
  );
}
