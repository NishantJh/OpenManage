import { useState } from "react";
import { KeyRound, Wifi } from "lucide-react";
import StateFreshness from "./StateFreshness";
import WifiPassphraseCard from "./WifiPassphraseCard";
import type { RoamingNetwork, RoamingReport } from "../types";
import { Button, Callout, Card, EmptyState, RefreshButton, StatusPill } from "./ui";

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
  const [passOpen, setPassOpen] = useState(false);
  const aps = unique(n.members.map((m) => m.device_id)).length;
  const bands = unique(n.members.map((m) => bandLabel[m.band] ?? m.band));
  const security = unique(
    n.members.map((m) => securityLabel[m.encryption] ?? (m.encryption || "open")),
  );
  return (
    <Card
      icon={<Wifi size={16} />}
      tone="violet"
      title={n.ssid}
      subtitle={`On ${aps} access point${aps === 1 ? "" : "s"}`}
      action={
        isAdmin ? (
          <Button
            size="sm"
            icon={<KeyRound size={14} />}
            ariaExpanded={passOpen}
            onClick={() => setPassOpen((o) => !o)}
          >
            Password
          </Button>
        ) : undefined
      }
    >
      <div className="wifi-net-chips">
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
        {n.excluded ? (
          <StatusPill tone="mute" dot={false}>
            Roaming kept off (your choice)
          </StatusPill>
        ) : n.uniform ? (
          <StatusPill tone="ok">Same on every access point</StatusPill>
        ) : (
          <a
            className="ui-card-link"
            aria-label={"Differs · review for " + n.ssid}
            href="/wifi?tab=roaming"
            onClick={(e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
              e.preventDefault();
              onOpenRoaming();
            }}
          >
            Differs · review
          </a>
        )}
      </div>
      {passOpen && <WifiPassphraseCard bare ssid={n.ssid} onChanged={onChanged} />}
    </Card>
  );
}

// The Networks tab: one card per SSID from the saved snapshots (UX7). Each card carries its
// own Password action. Read-only apart from the passphrase flow it already had.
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
