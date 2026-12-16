import { useState } from "react";
import { AudioLines, Radio } from "lucide-react";
import type {
  ChannelCongestionBar,
  ChannelCongestionDevice,
  ChannelCongestionRadio,
} from "../types";
import { navigate } from "../nav";
import ChannelCongestionSpectrum from "./ChannelCongestionSpectrum";
import {
  bandLabels,
  channelBarTitle,
  channelPercent,
  channelTone,
  primaryRadio,
  radioInsights,
  radioSourceNote,
} from "./channelCongestionModel";
import { useChannelCongestion } from "./useChannelCongestion";
import {
  Button,
  Callout,
  Card,
  EmptyState,
  RefreshButton,
  Skeleton,
  shortTime,
  timeAgo,
} from "./ui";

function ChannelLane({ bar }: { bar: ChannelCongestionBar }) {
  const busy = channelPercent(bar.busy);
  const tone = busy <= 0 ? "zero" : channelTone(busy);
  const height = busy <= 0 ? 8 : Math.min(86, Math.max(10, busy));
  return (
    <div
      className={`cc-lane cc-lane-${tone}${bar.current ? " is-current" : ""}${bar.measured ? "" : " is-estimated"}`}
      role="listitem"
      title={channelBarTitle(bar)}
      aria-label={channelBarTitle(bar)}
    >
      <span className="cc-lane-ch">{bar.channel}</span>
      {bar.current && <span className="cc-lane-current">Current</span>}
      <svg
        className="cc-lane-fill"
        viewBox="0 0 100 100"
        preserveAspectRatio="none"
        aria-hidden="true"
      >
        <rect className="cc-lane-fill-rect" x="0" y={100 - height} width="100" height={height} />
      </svg>
      <span className="cc-lane-pct">{busy}%</span>
    </div>
  );
}

function RadioSection({
  deviceName,
  radio,
}: {
  deviceName: string;
  radio: ChannelCongestionRadio;
}) {
  const current = radio.channels.filter((b) => b.current).map((b) => b.channel);
  const band = bandLabels[radio.band] ?? radio.band;
  return (
    <section className="cc-band" aria-label={`${band} channel congestion`}>
      <div className="cc-band-head">
        <div className="cc-band-title">
          <b>{band}</b>
          <span className="cc-source-tag">{radioSourceNote(radio)}</span>
        </div>
        {current.length > 0 && (
          <span className="cc-current-note">Channel {current.join(", ")} (current)</span>
        )}
      </div>
      <div className="cc-lanes" role="list" aria-label={`${deviceName} ${band} channel congestion`}>
        {radio.channels.map((bar) => (
          <ChannelLane key={bar.channel} bar={bar} />
        ))}
      </div>
      <ChannelCongestionSpectrum deviceName={deviceName} radio={radio} />
    </section>
  );
}

function InsightCard({
  label,
  value,
  detail,
  tone,
}: {
  label: string;
  value: string;
  detail: string;
  tone: "busy" | "clear" | "current";
}) {
  return (
    <div className={`cc-insight cc-insight-${tone}`}>
      <span className="cc-insight-label">{label}</span>
      <b>{value}</b>
      <small>{detail}</small>
    </div>
  );
}

function DeviceSummary({ device }: { device: ChannelCongestionDevice }) {
  const radio = primaryRadio(device);
  const insights = radio ? radioInsights(radio) : null;
  return (
    <div className="cc-summary">
      <div className="cc-summary-device">
        <b>{device.device_name}</b>
        {device.scanned_at && (
          <small title={shortTime(device.scanned_at)}>Scanned {timeAgo(device.scanned_at)}</small>
        )}
      </div>
      {insights?.busiest && (
        <span className="cc-pill cc-pill-busy">
          Busiest {insights.busiest.channel} · {channelPercent(insights.busiest.busy)}%
        </span>
      )}
      {insights?.clearest && (
        <span className="cc-pill cc-pill-clear">
          Clearest {insights.clearest.channel} · {channelPercent(insights.clearest.busy)}%
        </span>
      )}
      {insights?.current && (
        <span className="cc-pill cc-pill-current">Current {insights.current.channel}</span>
      )}
    </div>
  );
}

