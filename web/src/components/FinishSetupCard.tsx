import { useEffect, useState } from "react";
import { Check, ChevronRight, X } from "lucide-react";
import { apiFetch } from "../api";
import { navigate } from "../nav";
import type {
  FloorPlan,
  GuestNetworkRun,
  GuestWifiGroups,
  MonitoringSettings,
  Role,
} from "../types";
import { Button, Card } from "./ui";

// "Finish setting up": four optional next steps after the first device is in. Each tick comes
// from stored data, so it fills in by itself. Nothing here changes a device. Hidden once all are
// done or after the person dismisses it (kept per browser).
export const FINISH_SETUP_KEY = "om-finish-setup-dismissed";

type Item = { key: string; label: string; hint: string; to: string; done: boolean };

async function get<T>(path: string): Promise<T | null> {
  try {
    const r = await apiFetch(path);
    return r.ok ? ((await r.json()) as T) : null;
  } catch {
    return null;
  }
}

export function finishSetupItems(
  mon: MonitoringSettings | null,
  chats: unknown[] | null,
  plan: FloorPlan | null,
  guest: GuestWifiGroups | null,
  runs: GuestNetworkRun[] | null = null,
): Item[] {
  return [
    {
      key: "backups",
      label: "Keep backups",
      hint: "Save each device's settings every day, so you can go back.",
      to: "/preferences?tab=schedules&focus=backups",
      done: Boolean(mon?.backups_enabled),
    },
    {
      key: "alerts",
      label: "Get told when something breaks",
      // A message needs both: automatic checks running (Settings > Schedules) and a place to
      // send it (Settings > Notifications). Point at whichever half is missing.
      hint: !mon?.enabled
        ? "Turn on automatic checks, then pick where messages go, like Telegram."
        : "Checks are on. Now pick where messages go, like Telegram.",
      to: !mon?.enabled
        ? "/preferences?tab=schedules&focus=monitoring-schedule"
        : "/preferences?tab=notifications",
      done:
        Boolean(mon?.enabled) &&
        (Boolean(mon?.alert_destination_id) || Boolean(chats && chats.length > 0)),
    },
    {
      key: "map",
      label: "Put your devices on a map",
      hint: "Upload a floor plan and drag each device to its room.",
      to: "/floor-plan",
      // A plan picture, a room or a placed device all mean the map is in use.
      done: Boolean(plan && (plan.placements.length > 0 || plan.rooms.length > 0 || plan.image)),
    },
    {
      key: "guest",
      label: "Add a guest Wi-Fi",
      hint: "A separate Wi-Fi name and password for visitors.",
      to: "/guest-wifi",
      // Per-device guest networks, or a shared guest network that was applied and not undone.
      done: Boolean(
        (guest && guest.groups.length > 0) ||
        runs?.some((r) => !r.undone && (r.status === "applied" || r.status === "partial")),
      ),
    },
  ];
}

export default function FinishSetupCard({ role }: { role: Role }) {
  const [items, setItems] = useState<Item[] | null>(null);
  const [hidden, setHidden] = useState(() => {
    try {
      return localStorage.getItem(FINISH_SETUP_KEY) === "1";
    } catch {
      return false;
    }
  });
  useEffect(() => {
    if (role !== "admin" || hidden) return;
    let live = true;
    void (async () => {
      const [mon, chats, plan, guest, runs] = await Promise.all([
        get<MonitoringSettings>("/api/monitoring/settings"),
        get<unknown[]>("/api/chat-destinations"),
        get<FloorPlan>("/api/floor-plan"),
        get<GuestWifiGroups>("/api/guest-wifi"),
        get<GuestNetworkRun[]>("/api/guest-wifi/shared/runs"),
      ]);
      // Any failed read means we cannot tell: show nothing rather than a wrong tick.
      if (live && mon && chats && plan && guest)
        setItems(finishSetupItems(mon, chats, plan, guest, runs));
    })();
    return () => {
      live = false;
    };
  }, [role, hidden]);
  if (role !== "admin" || hidden || !items || items.every((i) => i.done)) return null;
  const left = items.filter((i) => !i.done).length;
  return (
    <Card
      title="Finish setting up"
      subtitle={left + (left === 1 ? " step left. All optional." : " steps left. All optional.")}
      action={
        <Button
          variant="icon"
          ariaLabel="Hide this"
          title="Hide this"
          onClick={() => {
            try {
              localStorage.setItem(FINISH_SETUP_KEY, "1");
            } catch {
              /* hiding for this visit only */
            }
            setHidden(true);
          }}
        >
          <X size={16} />
        </Button>
      }
    >
      <ul className="finish-setup">
        {items.map((i) => (
          <li key={i.key} className={i.done ? "done" : ""}>
            <span className="finish-setup-tick" aria-hidden="true">
              {i.done && <Check size={14} />}
            </span>
            <span className="finish-setup-text">
              <strong>{i.label}</strong>
              <span>{i.hint}</span>
            </span>
            {!i.done && (
              <Button size="sm" icon={<ChevronRight size={14} />} onClick={() => navigate(i.to)}>
                Open
              </Button>
            )}
          </li>
        ))}
      </ul>
    </Card>
  );
}
