import { Info } from "lucide-react";
import { navigate } from "../nav";
import { Button, Callout, Drawer, StatusPill } from "./ui";
import { formatScoreValue, wifiQualityParts, type WifiQualitySummary } from "./wifiQuality";

function dayLabel(day: string): string {
  const d = new Date(day);
  if (Number.isNaN(d.getTime())) return day;
  return d.toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

export default function WifiQualityDrawer({
  summary,
  onClose,
}: {
  summary: WifiQualitySummary;
  onClose: () => void;
}) {
  const parts = wifiQualityParts(summary.latest);
  const windowLabel = summary.windowDays || 14;
  return (
    <Drawer
      title="Wi-Fi quality"
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          onClick={() => {
            onClose();
            navigate("/wifi");
          }}
        >
          Open Wi-Fi page
        </Button>
      }
    >
      <div className="wifi-quality-drawer">
        <div className="wifi-quality-summary">
          <StatusPill tone={summary.tone}>Wi-Fi: {summary.label}</StatusPill>
          {summary.quality !== null && (
            <span className="wifi-quality-score num">
              {formatScoreValue(summary.quality)} / 100
            </span>
          )}
        </div>
        <div className="wifi-quality-window">
          Last {windowLabel} days · latest day {dayLabel(summary.day)} ·{" "}
          {Math.round(summary.clientHours)} client-hours
        </div>
        {summary.cause && <p className="wifi-quality-cause">{summary.cause}</p>}
        {summary.partial && (
          <Callout tone="info" icon={<Info size={15} />}>
            Based on coverage and stability — speed and retries need station stats from iw.
          </Callout>
        )}
        <div className="wifi-quality-parts">
          {parts.map((part) => (
            <div className="wifi-quality-part" key={part.key}>
              <div className="wifi-quality-part-head">
                <b>{part.label}</b>
                <span className="wifi-quality-part-val num">
                  {part.score !== null ? `${formatScoreValue(part.score)} / 100` : "No data"}
                </span>
              </div>
              <div className="wifi-quality-part-meta">{part.detail}</div>
            </div>
          ))}
        </div>
      </div>
    </Drawer>
  );
}
