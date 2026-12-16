import { AudioLines } from "lucide-react";
import type { ChannelCongestionDevice } from "../types";
import { navigate } from "../nav";
import ChannelCongestionChart from "./ChannelCongestionChart";
import { bandLabels, radioSummary } from "./channelCongestionModel";
import { useChannelCongestion } from "./useChannelCongestion";
import { Button, Callout, Card, Skeleton } from "./ui";

function previewRadio(device: ChannelCongestionDevice) {
  return (
    device.radios.find((r) => r.band === "5g") ??
    device.radios.find((r) => r.band === "6g") ??
    device.radios[0]
  );
}

// Networks tab, right column: a compact congestion preview per Wi-Fi device. Full per-band
// charts are on Wi-Fi > Channels.
export default function AirAroundYou({ refreshTick = 0 }: { refreshTick?: number }) {
  const { report, loading, error, reload } = useChannelCongestion(refreshTick);
  const rows = (report?.devices ?? [])
    .map((device) => ({ device, radio: previewRadio(device) }))
    .filter((row) => row.radio && row.radio.channels.length > 0);
  return (
    <Card
      icon={<AudioLines size={16} />}
      tone="cyan"
      title="Air around you"
      subtitle="How crowded the channels are"
    >
      {error && (
        <Callout tone="error">
          {error}{" "}
          <Button variant="link" size="sm" onClick={reload}>
            Try again
          </Button>
        </Callout>
      )}
      {loading && !report && <Skeleton rows={2} label="Loading channel congestion" />}
      {report && rows.length === 0 && (
        <p className="muted">
          No channel scans yet. Scans run when Auto channel checks the radios.
        </p>
      )}
      {rows.length > 0 && (
        <aside className="ar-list" aria-label="Channel congestion by device">
          {rows.map(({ device, radio }) => (
            <div className="ar-device" key={device.device_id}>
              <div className="ar-device-head">
                <b>{device.device_name}</b>
                <small className="muted">
                  {bandLabels[radio!.band] ?? radio!.band} · {radioSummary(radio!)}
                </small>
              </div>
              <ChannelCongestionChart deviceName={device.device_name} radio={radio!} compact />
            </div>
          ))}
        </aside>
      )}
      <div className="ar-foot">
        <Button onClick={() => navigate("/wifi?tab=channels")}>Open channels</Button>
      </div>
    </Card>
  );
}
