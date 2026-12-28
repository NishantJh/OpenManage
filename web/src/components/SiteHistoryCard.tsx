import { useState } from "react";
import { Globe } from "lucide-react";
import { apiJSON } from "../api";
import type { MonitoringSettings } from "../types";
import { Callout, Card, StatusPill, Toggle } from "./ui";

// Opt-in list of the main websites each device used. Off by default. The server keeps only domain
// names from the router's DNS log, with data amounts, and drops them after 14 days.
export default function SiteHistoryCard({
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
  const enabled = settings?.site_history_enabled ?? false;
  async function save(next: boolean) {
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
          site_history_enabled: next,
        },
        "Could not save the sites setting",
      );
      onSaved(data);
      setMessage(data.site_history_enabled ? "Site history is on." : "Site history is off.");
    } catch (e) {
      setMessage(e instanceof Error ? e.message : "Could not save the sites setting");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card
      icon={<Globe size={20} />}
      title="Sites visited"
      tone="violet"
      action={<StatusPill tone={enabled ? "ok" : "mute"}>{enabled ? "On" : "Off"}</StatusPill>}
    >
      <p>
        OpenManage checks your router&apos;s open connections every 5 minutes and keeps the main
        website names (like example.com) each device used, with data amounts: top 20 per device per
        day, 14 days. It stays on this server and is never sent anywhere. Turn it off per device or
        clear it any time from a device&apos;s details. Needs usage tracking on.
      </p>
      {isAdmin && settings && (
        <Toggle
          label="Keep a 14-day list of top sites per device"
          checked={enabled}
          onChange={(next) => save(next)}
          disabled={busy}
          stateText={enabled ? "On" : "Off"}
        />
      )}
      {message && <Callout tone={message.includes("on.") ? "ok" : "info"}>{message}</Callout>}
    </Card>
  );
}
