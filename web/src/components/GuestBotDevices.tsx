import { useEffect, useState } from "react";
import { Bot } from "lucide-react";
import { apiJSON } from "../api";
import { notAvailableReason, useFeatureGates } from "../featureGates";
import { Button, Callout, Card, Skeleton, Toggle, useConfirm } from "./ui";

type BotDevice = { device_id: string; device_name: string; role: string; allow_create: boolean };

type BotNetwork = {
  id: number;
  device_name: string;
  ssid: string;
  created_at: string;
  expires_at: string;
};

function leftText(iso: string): string {
  const mins = Math.max(0, Math.round((new Date(iso).getTime() - Date.now()) / 60000));
  if (mins < 60) return `${mins} min left`;
  const h = Math.floor(mins / 60);
  return `${h} h ${mins % 60} min left`;
}

// E4: which devices the Telegram/Discord bot may use to make a guest network on request.
export default function GuestBotDevices() {
  const gates = useFeatureGates();
  const [rows, setRows] = useState<BotDevice[]>([]);
  const [error, setError] = useState("");
  const [nets, setNets] = useState<BotNetwork[]>([]);
  const [busyId, setBusyId] = useState(0);
  const { confirm, dialog } = useConfirm();
  const on = gates?.guest_bot_create ?? false;
  useEffect(() => {
    if (!on) return;
    apiJSON<BotDevice[]>("/api/guest-bot/devices", "GET", undefined, "Could not load devices")
      .then(setRows)
      .catch((e) => setError(e instanceof Error ? e.message : "Could not load devices"));
    loadNets();
    const t = setInterval(loadNets, 30000);
    return () => clearInterval(t);
  }, [on]);
  function loadNets() {
    apiJSON<BotNetwork[]>("/api/guest-bot/networks", "GET", undefined, "Could not load networks")
      .then(setNets)
      .catch(() => undefined);
  }
  async function removeNet(n: BotNetwork) {
    const ok = await confirm({
      title: "Remove this guest network?",
      body: `${n.ssid} on ${n.device_name} goes away now. Guests on it are disconnected.`,
      confirmLabel: "Remove",
      danger: true,
    });
    if (!ok) return;
    setBusyId(n.id);
    setError("");
    try {
      await apiJSON(`/api/guest-bot/networks/${n.id}`, "DELETE", undefined, "Could not remove");
      setNets((all) => all.filter((x) => x.id !== n.id));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not remove");
    } finally {
      setBusyId(0);
    }
  }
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
          <h4>Guest networks the bot made</h4>
          {nets.length === 0 ? (
            <p className="muted">None right now.</p>
          ) : (
            nets.map((n) => (
              <div key={n.id} className="ui-row-between">
                <span>
                  {n.ssid} on {n.device_name} · {leftText(n.expires_at)}
                </span>
                <Button
                  variant="danger"
                  disabled={busyId === n.id}
                  onClick={() => void removeNet(n)}
                >
                  Remove now
                </Button>
              </div>
            ))
          )}
          {error && <Callout tone="error">{error}</Callout>}
          {dialog}
        </div>
      )}
    </Card>
  );
}
