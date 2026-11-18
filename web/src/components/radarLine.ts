import { timeAgo } from "./ui/time";

export type RadarEventLine = { channel: number; count: number; last_seen: string };

// One muted line per radar channel on the Wi-Fi Channels card: "Radar seen 3 times on channel
// 52, last 2 min ago." A count of 100 or more is shown with "at least", because the device log
// is a ring buffer and the real number is higher.
export function radarLine(ev: RadarEventLine, now = Date.now()): string {
  const times = ev.count === 1 ? "time" : "times";
  const count = ev.count >= 100 ? "at least " + ev.count : String(ev.count);
  return `Radar seen ${count} ${times} on channel ${ev.channel}, last ${timeAgo(ev.last_seen, now)}.`;
}
