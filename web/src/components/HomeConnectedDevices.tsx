import { Fragment } from "react";
import TrackingOff, { useTracking } from "./TrackingOff";
import { bandChannel } from "../bandChannel";
import { useNetworkState } from "../networkState";
import { Users } from "lucide-react";
import { navigate } from "../nav";
import type { Device, WifiClient } from "../types";
import { ApLink, useClientDetails } from "./ClientLinks";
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
  const [tracking, recheck] = useTracking("client");
  const { refresh } = useNetworkState();
  const connected = (clients ?? []).filter((c) => c.connected);
  const { clientLink, drawer } = useClientDetails();
  const apPart = (id: string) => {
    const name = devices.find((d) => d.id === id)?.name;
    return name ? <ApLink id={id} name={name} /> : "Access point";
  };
  return (
    <Card
      className="home-connected-card"
      icon={<Users size={16} aria-hidden="true" />}
      tone="violet"
      title="Connected devices"
      subtitle={
        tracking === false
          ? undefined
          : clients
            ? `${connected.length} ${connected.length === 1 ? "client" : "clients"} on Wi-Fi right now`
            : loading
              ? "Loading clients."
              : "Not known yet"
      }
      action={
        <Button variant="ghost" size="sm" onClick={() => navigate("/wifi?tab=clients")}>
          All clients
        </Button>
      }
    >
      {tracking === false ? (
        <TrackingOff
          kind="client"
          onOn={() => {
            recheck();
            void refresh();
          }}
        />
      ) : connected.length === 0 ? (
        <p className="muted">
          {clients
            ? "No Wi-Fi clients connected right now."
            : loading
              ? "Loading clients."
              : "No client data yet."}
        </p>
      ) : (
        <ul className="home-client-list">
          {connected.slice(0, 5).map((c) => (
            <li key={c.id}>
              <ClientTypeIcon type={c.type} />
              <div className="home-client-main">
                <b>
                  {clientLink(c, c.label || c.name || "Unnamed device")}{" "}
                  <BrandBadge vendor={c.vendor} />
                </b>
                <small>
                  {[
                    c.vendor,
                    apPart(c.device_id),
                    bandChannel(c) || c.interface_label?.split(" · ").pop(),
                  ]
                    .filter(Boolean)
                    .map((part, i) => (
                      <Fragment key={i}>
                        {i > 0 && " · "}
                        {part}
                      </Fragment>
                    ))}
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
      {drawer}
    </Card>
  );
}
