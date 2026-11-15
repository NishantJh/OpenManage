import { Wifi } from "lucide-react";
import StateFreshness from "./StateFreshness";
import type { RoamingReport } from "../types";
import { Callout, Card, DataTable, RefreshButton, StatusPill } from "./ui";

const bandLabel: Record<string, string> = { "2g": "2.4 GHz", "5g": "5 GHz", "6g": "6 GHz" };
const securityLabel: Record<string, string> = {
  psk2: "WPA2",
  psk: "WPA",
  sae: "WPA3",
  "sae-mixed": "WPA2/WPA3 mixed",
  none: "Open (no password)",
};
const unique = (values: string[]) => [...new Set(values.filter(Boolean))].join(", ");

// The Networks tab: one row per SSID from the saved snapshots, so the first thing on the
// page is the Wi-Fi itself rather than device health. Read-only.
export default function WifiNetworks({
  isAdmin,
  report,
  loading,
  error,
  onRefresh,
  onOpenRoaming,
}: {
  isAdmin: boolean;
  report: RoamingReport | null;
  loading: boolean;
  error: string;
  onRefresh: () => void;
  onOpenRoaming: () => void;
}) {
  const rows = report?.networks ?? [];
  return (
    <Card
      icon={<Wifi size={16} />}
      tone="violet"
      title="Your Wi-Fi networks"
      subtitle="Every SSID in the saved snapshots, with its bands and access points."
      action={
        isAdmin ? <RefreshButton readDevices onRefresh={onRefresh} disabled={loading} /> : undefined
      }
    >
      {!isAdmin ? (
        <p className="muted">Wi-Fi networks are visible to administrators.</p>
      ) : (
        <>
          {error && <Callout tone="error">{error}</Callout>}
          <StateFreshness />
          <DataTable
            rows={rows}
            rowKey={(n) => n.ssid}
            empty={
              loading
                ? "Checking the saved snapshots."
                : "No Wi-Fi networks found yet. Take a snapshot of each access point."
            }
            columns={[
              { key: "ssid", label: "Network", render: (n) => <b>{n.ssid}</b> },
              {
                key: "bands",
                label: "Bands",
                render: (n) => unique(n.members.map((m) => bandLabel[m.band] ?? m.band)) || "—",
              },
              { key: "aps", label: "Access points", render: (n) => n.members.length },
              {
                key: "security",
                label: "Security",
                render: (n) =>
                  unique(
                    n.members.map((m) => securityLabel[m.encryption] ?? (m.encryption || "open")),
                  ) || "—",
              },
              {
                key: "status",
                label: "Status",
                render: (n) =>
                  n.uniform ? (
                    <StatusPill tone="ok">Same everywhere</StatusPill>
                  ) : (
                    <a
                      className="ui-card-link"
                      aria-label={"Review the differences for " + n.ssid}
                      href="/wifi?tab=roaming"
                      onClick={(e) => {
                        if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                        e.preventDefault();
                        onOpenRoaming();
                      }}
                    >
                      Differs · review
                    </a>
                  ),
              },
            ]}
          />
        </>
      )}
    </Card>
  );
}
