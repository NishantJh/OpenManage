import { useState } from "react";
import { ChevronDown, KeyRound, Wifi } from "lucide-react";
import StateFreshness from "./StateFreshness";
import WifiPassphraseCard from "./WifiPassphraseCard";
import { roamingStatus } from "./wifiRoamingStatus";
import type { RoamingNetwork, RoamingReport } from "../types";
import { Button, Callout, Card, DataTable, EmptyState, RefreshButton, StatusPill } from "./ui";

const bandLabel: Record<string, string> = { "2g": "2.4 GHz", "5g": "5 GHz", "6g": "6 GHz" };
const securityLabel: Record<string, string> = {
  psk2: "WPA2",
  psk: "WPA",
  sae: "WPA3",
  "sae-mixed": "WPA2/WPA3",
  owe: "Open encrypted (OWE)",
  none: "Open (no password)",
};
const unique = (values: string[]) => [...new Set(values.filter(Boolean))];

function NetworkCard({
  n,
  isAdmin,
  onOpenRoaming,
  onChanged,
}: {
  n: RoamingNetwork;
  isAdmin: boolean;
  onOpenRoaming: () => void;
  onChanged: () => void;
}) {
  const [passOpen, setPassOpen] = useState(false),
    [detailsOpen, setDetailsOpen] = useState(false);
  const aps = unique(n.members.map((m) => m.device_id)).length;
  const bands = unique(n.members.map((m) => bandLabel[m.band] ?? m.band));
  const security = unique(
    n.members.map((m) => securityLabel[m.encryption] ?? (m.encryption || "open")),
  );
  const status = roamingStatus(n);
  return (
    <Card
      icon={<Wifi size={16} />}
      tone="violet"
      title={
        <span className="wifi-net-title">
          <b title={n.ssid}>{n.ssid}</b>
          <span className="wifi-net-chips">
            {security.map((s) => (
              <StatusPill key={s} tone="info" dot={false}>
                {s}
              </StatusPill>
            ))}
            {bands.map((b) => (
              <StatusPill key={b} tone="mute" dot={false}>
                {b}
              </StatusPill>
            ))}
          </span>
        </span>
      }
      subtitle={`On ${aps} access point${aps === 1 ? "" : "s"}`}
    >
      {isAdmin && (
        <div className="wifi-net-actions">
          <Button
            size="sm"
            icon={<KeyRound size={14} />}
            ariaExpanded={passOpen}
            onClick={() => setPassOpen((o) => !o)}
          >
            Password
          </Button>
        </div>
      )}
      <div className="wifi-net-foot">
        <StatusPill tone={status.tone}>{status.label}</StatusPill>
        <Button
          variant="link"
          ariaExpanded={detailsOpen}
          icon={<ChevronDown size={14} />}
          onClick={() => setDetailsOpen((o) => !o)}
        >
          Details
        </Button>
      </div>
      {detailsOpen && (
        <div className="wifi-net-details">
          {!n.excluded && !n.uniform && (
            <p className="muted">
              Some access points differ.{" "}
              <Button variant="link" onClick={onOpenRoaming}>
                Review the differences
              </Button>
            </p>
          )}
          <DataTable
            rows={n.members}
            rowKey={(m) => m.device_id + ":" + m.section}
            ariaLabel={"Access points for " + n.ssid}
            columns={[
              { key: "ap", label: "Access point", render: (m) => <b>{m.device_name}</b> },
              { key: "band", label: "Band", render: (m) => bandLabel[m.band] ?? m.band },
              { key: "channel", label: "Channel", render: (m) => m.channel || "—" },
              {
                key: "fast",
                label: "Fast roaming",
                render: (m) => (m.fast_roaming ? "On" : "Off"),
              },
              { key: "state", label: "State", render: (m) => (m.disabled ? "Off here" : "On") },
            ]}
          />
        </div>
      )}
      {passOpen && <WifiPassphraseCard bare ssid={n.ssid} onChanged={onChanged} />}
    </Card>
  );
}

// The Networks tab: one card per SSID from the saved snapshots (UX7). Each card carries its
// own Password and Details actions. "Show QR" is only on the Guest Wi-Fi page: main-network
// passphrases are never stored, so a QR cannot be built here. Read-only apart from the
// passphrase flow it already had.
export default function WifiNetworks({
  isAdmin,
  report,
  loading,
  error,
  onRefresh,
  onOpenRoaming,
  onChanged,
}: {
  isAdmin: boolean;
  report: RoamingReport | null;
  loading: boolean;
  error: string;
  onRefresh: () => void;
  onOpenRoaming: () => void;
  onChanged: () => void;
}) {
  const rows = report?.networks ?? [];
  if (!isAdmin)
    return (
      <Card icon={<Wifi size={16} />} tone="violet" title="Your Wi-Fi networks">
        <p className="muted">Wi-Fi networks are visible to administrators.</p>
      </Card>
    );
  return (
    <div className="wifi-nets">
      <div className="wifi-nets-head">
        <StateFreshness />
        <RefreshButton readDevices onRefresh={onRefresh} disabled={loading} />
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {rows.length === 0 && (
        <Card icon={<Wifi size={16} />} tone="violet" title="Your Wi-Fi networks">
          <EmptyState
            picture="setup"
            tone="violet"
            title={
              loading
                ? "Checking the saved snapshots."
                : "No Wi-Fi networks found yet. Take a snapshot of each access point."
            }
            action={
              loading ? undefined : (
                <Button variant="secondary" onClick={onRefresh}>
                  Read devices
                </Button>
              )
            }
          />
        </Card>
      )}
      {rows.map((n) => (
        <NetworkCard
          key={n.ssid}
          n={n}
          isAdmin={isAdmin}
          onOpenRoaming={onOpenRoaming}
          onChanged={onChanged}
        />
      ))}
    </div>
  );
}
