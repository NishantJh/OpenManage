import { apiFetch } from "./api";

export const STATE_REFRESHED_EVENT = "openmanage:state-refreshed";

// One meaning for every Refresh button that shows device data: read the devices now, store
// what they say, then the caller re-reads the store (docs/device-data.md 3.4). A device id
// reads that one device; no id reads every enrolled device. Failures are not thrown: a
// read-only user or an offline device still gets the stored data re-read by the caller.
export async function readDevicesNow(deviceId?: string): Promise<boolean> {
  const path = deviceId
    ? "/api/devices/" + encodeURIComponent(deviceId) + "/refresh"
    : "/api/network-state/refresh";
  try {
    const r = await apiFetch(path, "POST");
    if (!r.ok) return false;
    window.dispatchEvent(new Event(STATE_REFRESHED_EVENT));
    return true;
  } catch {
    return false;
  }
}

// The newest stored read, in plain words: "Updated 2 min ago, from a Refresh."
const SOURCE_WORDS: Record<string, string> = {
  poll: "the regular check",
  scheduled: "a scheduled snapshot",
  manual: "a snapshot you took",
  backup: "a backup",
  refresh: "a Refresh",
  apply: "a change you made",
  restore: "a restore",
  flash: "a firmware update",
  outside_change: "a change made outside OpenManage",
};

export function freshnessText(
  readAt: string | null | undefined,
  source: string | undefined,
  now = Date.now(),
): string {
  if (!readAt) return "Not read from the devices yet.";
  const t = new Date(readAt).getTime();
  if (!Number.isFinite(t)) return "Not read from the devices yet.";
  const s = Math.max(0, Math.floor((now - t) / 1000));
  const ago =
    s < 60
      ? "just now"
      : s < 3600
        ? Math.floor(s / 60) + " min ago"
        : s < 86400
          ? Math.floor(s / 3600) + " h ago"
          : Math.floor(s / 86400) + " d ago";
  const from = SOURCE_WORDS[source ?? ""];
  return "Updated " + ago + (from ? ", from " + from : "") + ".";
}

// A poll answer means "read the whole snapshot again" only when the number moved.
export function versionMoved(known: number | null, polled: unknown): boolean {
  return typeof polled === "number" && polled !== known;
}
