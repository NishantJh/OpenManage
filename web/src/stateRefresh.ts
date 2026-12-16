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

// The newest stored read, in plain words: "Updated 2 min ago, from a refresh."
const SOURCE_WORDS: Record<string, string> = {
  poll: "the regular check",
  scheduled: "a scheduled snapshot",
  manual: "a snapshot you took",
  backup: "a backup",
  refresh: "a refresh",
  apply: "a change you made",
  restore: "a restore",
  flash: "a firmware update",
  outside_change: "a change made outside OpenManage",
};

export function sourceWords(source: string | undefined): string {
  return SOURCE_WORDS[source ?? ""] ?? "";
}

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

// One user edit as the store keeps it (docs/device-data.md section 8): who changed it and when.
export type UserFact = { kind: string; key: string; updated_at: string; updated_by?: string };

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

// "Set by sam, 3 Nov." ("You set this" when the signed-in name is passed and matches). Empty when the store has no edit for it, so the
// value came from the devices and the page shows no user line.
export function userFactText(
  facts: UserFact[] | undefined,
  kind: string,
  key: string,
  me?: string,
): string {
  const f = facts?.find((x) => x.kind === kind && x.key === key);
  if (!f) return "";
  const d = new Date(f.updated_at);
  if (!Number.isFinite(d.getTime())) return "";
  const when = d.getDate() + " " + MONTHS[d.getMonth()];
  const who = f.updated_by && f.updated_by !== me ? "Set by " + f.updated_by : "You set this";
  return who + ", " + when + ".";
}

// Runs `run` one at a time. A call made while it runs does not start a second copy and is not
// dropped: it makes `run` go once more when the current one ends, so a read asked for right
// after a write is never answered by a read that began before the write (N5).
export function coalescedRunner(run: () => Promise<void>): () => Promise<void> {
  let running = false;
  let again = false;
  return async function call() {
    if (running) {
      again = true;
      return;
    }
    running = true;
    try {
      await run();
    } finally {
      running = false;
      if (again) {
        again = false;
        void call();
      }
    }
  };
}
