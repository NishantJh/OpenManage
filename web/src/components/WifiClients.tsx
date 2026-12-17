import { useState } from "react";
import StateFreshness from "./StateFreshness";
import UserFactLine from "./UserFactLine";
import { Users } from "lucide-react";
import type { Device, Role, WifiClient } from "../types";
import KickClientButton from "./KickClientButton";
import { useNetworkState } from "../networkState";
import {
  BrandBadge,
  Button,
  Callout,
  Card,
  ClientTypeIcon,
  DataTable,
  EmptyState,
  StatusPill,
  timeAgo,
} from "./ui";
import WhyDrawer from "./clients/WhyDrawer";
import { navigate } from "../nav";

// The client list comes from the shared network snapshot, not a page-specific fetch, so it is
// the same data the Map and the device page read (plan.md Section 18).
export default function WifiClients({
  devices,
  role,
  simple = false,
}: {
  devices: Device[];
  role: Role;
  simple?: boolean;
}) {
  const { state, error, loading, refresh } = useNetworkState();
  const clients = state?.clients ?? null;
  const [why, setWhy] = useState<WifiClient | null>(null);
  const apName = (id: string) => devices.find((d) => d.id === id)?.name ?? "-";
  const connected = clients?.filter((c) => c.connected).length ?? 0;
  return (
    <Card
      icon={<Users size={16} />}
      tone="violet"
      title="Wi-Fi clients"
      subtitle={
        clients
          ? connected + " connected of " + clients.length + " tracked"
          : loading
            ? "Loading clients."
            : "Client tracking may be off"
      }
    >
      {error && (
        <Callout tone="error">
          {error}{" "}
          <Button variant="secondary" size="sm" onClick={() => void refresh()}>
            Retry
          </Button>
        </Callout>
      )}
      <StateFreshness />
      <DataTable
        rows={clients ?? []}
        rowKey={(c) => c.id}
        empty={
          clients ? (
            <EmptyState
              picture="devices"
              tone="violet"
              title="No Wi-Fi clients tracked yet. Turn on client tracking on the Map page."
              action={
                <Button variant="secondary" onClick={() => navigate("/floor-plan")}>
                  Open the Map
                </Button>
              }
            />
          ) : (
            <div className="muted">Loading clients.</div>
          )
        }
        columns={[
          {
            key: "client",
            label: "Client",
            className: "ui-table-name",
            render: (c) => (
              <div className="client-cell">
                <ClientTypeIcon type={c.type} />
                <div>
                  <b>
                    {c.label || c.name || "Unnamed device"} <BrandBadge vendor={c.vendor} />
                  </b>
                  <small className="muted mono">
                    {c.mac ?? c.mac_hint}
                    {c.vendor && <span className="client-vendor"> · {c.vendor}</span>}
                  </small>
                  {c.label && <UserFactLine kind="client" id={c.id} />}
                </div>
              </div>
            ),
          },
          {
            key: "ap",
            label: "Access point",
            className: "ui-table-name",
            render: (c) => <span className="ui-table-name-text">{apName(c.device_id)}</span>,
          },
          {
            key: "status",
            label: "Status",
            render: (c) => (
              <StatusPill tone={c.connected ? "ok" : "mute"}>
                {c.connected ? "Connected" : "Seen recently"}
              </StatusPill>
            ),
          },
          {
            key: "signal",
            label: "Signal",
            className: "num",
            render: (c) => (c.signal_dbm === null ? "-" : c.signal_dbm + " dBm"),
          },
          { key: "seen", label: "Last seen", render: (c) => timeAgo(c.last_seen) },
          {
            key: "why",
            label: "",
            render: (c) => (
              <div className="ui-table-actions">
                <Button
                  size="sm"
                  variant="ghost"
                  ariaLabel={"Why: " + (c.label || c.name || "unnamed device")}
                  onClick={() => setWhy(c)}
                >
                  Why?
                </Button>
                <KickClientButton
                  clientId={c.id}
                  label={c.label || c.name || "this device"}
                  connected={c.connected}
                  role={role}
                />
              </div>
            ),
          },
        ]}
      />
      {why && (
        <WhyDrawer
          clientId={why.id}
          label={why.label || why.name || "Device"}
          type={why.type}
          vendor={why.vendor}
          simple={simple}
          onClose={() => setWhy(null)}
        />
      )}
    </Card>
  );
}
