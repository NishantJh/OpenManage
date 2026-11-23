import type { HealthDetail } from "../types";

// The three numbers on the device Health card. Processor comes from the 1 minute load average
// over the core count, memory from /proc/meminfo and storage from the flash overlay (falling back
// to /tmp when a device reports no overlay).
export type HealthNumbers = {
  processor: number | null;
  memory: number | null;
  storage: number | null;
};

const percent = (value: number | undefined) =>
  value === undefined || !Number.isFinite(value)
    ? null
    : Math.min(100, Math.max(0, Math.round(value)));

export function healthNumbers(detail?: HealthDetail | null): HealthNumbers {
  const cores = detail?.cpus ?? 0;
  const load = detail?.load?.[0];
  return {
    processor: load !== undefined && cores > 0 ? percent((load / cores) * 100) : null,
    memory: detail?.mem_total_kb ? percent(detail.mem_used_percent) : null,
    storage: percent(detail?.overlay?.used_percent ?? detail?.tmp?.used_percent),
  };
}
