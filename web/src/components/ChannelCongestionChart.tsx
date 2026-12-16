import type { ChannelCongestionRadio } from "../types";
import {
  bandLabels,
  channelBarTitle,
  channelTicks,
  channelTone,
  radioSummary,
} from "./channelCongestionModel";

const CHART_W = 560;
const CHART_H = 110;

// One band's channel congestion bars. Pure presentation: bars come from the server's stored
// scan; the summary and accessible labels name the busiest and clearest channels in words.
export default function ChannelCongestionChart({
  deviceName,
  radio,
  compact = false,
}: {
  deviceName: string;
  radio: ChannelCongestionRadio;
  compact?: boolean;
}) {
  const channels = radio.channels;
  if (!channels.length) return null;
  const n = channels.length;
  const slot = CHART_W / n;
  const barW = Math.max(2, slot * 0.66);
  const ticks = new Set(channelTicks[radio.band] ?? []);
  const band = bandLabels[radio.band] ?? radio.band;
  const summary = radioSummary(radio);
  const aria = `${deviceName}, ${band}: ${summary}`;
  return (
    <div className={`cc-chart${compact ? " cc-chart-compact" : ""}`}>
      <svg
        className="cc-chart-svg"
        viewBox={`0 0 ${CHART_W} ${CHART_H}`}
        preserveAspectRatio="none"
        role="img"
        aria-label={aria}
      >
        <title>{aria}</title>
        <line className="cc-baseline" x1="0" y1={CHART_H - 0.5} x2={CHART_W} y2={CHART_H - 0.5} />
        {channels.map((bar, i) => {
          const busy = Math.min(100, Math.max(0, Number.isFinite(bar.busy) ? bar.busy : 0));
          const h = busy <= 0 ? 3 : Math.max(5, (busy / 100) * (CHART_H - 8));
          const x = i * slot + (slot - barW) / 2;
          const tone = busy <= 0 ? "zero" : channelTone(busy);
          return (
            <rect
              key={bar.channel}
              className={`cc-bar cc-bar-${tone}${bar.current ? " is-current" : ""}`}
              x={x}
              y={CHART_H - h}
              width={barW}
              height={h}
              rx={Math.min(3, barW / 2)}
            >
              <title>{channelBarTitle(bar)}</title>
            </rect>
          );
        })}
      </svg>
      {!compact && (
        <div className="cc-axis" aria-hidden="true">
          {channels.map((bar) => (
            <span key={bar.channel}>{ticks.has(bar.channel) ? bar.channel : ""}</span>
          ))}
        </div>
      )}
    </div>
  );
}
