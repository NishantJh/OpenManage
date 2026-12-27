import type { HealthDetail } from "../types";
import { timeAgo } from "./ui/time";

// The three numbers on the device Health card. Processor comes from the 1 minute load average
// over the core count, memory from /proc/meminfo and storage from the flash overlay (falling back
// to /tmp when a device reports no overlay).
export type HealthNumbers = {
  processor: number | null;
  memory: number | null;
  storage: number | null;
  // Hottest sensor in °C, or null when the device reports none (no thermal zone or hwmon sensor).
  temperature: number | null;
};

const percent = (value: number | undefined) =>
  value === undefined || !Number.isFinite(value)
    ? null
    : Math.min(100, Math.max(0, Math.round(value)));

// newestReadAt is the newest of the poll time and the settings read time.
export function newestReadAt(lastSeenAt: string, readAt?: string | null): string {
  const last = new Date(lastSeenAt).getTime();
  const read = readAt ? new Date(readAt).getTime() : NaN;
  return Number.isFinite(read) && (!Number.isFinite(last) || read > last) ? readAt! : lastSeenAt;
}

// deviceReadText is the device header line. An online device says when it was last read, never
// a stale "Last seen"; an offline device says when it was last seen.
export function deviceReadText({
  status,
  lastSeenAt,
  readAt,
  now = Date.now(),
}: {
  status: string;
  lastSeenAt: string;
  readAt?: string | null;
  now?: number;
}): string {
  if (status === "offline") return "Last seen " + timeAgo(lastSeenAt, now);
  const updated = "Updated " + timeAgo(newestReadAt(lastSeenAt, readAt), now);
  // Degraded is stored without a reason: say what it means and where to look.
  if (status === "degraded")
    return (
      updated +
      " · the device answers, but OpenManage could not sign in or read all of it. Run a check for details."
    );
  return updated;
}

export function healthNumbers(detail?: HealthDetail | null): HealthNumbers {
  const cores = detail?.cpus ?? 0;
  const load = detail?.load?.[0];
  return {
    processor: load !== undefined && cores > 0 ? percent((load / cores) * 100) : null,
    memory: detail?.mem_total_kb ? percent(detail.mem_used_percent) : null,
    storage: percent(detail?.overlay?.used_percent ?? detail?.tmp?.used_percent),
    temperature:
      detail?.temperature_c !== undefined && Number.isFinite(detail.temperature_c)
        ? Math.round(detail.temperature_c)
        : null,
  };
}

// tempWarnC is the temperature shown red. It matches tempWarnC in device_health_detail.go: 80 °C,
// or 10 °C under the sensor's own hot/critical limit when that is lower.
export function tempWarnC(limit?: number): number {
  return limit !== undefined && Number.isFinite(limit) && limit - 10 < 80 ? limit - 10 : 80;
}
