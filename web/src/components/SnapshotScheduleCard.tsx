import { useEffect, useState } from "react";
import { FileClock } from "lucide-react";
import { apiJSON } from "../api";
import type { MonitoringSettings } from "../types";
import { Button, Callout, Card, Field, StatusPill, TextInput, Toggle, Select } from "./ui";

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
    [retention, setRetention] = useState("100"),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState(""),
    [messageTone, setMessageTone] = useState<"info" | "warn">("info");
  useEffect(() => {
    if (settings) {
      setSnapInterval(settings.snapshot_interval_seconds);
      setRetention(String(settings.snapshot_retention));
    }
  }, [settings?.snapshot_interval_seconds, settings?.snapshot_retention]);
  const keep = Math.min(500, Math.max(5, Math.round(Number(retention)) || 5));
  const changed =
    Boolean(settings) &&
    (snapInterval !== settings?.snapshot_interval_seconds || keep !== settings?.snapshot_retention);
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
          snapshot_retention: keep,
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
          : "Scheduled snapshots are off. Turn them on to notice configuration drift without capturing by hand."}{" "}
        Each device keeps its newest <b>{settings?.snapshot_retention ?? 100}</b> snapshots. This is
        separate from the device backup limit. A lower limit trims older snapshots when the device
        next stores a new one.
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
          <Field label="Keep per device">
            <TextInput
              type="number"
              min={5}
              max={500}
              value={retention}
              onChange={setRetention}
              onBlur={() => setRetention(String(keep))}
              disabled={busy}
            />
          </Field>
          {enabled && (
            <Button onClick={() => void save(true)} disabled={busy || !changed}>
              Save settings
            </Button>
          )}
          {!enabled && changed && (
            <Button onClick={() => void save(false)} disabled={busy}>
              Save settings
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
