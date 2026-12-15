import { useState } from "react";
import { CalendarClock } from "lucide-react";
import { apiJSON } from "../api";
import type { MonitoringSettings } from "../types";
import { Callout, Card, Field, Select, StatusPill, Toggle } from "./ui";
import SettingsLink from "./SettingsLink";
import { browserZone } from "./sqm/SqmNightPanel";

const weekdays = [
  { value: "1", label: "Monday" },
  { value: "2", label: "Tuesday" },
  { value: "3", label: "Wednesday" },
  { value: "4", label: "Thursday" },
  { value: "5", label: "Friday" },
  { value: "6", label: "Saturday" },
  { value: "7", label: "Sunday" },
];
const hours = Array.from({ length: 24 }, (_, h) => ({
  value: String(h),
  label: String(h).padStart(2, "0") + ":00",
}));

// One plain-text summary a week: attention items, Wi-Fi changes and automatic channel changes.
// The server clock decides when it is sent; the browser does not schedule anything.
export default function DigestCard({
  settings,
  isAdmin,
  onSaved,
}: {
  settings: MonitoringSettings | null;
  isAdmin: boolean;
  onSaved: (next: MonitoringSettings) => void;
}) {
  const [busy, setBusy] = useState(false),
    [message, setMessage] = useState("");
  const enabled = settings?.digest_enabled ?? false;
  async function save(next: { enabled?: boolean; weekday?: number; hour?: number }) {
    if (!settings) return;
    setBusy(true);
    setMessage("");
    try {
      const data = await apiJSON<MonitoringSettings>(
        "/api/monitoring/settings",
        "PUT",
        {
          enabled: settings.enabled,
          interval_seconds: settings.interval_seconds,
          digest_enabled: next.enabled ?? settings.digest_enabled ?? false,
          digest_weekday: next.weekday ?? settings.digest_weekday ?? 1,
          digest_hour: next.hour ?? settings.digest_hour ?? 9,
          digest_tz: browserZone(),
        },
        "Could not save the weekly digest",
      );
      onSaved(data);
      setMessage(data.digest_enabled ? "Weekly digest is on." : "Weekly digest is off.");
    } catch (e) {
      setMessage(e instanceof Error ? e.message : "Could not save the weekly digest");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card
      icon={<CalendarClock size={20} />}
      title="Weekly digest"
      tone="violet"
      action={<StatusPill tone={enabled ? "ok" : "mute"}>{enabled ? "On" : "Off"}</StatusPill>}
    >
      <p>
        One plain-text summary of what needs attention, the Wi-Fi changes applied and the automatic
        channel changes. It is sent to the alert destination in Notifications.
      </p>
      {isAdmin && settings && (
        <div className="snapshot-controls">
          <Field label="Day">
            <Select
              ariaLabel="Digest day"
              value={String(settings.digest_weekday ?? 1)}
              onChange={(v) => void save({ weekday: Number(v) })}
              disabled={busy}
              options={weekdays}
            />
          </Field>
          <Field label="Hour (your time zone)">
            <Select
              ariaLabel="Digest hour"
              value={String(settings.digest_hour ?? 9)}
              onChange={(v) => void save({ hour: Number(v) })}
              disabled={busy}
              options={hours}
            />
          </Field>
          <Toggle
            label="Weekly digest"
            checked={enabled}
            onChange={(next) => void save({ enabled: next })}
            disabled={busy}
            stateText={enabled ? "On" : "Off"}
          />
        </div>
      )}
      {settings && (
        <small className="muted">
          Day and hour use your time zone ({settings.digest_tz || browserZone()}), saved with this
          schedule. Server time now: {settings.server_time || "unknown"}.
        </small>
      )}
      {settings && !settings.alert_destination_id && (
        <Callout tone="info">
          Choose an alert destination first.{" "}
          <SettingsLink tab="notifications">Open Notifications</SettingsLink>
        </Callout>
      )}
      {message && <Callout tone={message.includes("on.") ? "ok" : "warn"}>{message}</Callout>}
    </Card>
  );
}
