import type { ChannelCongestionRadio } from "../types";
import { bandLabels, radioInsights, radioSummary } from "./channelCongestionModel";

// A compact spectrum strip under the channel lanes: the gradient shows the clear-to-crowded
// scale, and markers call out the busiest, clearest and current channels.
export default function ChannelCongestionSpectrum({
  deviceName,
  radio,
}: {
  deviceName: string;
  radio: ChannelCongestionRadio;
}) {
  const channels = radio.channels;
  if (!channels.length) return null;
  const n = channels.length;
  const insights = radioInsights(radio);
  const position = (channel: number) => {
    const i = channels.findIndex((b) => b.channel === channel);
    if (i < 0) return 0;
    return n === 1 ? 50 : (i / (n - 1)) * 100;
  };
  const band = bandLabels[radio.band] ?? radio.band;
  const aria = `${deviceName}, ${band}: ${radioSummary(radio)}`;
  return (
    <div className="cc-spectrum-wrap">
      <div className="cc-spectrum" role="img" aria-label={aria}>
        <svg
          className="cc-spectrum-marks"
          viewBox="0 0 100 24"
          preserveAspectRatio="none"
          aria-hidden="true"
        >
          {insights.busiest && (
            <line
              className="cc-spectrum-busiest"
              x1={position(insights.busiest.channel)}
              y1="5"
              x2={position(insights.busiest.channel)}
              y2="19"
            />
          )}
          {insights.clearest && (
            <line
              className="cc-spectrum-clearest"
              x1={position(insights.clearest.channel)}
              y1="5"
              x2={position(insights.clearest.channel)}
              y2="19"
            />
          )}
          {insights.current && (
            <line
              className="cc-spectrum-current"
              x1={position(insights.current.channel)}
              y1="1"
              x2={position(insights.current.channel)}
              y2="23"
            />
          )}
        </svg>
      </div>
      <div className="cc-spectrum-labels" aria-hidden="true">
        <span>Clear</span>
        <span>Busy</span>
        <span>Crowded</span>
      </div>
    </div>
  );
}
