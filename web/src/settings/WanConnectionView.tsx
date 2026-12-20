import { AlertTriangle, CheckCircle2, Clock, Globe, Link, RefreshCw } from "lucide-react";
import type { Device, DeviceSettings } from "../types";
import { Card, RefreshButton, StatusPill, shortTime, timeAgo } from "../components/ui";
import { wanSummary } from "./SimpleNetworkCards";

// Connection focus view (Internet > Connection, Option C): a status summary beside the
// connection details, then three small facts. The editable WAN fields render below this view.
export default function WanConnectionView({
  settings,
  device,
  onReload,
  reloading,
  busy,
}: {
  settings: DeviceSettings;
  device: Device;
  onReload: () => void | Promise<void>;
  reloading?: boolean;
  busy?: boolean;
}) {
  const wan = wanSummary(settings);
  const online = device.status === "online";
  const statusLabel = online ? "Connected" : device.status === "offline" ? "Offline" : "Unknown";
  const statusTone = online ? "ok" : device.status === "offline" ? "bad" : "mute";
  const address = wan?.ipaddr || (wan ? "Assigned by provider" : "Not configured");
  const lastSeen = device.last_seen_at ? timeAgo(device.last_seen_at) : "Never";
  const drift = device.config_drift ? "Changed outside" : "In sync";

  return (
    <div className="ui-page-stack wan-focus">
      <div className="ui-grid-2 wan-focus-grid">
        <Card
          className="wan-status-card"
          icon={<Globe size={17} aria-hidden="true" />}
          tone="indigo"
          title="Connection status"
          subtitle={wan ? `Interface ${wan.section}` : "No internet-facing interface"}
          action={
            <RefreshButton onRefresh={onReload} label="Reload" disabled={reloading || busy} />
          }
        >
          <div className="wan-status-pill">
            <StatusPill tone={statusTone}>{statusLabel}</StatusPill>
          </div>
          <div className="wan-status-address">
            <span className="wan-status-label">WAN address</span>
            <b className="wan-status-value">{address}</b>
          </div>
          <div className="wan-status-meta">
            <span>Last seen {lastSeen}</span>
            <span aria-hidden="true">·</span>
            <span>{drift}</span>
          </div>
        </Card>
        <Card
          className="wan-details-card"
          icon={<Link size={17} aria-hidden="true" />}
          tone="violet"
          title="Connection details"
          subtitle="Login and address from the device."
        >
          <div className="settings-summary-row">
            <span>Type</span>
            <b>{wan?.protoLabel ?? "Not configured"}</b>
          </div>
          {wan?.username && (
            <div className="settings-summary-row">
              <span>Login name</span>
              <b>{wan.username}</b>
            </div>
          )}
          <div className="settings-summary-row">
            <span>Address</span>
            <b>{wan?.ipaddr || "Assigned by provider"}</b>
          </div>
          {wan?.dns && (
            <div className="settings-summary-row">
              <span>Provider DNS</span>
              <b>{wan.dns}</b>
            </div>
          )}
        </Card>
      </div>
      <div className="ui-grid wan-info-grid">
        <div className="wan-info-tile">
          <span className="ui-tile ui-tile-green">
            <Clock size={17} aria-hidden="true" />
          </span>
          <div>
            <b>{lastSeen}</b>
            <small>Last seen</small>
          </div>
        </div>
        <div className="wan-info-tile">
          <span className="ui-tile ui-tile-blue">
            <RefreshCw size={17} aria-hidden="true" />
          </span>
          <div>
            <b>{shortTime(settings.read_at)}</b>
            <small>Last read</small>
          </div>
        </div>
        <div className="wan-info-tile">
          <span className={`ui-tile ${device.config_drift ? "ui-tile-amber" : "ui-tile-green"}`}>
            {device.config_drift ? (
              <AlertTriangle size={17} aria-hidden="true" />
            ) : (
              <CheckCircle2 size={17} aria-hidden="true" />
            )}
          </span>
          <div>
            <b>{drift}</b>
            <small>Config drift</small>
          </div>
        </div>
      </div>
    </div>
  );
}
