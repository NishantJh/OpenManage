import { useEffect, useState } from "react";
import { Antenna, AudioLines } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import type { Device, RoamingReport, WifiClient } from "../types";
import { DeviceArt, artKind } from "./ui/DeviceArt";
import { Button, Card, EmptyState } from "./ui";

const bandLabel: Record<string, string> = { "2g": "2.4 GHz", "5g": "5 GHz", "6g": "6 GHz" };

// Right column of the Networks tab (UX7): who carries the Wi-Fi and which channels are in use.
// Built from the saved snapshots and the live client list; reads only.
export default function WifiAccessPoints({
  devices,
  report,
}: {
  devices: Device[];
  report: RoamingReport | null;
}) {
  const [clients, setClients] = useState<WifiClient[]>([]);
  useEffect(() => {
    let live = true;
    apiJSON<WifiClient[]>("/api/wifi-clients", "GET", undefined, "")
      .then((l) => live && setClients(l.filter((c) => c.connected)))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  const ids = new Set<string>();
  const channels = new Map<string, Set<string>>();
  for (const n of report?.networks ?? [])
    for (const m of n.members) {
      ids.add(m.device_id);
      const set = channels.get(m.device_id) ?? new Set<string>();
      if (m.channel) set.add((bandLabel[m.band] ?? m.band) + " ch " + m.channel);
      channels.set(m.device_id, set);
    }
  const aps = devices.filter((d) => ids.has(d.id));
  const max = Math.max(1, ...aps.map((d) => clients.filter((c) => c.device_id === d.id).length));
  return (
    <>
      <Card icon={<Antenna size={16} />} tone="indigo" title="Access points">
        {aps.length === 0 ? (
          <EmptyState
            picture="devices"
            tone="indigo"
            title="No access points known yet."
            action={
              <Button variant="secondary" onClick={() => navigate("/devices")}>
                Open Devices
              </Button>
            }
          />
        ) : (
          <ul className="wifi-aps">
            {aps.map((d) => {
              const sub =
                d.status === "online"
                  ? [...(channels.get(d.id) ?? [])].join(" · ") || "Online"
                  : "Offline";
              const count = clients.filter((c) => c.device_id === d.id).length;
              return (
                <li key={d.id}>
                  <DeviceArt
                    kind={artKind(d.role, d.model)}
                    state={d.status === "online" ? "online" : "offline"}
                    size={32}
                    label={d.name}
                  />
                  <span className="wifi-ap-name">
                    <b title={d.name}>{d.name}</b>
                    <small className="muted" title={sub}>
                      {sub}
                    </small>
                  </span>
                  <span
                    className={`wifi-ap-bar wifi-ap-bar-${Math.round((count / max) * 10)}`}
                    aria-hidden="true"
                  />
                  <b className="wifi-ap-count">{count}</b>
                </li>
              );
            })}
          </ul>
        )}
      </Card>
      <Card
        icon={<AudioLines size={16} />}
        tone="cyan"
        title="Air around you"
        subtitle="How crowded the channels are"
      >
        <Button onClick={() => navigate("/wifi?tab=channels")}>Open channels</Button>
      </Card>
    </>
  );
}
