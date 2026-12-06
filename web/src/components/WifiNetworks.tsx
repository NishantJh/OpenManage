import { useEffect, useState } from "react";
import { Clock, Cpu, KeyRound, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import StateFreshness from "./StateFreshness";
import WifiPassphraseCard from "./WifiPassphraseCard";
import WifiScheduleDrawer from "./WifiScheduleDrawer";
import SmartHomeNetworkDrawer from "./SmartHomeNetworkDrawer";
import { roamingStatus } from "./wifiRoamingStatus";
import type { Device, RoamingNetwork, RoamingReport, WifiSchedule } from "../types";
import {
  Button,
  Callout,
  Card,
  Chevron,
  DataTable,
  EmptyState,
  RefreshButton,
  StatusPill,
} from "./ui";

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
  schedule,
  isAdmin,
  devices,
  onOpenRoaming,
  onOpenSchedule,
  onChanged,
}: {
  n: RoamingNetwork;
  schedule: WifiSchedule | null;
  isAdmin: boolean;
  devices: Device[];
  onOpenRoaming: () => void;
  onOpenSchedule: (ssid: string) => void;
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
  const pausedActive = Boolean(
    schedule?.paused_until && new Date(schedule.paused_until).getTime() > Date.now(),
  );
  const schedActive = Boolean(
    schedule && (pausedActive || (schedule.enabled && schedule.windows.length > 0)),
  );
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
            variant="secondary"
            icon={<Clock size={14} />}
            onClick={() => onOpenSchedule(n.ssid)}
          >
            On-times
          </Button>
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
        <div className="wifi-net-chips">
          <StatusPill tone={status.tone}>{status.label}</StatusPill>
          {schedActive && schedule && (
            <StatusPill tone={pausedActive ? "warn" : "info"} dot={false}>
              {schedule.summary}
            </StatusPill>
          )}
        </div>
        <Button
          variant="link"
          linkTone="inherit"
          ariaExpanded={detailsOpen}
          onClick={() => setDetailsOpen((o) => !o)}
        >
          Details <Chevron open={detailsOpen} />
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
              {
                key: "ap",
                label: "Access point",
                className: "ui-table-name",
                render: (m) => <b>{m.device_name}</b>,
              },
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
      {passOpen && (
        <WifiPassphraseCard bare ssid={n.ssid} devices={devices} onChanged={onChanged} />
      )}
    </Card>
  );
}

// The Networks tab: one card per SSID from the saved snapshots (UX7). Each card carries its
// own Password, On-times/Pause, and Details actions plus guided Smart-home network creation.
// "Show QR" is only on the Guest Wi-Fi page: main-network passphrases are never stored, so a
// QR cannot be built here.
export default function WifiNetworks({
  isAdmin,
  devices,
  report,
  loading,
  error,
  onRefresh,
  onOpenRoaming,
  onChanged,
}: {
  isAdmin: boolean;
  devices: Device[];
  report: RoamingReport | null;
  loading: boolean;
  error: string;
  onRefresh: () => void;
  onOpenRoaming: () => void;
  onChanged: () => void;
}) {
  const rows = report?.networks ?? [];
  const [schedules, setSchedules] = useState<WifiSchedule[]>([]);
  const [schedSSID, setSchedSSID] = useState<string | null>(null);
  const [smartOpen, setSmartOpen] = useState(false);

  async function loadSchedules() {
    try {
      setSchedules(
        await apiJSON<WifiSchedule[]>(
          "/api/wifi/schedules",
          "GET",
          undefined,
          "Could not load Wi-Fi schedules",
        ),
      );
    } catch {
      /* schedules are optional per SSID */
    }
  }

  useEffect(() => {
    if (isAdmin) void loadSchedules();
  }, [isAdmin]);

  if (!isAdmin)
    return (
      <Card icon={<Wifi size={16} />} tone="violet" title="Your Wi-Fi networks">
        <p className="muted">Wi-Fi networks are visible to administrators.</p>
      </Card>
    );

  const bySSID = new Map(schedules.map((s) => [s.ssid, s]));
  return (
    <div className="wifi-nets">
      <div className="wifi-nets-head">
        <StateFreshness />
        <div className="tools">
          <Button variant="secondary" icon={<Cpu size={14} />} onClick={() => setSmartOpen(true)}>
            Add smart-home network
          </Button>
          <RefreshButton readDevices onRefresh={onRefresh} disabled={loading} />
        </div>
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
          schedule={bySSID.get(n.ssid) ?? null}
          isAdmin={isAdmin}
          devices={devices}
          onOpenRoaming={onOpenRoaming}
          onOpenSchedule={setSchedSSID}
          onChanged={onChanged}
        />
      ))}
      {schedSSID && (
        <WifiScheduleDrawer
          ssid={schedSSID}
          initial={bySSID.get(schedSSID) ?? null}
          onClose={() => setSchedSSID(null)}
          onUpdated={(next) => {
            setSchedules((prev) => {
              const idx = prev.findIndex((x) => x.ssid === next.ssid);
              if (idx < 0) return [...prev, next];
              return prev.map((x, i) => (i === idx ? next : x));
            });
            onChanged();
          }}
        />
      )}
      {smartOpen && (
        <SmartHomeNetworkDrawer
          existingSSIDs={rows.map((r) => r.ssid)}
          onClose={() => setSmartOpen(false)}
          onCreated={() => {
            onChanged();
            onRefresh();
          }}
        />
      )}
    </div>
  );
}
