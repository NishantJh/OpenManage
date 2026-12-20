import type {
  Role,
  UsageFlowCountry,
  UsageFlowDevice,
  UsageFlowTop,
  UsageFlowsView,
} from "../types";
import { timeAgo } from "./ui/time";

export type LiveConnectionsState =
  | { phase: "idle" }
  | { phase: "loading"; previous: UsageFlowsView | null }
  | { phase: "ready"; data: UsageFlowsView }
  | { phase: "error"; message: string; previous: UsageFlowsView | null };

export type LiveConnectionsViewKind = "unavailable" | "empty" | "accounting_off" | "normal";

export function liveConnectionsVisible(role: Role, enabled?: boolean): boolean {
  return role === "admin" && enabled === true;
}

export function liveConnectionsViewKind(data: UsageFlowsView): LiveConnectionsViewKind {
  if (!data.available) return "unavailable";
  if ((data.devices ?? []).length === 0) return "empty";
  if (!data.accounting) return "accounting_off";
  return "normal";
}

export function liveFlowDeviceKey(device: UsageFlowDevice, index: number): string {
  return device.ip || `${device.name}-${index}`;
}

export function formatConnectionCount(count: number): string {
  const safe = Math.max(0, Math.floor(Number.isFinite(count) ? count : 0));
  return safe === 1 ? "1 connection" : `${safe} connections`;
}

export function formatFlowService(flow: UsageFlowTop): string {
  const service = flow.service?.trim() ?? "";
  if (service) return flow.port > 0 ? `${service} (${flow.port})` : service;
  if (flow.port > 0) return `Port ${flow.port}`;
  return "—";
}

export function formatFlowReadTime(iso?: string, now = Date.now()): string {
  if (!iso) return "";
  const ts = Date.parse(iso);
  if (!Number.isFinite(ts) || ts <= 0) return "";
  return timeAgo(iso, now);
}

export function hasOffloadedFlows(device: UsageFlowDevice): boolean {
  return (device.top ?? []).some((t) => t.offloaded);
}

export function anyOffloadedFlows(devices: UsageFlowDevice[]): boolean {
  return devices.some(hasOffloadedFlows);
}

export function toggleExpandedDevice(expanded: ReadonlySet<string>, key: string): Set<string> {
  const next = new Set(expanded);
  if (next.has(key)) next.delete(key);
  else next.add(key);
  return next;
}

// flowCountries returns the country summary for the map. The server sends it; older
// servers without the field fall back to grouping the top rows here.
export function flowCountries(data: UsageFlowsView): UsageFlowCountry[] {
  if (data.countries && data.countries.length > 0) return data.countries;
  const byCode = new Map<string, UsageFlowCountry>();
  for (const dev of data.devices ?? []) {
    for (const t of dev.top ?? []) {
      if (!t.country_code) continue;
      const cur = byCode.get(t.country_code) ?? {
        code: t.country_code,
        name: t.country_name ?? t.country_code,
        lat: t.country_lat ?? 0,
        lon: t.country_lon ?? 0,
        connections: 0,
        up_bytes: 0,
        down_bytes: 0,
        devices: [],
      };
      cur.connections += Math.max(1, t.count ?? 1);
      cur.up_bytes += Math.max(0, t.up_bytes);
      cur.down_bytes += Math.max(0, t.down_bytes);
      if (dev.name && !cur.devices?.includes(dev.name)) {
        cur.devices = [...(cur.devices ?? []), dev.name];
      }
      byCode.set(t.country_code, cur);
    }
  }
  return [...byCode.values()].sort(
    (a, b) =>
      b.connections - a.connections ||
      b.down_bytes + b.up_bytes - (a.down_bytes + a.up_bytes) ||
      a.name.localeCompare(b.name),
  );
}

export async function fetchLiveFlows(
  fetcher: () => Promise<UsageFlowsView>,
  previous: UsageFlowsView | null = null,
): Promise<LiveConnectionsState> {
  try {
    const data = await fetcher();
    return { phase: "ready", data };
  } catch (e) {
    const message =
      e instanceof Error && e.message.trim() ? e.message : "Could not read live connections";
    return { phase: "error", message, previous };
  }
}
