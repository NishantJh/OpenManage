import { apiFetch, apiJSON } from "../../api";
import type { Device, Role, ApSpeedLink, ApSpeedResult, ApSpeedState } from "../../types";

export const AP_SPEED_COPY = {
  title: "AP speed test",
  subtitle: "Test the speed between two devices",
  body: "Runs a short test between this device and another one, over the cable or the Wi-Fi link that joins them. It uses the whole link for about 20 seconds, so Wi-Fi clients on these devices may feel it slow down. Nobody is disconnected.",
  firstTime:
    "The first time, a small test tool (iperf3) is installed on each device that does not have it yet. You confirm each install.",
};

// Devices a test can pick: the other enrolled, online devices.
export function speedPeers(device: Device, devices: Device[]): Device[] {
  return devices.filter((d) => d.id !== device.id && d.has_key && d.status === "online");
}

export function canRunApSpeed(role: Role, device: Device, devices: Device[]): boolean {
  return (
    role === "admin" &&
    device.has_key &&
    device.status === "online" &&
    speedPeers(device, devices).length > 0
  );
}

export function linkLabel(link: ApSpeedLink): string {
  if (link === "wired") return "Cable";
  if (link === "wifi") return "Wi-Fi link";
  return "Link type not detected";
}

// Plain-words grade; the server verdict may carry a hint after a colon.
export function verdictTone(verdict: string): "ok" | "warn" | "bad" {
  const v = verdict.split(":")[0];
  if (v === "great" || v === "good") return "ok";
  if (v === "ok") return "warn";
  return "bad";
}
export function verdictText(verdict: string): string {
  const [word, hint] = verdict.split(":");
  const label = { great: "Great", good: "Good", ok: "OK", slow: "Slow" }[word as string] ?? "Done";
  return hint ? `${label}. ${hint.trim()[0]!.toUpperCase()}${hint.trim().slice(1)}.` : label;
}

export function mbps(n: number): string {
  return n >= 100 ? String(Math.round(n)) : n.toFixed(1);
}

export function newestFirst(results: ApSpeedResult[]): ApSpeedResult[] {
  return [...results].sort((a, b) => Date.parse(b.tested_at) - Date.parse(a.tested_at));
}

export class NeedsInstallError extends Error {
  needsInstall: string[];
  constructor(message: string, needsInstall: string[]) {
    super(message);
    this.needsInstall = needsInstall;
  }
}

export function fetchApSpeed(deviceId: string, signal?: AbortSignal): Promise<ApSpeedState> {
  return apiJSON<ApSpeedState>(
    `/api/devices/${encodeURIComponent(deviceId)}/ap-speed`,
    "GET",
    undefined,
    "Could not load speed test results",
    signal ? { signal } : undefined,
  );
}

export function postApSpeedInstall(deviceId: string, confirmName: string): Promise<unknown> {
  return apiJSON(
    `/api/devices/${encodeURIComponent(deviceId)}/ap-speed/install`,
    "POST",
    { confirm_name: confirmName },
    "Could not install the test tool",
  );
}

export async function postApSpeedRun(deviceId: string, peerId: string): Promise<ApSpeedResult> {
  const r = await apiFetch(`/api/devices/${encodeURIComponent(deviceId)}/ap-speed/run`, "POST", {
    peer_id: peerId,
    acknowledge_slowdown: true,
  });
  const data = (await r.json().catch(() => ({}))) as { error?: string; needs_install?: string[] };
  if (r.status === 409 && data.needs_install?.length)
    throw new NeedsInstallError(data.error ?? "Install the test tool first", data.needs_install);
  if (!r.ok) throw new Error(data.error || "The speed test did not finish");
  return data as unknown as ApSpeedResult;
}