function InsightPanel({ device }: { device: ChannelCongestionDevice }) {
  const radio = primaryRadio(device);
  const insights = radio ? radioInsights(radio) : null;
  const band = radio ? (bandLabels[radio.band] ?? radio.band) : "";
  return (
    <aside className="cc-side" aria-label="Channel congestion insights">
      {insights?.busiest && (
        <InsightCard
          label="Busiest channel"
          value={`Channel ${insights.busiest.channel} · ${channelPercent(insights.busiest.busy)}%`}
          detail={`${channelTone(insights.busiest.busy) === "crowded" ? "Crowded" : channelTone(insights.busiest.busy) === "busy" ? "Busy" : "Clear"}${insights.busiest.neighbours ? ` · ${insights.busiest.neighbours} nearby ${insights.busiest.neighbours === 1 ? "network" : "networks"}` : ""}`}
          tone="busy"
        />
      )}
      {insights?.clearest && (
        <InsightCard
          label="Clearest channel"
          value={`Channel ${insights.clearest.channel} · ${channelPercent(insights.clearest.busy)}%`}
          detail={
            insights.clearest.busy < 30
              ? "Clear · good candidate"
              : "Least busy channel in this scan"
          }
          tone="clear"
        />
      )}
      {insights?.current && (
        <InsightCard
          label="Current channel"
          value={`Channel ${insights.current.channel}`}
          detail={`${device.device_name} · ${band}`}
          tone="current"
        />
      )}
      <div className="cc-legend" aria-label="Legend">
        <span>
          <i className="cc-swatch cc-swatch-clear" />
          Clear &lt; 30%
        </span>
        <span>
          <i className="cc-swatch cc-swatch-busy" />
          Busy 30–59%
        </span>
        <span>
          <i className="cc-swatch cc-swatch-crowded" />
          Crowded 60%+
        </span>
        <span>
          <i className="cc-swatch cc-swatch-current" />
          Current channel
        </span>
        <span>
          <i className="cc-swatch cc-swatch-estimated" />
          Estimated from nearby networks
        </span>
      </div>
    </aside>
  );
}

// Wi-Fi > Channels: how busy each channel is around each Wi-Fi device, from stored channel
// scans. Read-only: no device is contacted here.
export default function ChannelCongestion({ refreshTick = 0 }: { refreshTick?: number }) {
  const { report, loading, error, reload } = useChannelCongestion(refreshTick);
  const [selectedId, setSelectedId] = useState("");
  const devices = report?.devices ?? [];
  const selected = devices.find((d) => d.device_id === selectedId) ?? devices[0] ?? null;
  return (
    <Card
      className="cc-card"
      icon={<AudioLines size={16} />}
      tone="cyan"
      title="Channel congestion"
      subtitle="Air around you: how busy each channel is around each Wi-Fi device"
      action={<RefreshButton onRefresh={reload} disabled={loading} />}
    >
      {error && (
        <Callout tone="error" title="Could not load channel congestion">
          <p>{error}</p>
          <Button variant="secondary" size="sm" onClick={reload}>
            Try again
          </Button>
        </Callout>
      )}
      {loading && !report && <Skeleton rows={5} label="Loading channel congestion" />}
      {report && devices.length === 0 && (
        <EmptyState
          icon={<Radio size={20} />}
          tone="cyan"
          title="No Wi-Fi devices found yet."
          action={<Button onClick={() => navigate("/devices")}>Open Devices</Button>}
        />
      )}
      {report && selected && (
        <>
          <p className="cc-intro">
            Each tile is one channel. Fill height and colour show how busy it is with other
            networks; the outlined tile is the channel the device uses now. Measured busy time is
            used where the scan reported it; other channels are estimated from nearby networks.
          </p>
          <div className="cc-device-pills" role="group" aria-label="Wi-Fi device">
            {devices.map((device) => {
              const active = device.device_id === selected.device_id;
              return (
                <Button
                  key={device.device_id}
                  variant="secondary"
                  size="sm"
                  active={active}
                  ariaPressed={active}
                  className="cc-device-pill"
                  onClick={() => setSelectedId(device.device_id)}
                >
                  <span className="cc-device-pill-name">{device.device_name}</span>
                  {device.scanned_at && (
                    <small title={shortTime(device.scanned_at)}>{timeAgo(device.scanned_at)}</small>
                  )}
                </Button>
              );
            })}
          </div>
          <DeviceSummary device={selected} />
          {selected.radios.length === 0 ? (
            <p className="muted cc-no-scan">
              No channel scan has been recorded for this device yet. Scans run when Auto channel
              checks the radios.
            </p>
          ) : (
            <div className="cc-layout">
              <div className="cc-bands">
                {selected.radios.map((radio) => (
                  <RadioSection key={radio.band} deviceName={selected.device_name} radio={radio} />
                ))}
              </div>
              <InsightPanel device={selected} />
            </div>
          )}
        </>
      )}
    </Card>
  );
}
