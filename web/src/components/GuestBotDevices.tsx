import { useEffect, useState } from "react";
import { Bot } from "lucide-react";
import { apiJSON } from "../api";
import { notAvailableReason, useFeatureGates } from "../featureGates";
import { Callout, Card, Skeleton, Toggle } from "./ui";

type BotDevice = { device_id: string; device_name: string; role: string; allow_create: boolean };

// E4: which devices the Telegram/Discord bot may use to make a guest network on request.
export default function GuestBotDevices() {
  const gates = useFeatureGates();
  const [rows, setRows] = useState<BotDevice[]>([]);
  const [error, setError] = useState("");
  const on = gates?.guest_bot_create ?? false;
  useEffect(() => {
    if (!on) return;
    apiJSON<BotDevice[]>("/api/guest-bot/devices", "GET", undefined, "Could not load devices")
      .then(setRows)
      .catch((e) => setError(e instanceof Error ? e.message : "Could not load devices"));
  }, [on]);
  async function toggle(r: BotDevice, v: boolean) {
    setError("");
    try {
      await apiJSON(
        "/api/guest-bot/devices",
        "PUT",
        { device_id: r.device_id, allow_create: v },
        "Could not save",
      );
      setRows((all) =>
        all.map((x) => (x.device_id === r.device_id ? { ...x, allow_create: v } : x)),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save");
    }
  }
  return (
    <Card
      icon={<Bot size={16} />}
      title="Let the bot make a guest network"
      tone="violet"
      subtitle="Off for every device until you tick it. The bot can then create a guest Wi-Fi network on a device when you ask in chat."
    >
      {!gates ? (
        <Skeleton rows={2} />
      ) : !on ? (
        <Callout tone="info" title="Not available yet">
          {notAvailableReason("Letting the bot make guest networks")}
        </Callout>
      ) : (
        <div className="ui-stack">
          {rows.length === 0 && <p className="muted">No devices yet.</p>}
          {rows.map((r) => (
            <Toggle
              key={r.device_id}
              checked={r.allow_create}
              onChange={(v) => void toggle(r, v)}
              label={`${r.device_name} (${r.role.replace("_", " ")})`}
              stateText={r.allow_create ? "Bot may create" : "Off"}
            />
          ))}
          {error && <Callout tone="error">{error}</Callout>}
        </div>
      )}
    </Card>
  );
}
