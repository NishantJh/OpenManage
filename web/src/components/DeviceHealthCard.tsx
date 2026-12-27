import { Stethoscope } from "lucide-react";
import type { HealthDetail, MonitoringCheck } from "../types";
import { healthNumbers, tempWarnC } from "./deviceHealth";
import { Button, Card, timeAgo } from "./ui";

const show = (value: number | null) => (value === null ? "—" : value + "%");

// The device Health card: three numbers from the last health check this session, plus the stored
// check history count. The processor, memory and storage values are not yet exposed by the store
// API; until a check runs the tiles stay empty instead of showing made-up numbers.
export default function DeviceHealthCard({
  checks,
  detail,
  busy,
  onRun,
}: {
  checks: MonitoringCheck[];
  detail?: HealthDetail | null;
  busy: boolean;
  onRun: () => void;
}) {
  const numbers = healthNumbers(detail);
  const passed = checks.filter((c) => c.status === "online").length;
  return (
    <Card
      icon={<Stethoscope size={16} />}
      tone="teal"
      title="Health"
      subtitle={detail ? "From the last read." : "Run a check to read this device."}
    >
      <div className={"ui-health-grid" + (numbers.temperature !== null ? " ui-health-grid-4" : "")}>
        {(
          [
            ["Processor", numbers.processor],
            ["Memory", numbers.memory],
            ["Storage", numbers.storage],
          ] as const
        ).map(([label, value]) => (
          <div className="ui-health-tile" key={label}>
            <b className="num">{show(value)}</b>
            <small>{label}</small>
          </div>
        ))}
        {numbers.temperature !== null && (
          <div
            className={
              "ui-health-tile" +
              (numbers.temperature >= tempWarnC(detail?.temperature_limit_c)
                ? " ui-health-hot"
                : "")
            }
          >
            <b className="num">{numbers.temperature} °C</b>
            <small>Temperature</small>
          </div>
        )}
      </div>
      <div className="ui-health-foot">
        <span>{checks.length ? "Checks, last 24 hours" : "No checks recorded yet."}</span>
        {checks.length > 0 && (
          <b>
            {passed} of {checks.length} passed
          </b>
        )}
      </div>
      {!detail && (
        <p className="ui-health-hint">
          Processor, memory and storage appear after a check.{" "}
          {checks.length > 0 && <span>Last check {timeAgo(checks[0].finished_at)}. </span>}
          <Button size="sm" busy={busy} disabled={busy} onClick={onRun}>
            Run check
          </Button>
        </p>
      )}
      {detail && checks.length > 0 && (
        <p className="muted ui-health-hint">Last check {timeAgo(checks[0].finished_at)}.</p>
      )}
    </Card>
  );
}
