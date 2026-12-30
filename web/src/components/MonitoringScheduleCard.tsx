import { useEffect, useState } from "react";
import { Activity } from "lucide-react";
import { apiJSON } from "../api";
import type { MonitoringSettings } from "../types";
import { Button, Callout, Card, StatusPill, Toggle, Select } from "./ui";

const intervals: [number, string][] = [
  [60, "Every 1 minute"],
  [300, "Every 5 minutes"],
  [600, "Every 10 minutes"],
  [900, "Every 15 minutes"],
  [1800, "Every 30 minutes"],
  [3600, "Every 60 minutes"],
];

export default function MonitoringScheduleCard({
  settings,
  isAdmin,
  onSaved,
}: {
  settings: MonitoringSettings | null;
  isAdmin: boolean;
  onSaved: (s: MonitoringSettings) => void;
}) {
  const [interval, setInterval] = useState(settings?.interval_seconds ?? 300),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState(""),
    [messageTone, setMessageTone] = useState<"info" | "warn">("info");
  useEffect(() => {
    if (settings) setInterval(settings.interval_seconds);
  }, [settings?.interval_seconds]);
  const enabled = Boolean(settings?.enabled);
  async function save(nextEnabled: boolean, nextInterval = interval) {
    if (!settings) return;
    setBusy(true);
    setMessage("");
    setMessageTone("info");
    try {
      const data = await apiJSON<MonitoringSettings>(
        "/api/monitoring/settings",
        "PUT",
        { enabled: nextEnabled, interval_seconds: nextInterval },
        "Could not save check settings",
      );
      onSaved(data);
      setMessage(data.enabled ? "Automatic checks are on." : "Automatic checks are off.");
    } catch (e) {
      setMessageTone("warn");
      setMessage(e instanceof Error ? e.message : "Could not save check settings");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card
      icon={<Activity size={20} />}
      title="Automatic checks"
      focusId="monitoring-schedule"
      tone="teal"
      action={<StatusPill tone={enabled ? "ok" : "mute"}>{enabled ? "On" : "Off"}</StatusPill>}
    >
      <p>
        OpenManage checks every enrolled device on the interval below. Checks continue server-side
        when this page is closed.
      </p>
      {isAdmin && settings && (
        <div className="snapshot-controls">
          <Select
            ariaLabel="Check interval"
            value={String(interval)}
            onChange={(v) => setInterval(Number(v))}
            disabled={busy}
            options={intervals.map(([v, l]) => ({ value: String(v), label: l }))}
          />
          {interval !== settings.interval_seconds && (
            <Button
              onClick={() => save(enabled)}
              disabled={busy || interval === (settings?.interval_seconds ?? 300)}
            >
              Save interval
            </Button>
          )}
          <Toggle
            label="Automatic checks"
            checked={enabled}
            onChange={(next) => save(next)}
            disabled={busy}
            stateText={enabled ? "On" : "Off"}
          />
        </div>
      )}
      {message && <Callout tone={messageTone}>{message}</Callout>}
    </Card>
  );
}
