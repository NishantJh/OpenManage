import { Users } from "lucide-react";
import { navigate } from "../nav";
import type { Device, WifiClient } from "../types";
import { BrandBadge, Button, Card, ClientTypeIcon, SignalBars, StatusPill } from "./ui";

// Home view of the clients the access points see right now. The same shared snapshot feeds
// Wi-Fi & mesh > Clients and the Map, so the names, icons and makers agree everywhere.
export default function HomeConnectedDevices({
  clients,
  devices,
  loading,
}: {
  clients: WifiClient[] | null;
  devices: Device[];
  loading: boolean;
}) {
  const connected = (clients ?? []).filter((c) => c.connected);
  const apName = (id: string) => devices.find((d) => d.id === id)?.name ?? "Access point";
  return (
    <Card
      className="home-connected-card"
      icon={<Users size={16} aria-hidden="true" />}
      tone="violet"
      title="Connected devices"
      subtitle={
        clients
          ? `${connected.length} ${connected.length === 1 ? "client" : "clients"} on Wi-Fi right now`
          : loading
            ? "Loading clients."
            : "Client tracking may be off"
      }
      action={
        <Button variant="ghost" size="sm" onClick={() => navigate("/wifi?tab=clients")}>
          All clients
        </Button>
      }
    >
      {connected.length === 0 ? (
        <p className="muted">
          {clients
            ? "No Wi-Fi clients connected right now."
            : loading
              ? "Loading clients."
              : "Turn on client tracking on the Map page to see connected devices."}
        </p>
      ) : (
        <ul className="home-client-list">
          {connected.slice(0, 5).map((c) => (
            <li key={c.id}>
              <ClientTypeIcon type={c.type} />
              <div className="home-client-main">
                <b>
                  {c.label || c.name || "Unnamed device"} <BrandBadge vendor={c.vendor} />
                </b>
                <small>
                  {[c.vendor, apName(c.device_id), c.interface_label?.split(" · ").pop()]
                    .filter(Boolean)
                    .join(" · ")}
                </small>
              </div>
              <div className="home-client-meta">
                <SignalBars dbm={c.signal_dbm} />
                <StatusPill tone="ok">Connected</StatusPill>
              </div>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
