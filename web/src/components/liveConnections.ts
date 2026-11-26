import type { Role, UsageFlowDevice, UsageFlowTop, UsageFlowsView } from "../types";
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
