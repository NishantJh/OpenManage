// Relative time for tables, feeds and cards. Full date stays available for tooltips.
export function timeAgo(iso: string, now = Date.now()): string {
  const t = new Date(iso).getTime();
  if (!Number.isFinite(t)) return "never";
  const s = Math.max(0, Math.floor((now - t) / 1000));
  if (s < 60) return "just now";
  if (s < 3600) return Math.floor(s / 60) + " min ago";
  if (s < 86400) return Math.floor(s / 3600) + " h ago";
  return Math.floor(s / 86400) + " d ago";
}
const dateParts = (iso: string | number, year: boolean): Intl.DateTimeFormatOptions => {
  const t = new Date(iso);
  return {
    ...(year || t.getFullYear() !== new Date().getFullYear() ? { year: "numeric" as const } : {}),
  };
};
// Dates in sentences: "Nov 13, 06:59" (24 h, no seconds, year only when not this year).
export function shortTime(iso: string | number): string {
  const t = new Date(iso);
  if (!Number.isFinite(t.getTime())) return "Never";
  return t.toLocaleString([], {
    ...dateParts(iso, false),
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
}
// A time on the same day: "06:59" (24 h, like shortTime).
export function clockTime(iso: string | number): string {
  const t = new Date(iso);
  if (!Number.isFinite(t.getTime())) return "–";
  return t.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
}
// A date without a time, for validity dates and calendar labels.
export function shortDate(iso: string | number): string {
  const t = new Date(iso);
  if (!Number.isFinite(t.getTime())) return "Never";
  return t.toLocaleDateString([], { ...dateParts(iso, false), month: "short", day: "numeric" });
}
export function dayLabel(iso: string | number): string {
  const t = new Date(iso);
  if (!Number.isFinite(t.getTime())) return "Unknown date";
  return t.toLocaleDateString([], {
    ...dateParts(iso, false),
    weekday: "long",
    month: "short",
    day: "numeric",
  });
}
export function fullTime(iso: string | number): string {
  const t = new Date(iso);
  if (!Number.isFinite(t.getTime())) return "Never";
  return t.toLocaleString([], {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
}
