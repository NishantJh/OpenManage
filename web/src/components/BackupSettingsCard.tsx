import { useEffect, useState } from "react";
import { HardDriveDownload } from "lucide-react";
import { apiJSON } from "../api";
import type { MonitoringSettings } from "../types";
import { Button, Callout, Card, Field, Select, StatusPill, TextInput, Toggle } from "./ui";

const intervals: [number, string][] = [
  [86400, "Every day"],
  [259200, "Every 3 days"],
  [604800, "Every week"],
  [2592000, "Every 30 days"],
];

// Scheduled device backups and how many each device keeps. Both are administrator
// settings; retention applies to every device and takes effect at its next stored backup.
// The save sends the other settings as the server last returned them.
export default function BackupSettingsCard({
  settings,
  isAdmin,
  onSaved,
}: {
  settings: MonitoringSettings | null;
  isAdmin: boolean;
  onSaved: (s: MonitoringSettings) => void;
}) {
  const [interval, setInterval] = useState(86400),
    [retention, setRetention] = useState("5"),
    [retentionManual, setRetentionManual] = useState("5"),
    [retentionChange, setRetentionChange] = useState("5"),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState(""),
    [messageTone, setMessageTone] = useState<"info" | "warn">("info");
  useEffect(() => {
    if (settings) {
      setInterval(settings.backup_interval_seconds);
      setRetention(String(settings.backup_retention));
      setRetentionManual(String(settings.backup_retention_manual));
      setRetentionChange(String(settings.backup_retention_change));
    }
  }, [
    settings?.backup_interval_seconds,
    settings?.backup_retention,
    settings?.backup_retention_manual,
    settings?.backup_retention_change,
  ]);
  const enabled = Boolean(settings?.backups_enabled);
  const clamp = (v: string) => Math.min(20, Math.max(1, Math.round(Number(v)) || 1));
  const keep = clamp(retention),
    keepManual = clamp(retentionManual),
    keepChange = clamp(retentionChange);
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
          backups_enabled: nextEnabled,
          backup_interval_seconds: interval,
          backup_retention: keep,
          backup_retention_manual: keepManual,
          backup_retention_change: keepChange,
        },
        "Could not save backup settings",
      );
      onSaved(data);
      setMessage("Backup settings saved.");
    } catch (e) {
      setMessageTone("warn");
      setMessage(e instanceof Error ? e.message : "Could not save backup settings");
    } finally {
      setBusy(false);
    }
  }
  const label =
    intervals.find(([s]) => s === settings?.backup_interval_seconds)?.[1].toLowerCase() ??
    "on a custom interval";
  const changed =
    Boolean(settings) &&
    (interval !== settings?.backup_interval_seconds ||
      keep !== settings?.backup_retention ||
      keepManual !== settings?.backup_retention_manual ||
      keepChange !== settings?.backup_retention_change);
  return (
    <Card
      icon={<HardDriveDownload size={20} />}
      title="Device backups"
      focusId="backups"
      tone="blue"
      action={<StatusPill tone={enabled ? "ok" : "mute"}>{enabled ? "On" : "Off"}</StatusPill>}
    >
      <p>
        {enabled
          ? "Each enrolled device is backed up " +
            label +
            ". An unchanged device does not add a copy."
          : "Scheduled backups are off. You can still back up any device by hand below."}{" "}
        Each device keeps its newest <b>{settings?.backup_retention ?? 5}</b> scheduled,{" "}
        <b>{settings?.backup_retention_manual ?? 5}</b> manual and{" "}
        <b>{settings?.backup_retention_change ?? 5}</b> before-a-change backups. Each kind has its
        own limit, so one never pushes out another; a backup pinned for a firmware upgrade is kept
        on top of that. Configuration snapshots have their own limit too. A lower limit trims older
        backups when the device next stores a new one.
      </p>
      {isAdmin && settings && (
        <div className="snapshot-controls">
          <Select
            label="Back up"
            value={String(interval)}
            onChange={(v) => setInterval(Number(v))}
            disabled={busy}
            options={intervals.map(([v, l]) => ({ value: String(v), label: l }))}
          />
          <Field label="Keep scheduled">
            <TextInput
              type="number"
              min={1}
              max={20}
              value={retention}
              onChange={setRetention}
              onBlur={() => setRetention(String(keep))}
              disabled={busy}
            />
          </Field>
          <Field label="Keep manual">
            <TextInput
              type="number"
              min={1}
              max={20}
              value={retentionManual}
              onChange={setRetentionManual}
              onBlur={() => setRetentionManual(String(keepManual))}
              disabled={busy}
            />
          </Field>
          <Field label="Keep before changes">
            <TextInput
              type="number"
              min={1}
              max={20}
              value={retentionChange}
              onChange={setRetentionChange}
              onBlur={() => setRetentionChange(String(keepChange))}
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
              Save retention
            </Button>
          )}
          <Toggle
            label="Scheduled backups"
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
