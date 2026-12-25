import { AlertTriangle, Info, RefreshCw } from "lucide-react";
import type { RoamingReport } from "../types";
import { Button, Callout, Checkbox, DataTable, Disclosure, StatusPill, shortTime } from "./ui";

const bandLabel: Record<string, string> = { "2g": "2.4 GHz", "5g": "5 GHz", "6g": "6 GHz" };

// What the user can actually do about each finding. The check is read-only and the
// roaming profile is the supported way to align the radios; "differs" is not an error.
const fixHint: Record<string, string> = {
  disabled:
    "If this is intentional, turn the network off on the same band on the other access points too; otherwise enable it on this radio.",
  mobility_domain_differs:
    "Use the roaming profile in this tab to set one mobility domain for this network on every access point.",
  fast_roaming_mixed:
    "Use the roaming profile to turn 802.11r on everywhere (or off everywhere) for this network.",
  encryption_differs: "Use the same security mode on every radio for this SSID.",
  passphrase_differs:
    "Set the same passphrase on every radio for this SSID (the roaming profile leaves it untouched).",
  neighbor_reports_mixed:
    "Use the roaming profile to turn 802.11k on everywhere or off everywhere.",
  neighbor_sync_missing:
    "Install 802.11k neighbour report sync (nrsyncd) on these access points so clients receive accurate neighbour lists.",
  bss_transition_mixed: "Use the roaming profile to turn 802.11v on everywhere or off everywhere.",
  missing_on_device: "Enable the network on that device if it should serve it.",
  band_missing:
    "If this is intentional, disable the SSID on that band on the other access points too; otherwise enable it on the missing band.",
};

// Read-only roaming check. The report is loaded once by the Wi-Fi page so the Networks
// and Roaming tabs agree; "Check again" reads the live wireless configuration from every
// device, so it reflects a network changed since the last snapshot. Nothing is stored.
export default function WifiRoaming({
  report,
  error,
  loading,
  onRefresh,
  onExclude,
}: {
  report: RoamingReport | null;
  error: string;
  loading: boolean;
  onRefresh: () => void;
  onExclude: (ssid: string, excluded: boolean) => void;
}) {
  const stale = (report?.stale_devices ?? []).map((s) =>
    s.captured_at
      ? s.device_name + " (snapshot " + shortTime(s.captured_at) + ")"
      : s.device_name + " (no snapshot)",
  );
  return (
    <div className="table-card wifi-roaming">
      <div className="table-meta">
        <span>
          {report?.live ? (
            <>
              Read live from {report.live_devices} device{report.live_devices === 1 ? "" : "s"} at{" "}
              {report.checked_at ? shortTime(report.checked_at) : "just now"}; nothing was saved.
            </>
          ) : (
            <>
              Uses each device's latest saved snapshot
              {report?.oldest_snapshot_at && (
                <>, the oldest from {shortTime(report.oldest_snapshot_at)}</>
              )}
            </>
          )}
        </span>
        <Button busy={loading} variant="secondary" onClick={onRefresh} disabled={loading}>
          <RefreshCw size={14} /> {loading ? "Checking…" : "Check again"}
        </Button>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {report?.live && stale.length > 0 ? (
        <Callout tone="info" icon={<Info size={14} />}>
          Could not read live: {stale.join(", ")}. Using the last saved snapshot where one exists.
        </Callout>
      ) : null}
      {report && (report.networks ?? []).length === 0 && !loading && (
        <Callout tone="info">
          No Wi-Fi networks found yet.{" "}
          {report.live
            ? "The devices returned no Wi-Fi configuration."
            : "Take a snapshot of each access point first."}
        </Callout>
      )}
      {report && (report.networks ?? []).length > 0 && (
        <p className="fp-note">
          Use "Never add roaming" on networks with older or smart-home devices that disconnect when
          roaming is enabled. Current Wi-Fi settings stay untouched and can be changed back anytime.
        </p>
      )}
      {(report?.networks ?? []).length > 0 && (
        <div className="roaming-net-grid">
          {(report?.networks ?? []).map((n) => (
            <article className="roaming-net-card" key={n.ssid}>
              <div className="roaming-head">
                <b>{n.ssid}</b>
                {n.excluded ? (
                  <StatusPill tone="mute">Roaming not added</StatusPill>
                ) : n.uniform ? (
                  <StatusPill tone="ok">Same everywhere</StatusPill>
                ) : (
                  <StatusPill tone="warn">Differs</StatusPill>
                )}
              </div>
              <Checkbox
                checked={!!n.excluded}
                onChange={(next) => onExclude(n.ssid, next)}
                disabled={loading}
                label={`Never add roaming to ${n.ssid}`}
              />
              {(n.issues ?? []).map((i) => (
                <Callout
                  key={i.code}
                  tone={i.level === "problem" ? "error" : "info"}
                  icon={i.level === "problem" ? <AlertTriangle size={14} /> : <Info size={14} />}
                >
                  {i.text}
                  {fixHint[i.code] && (
                    <small className="field-help">
                      <b>What to do:</b> {fixHint[i.code]}
                    </small>
                  )}
                </Callout>
              ))}
              <div className="roaming-card-foot">
                <Disclosure
                  title={`Per-access-point details for ${n.ssid} (advanced)`}
                  count={(n.members ?? []).length}
                >
                  <DataTable
                    ariaLabel={`Access points serving ${n.ssid}`}
                    rowKey={(m) => `${m.device_name}-${m.band}-${m.encryption}`}
                    rows={n.members ?? []}
                    columns={[
                      { key: "ap", label: "Access point", render: (m) => <b>{m.device_name}</b> },
                      {
                        key: "band",
                        label: "Band",
                        render: (m) => (m.band ? (bandLabel[m.band] ?? m.band) : "—"),
                      },
                      {
                        key: "sec",
                        label: "Security",
                        render: (m) => m.encryption || "open",
                      },
                      {
                        key: "r",
                        label: "802.11r",
                        render: (m) => (
                          <StatusPill tone={m.fast_roaming ? "ok" : "mute"} dot={false}>
                            {m.fast_roaming ? "On" : "Off"}
                          </StatusPill>
                        ),
                      },
                    ]}
                  />
                </Disclosure>
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
