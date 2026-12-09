// Common city zones and the POSIX TZ string OpenWrt needs. POSIX offsets are the
// opposite sign of the usual UTC offset (UTC+5:30 is IST-5:30).
export const COMMON_ZONES: { id: string; label: string; posix: string }[] = [
  { id: "UTC", label: "UTC", posix: "UTC0" },
  { id: "Europe/London", label: "London", posix: "GMT0BST,M3.5.0/1,M10.5.0" },
  { id: "Europe/Lisbon", label: "Lisbon", posix: "WET0WEST,M3.5.0/1,M10.5.0" },
  { id: "Europe/Paris", label: "Paris, Berlin, Rome", posix: "CET-1CEST,M3.5.0,M10.5.0/3" },
  { id: "Europe/Athens", label: "Athens, Helsinki", posix: "EET-2EEST,M3.5.0/3,M10.5.0/4" },
  { id: "Europe/Moscow", label: "Moscow", posix: "MSK-3" },
  { id: "Europe/Istanbul", label: "Istanbul", posix: "+03-3" },
  { id: "America/New_York", label: "New York", posix: "EST5EDT,M3.2.0,M11.1.0" },
  { id: "America/Chicago", label: "Chicago", posix: "CST6CDT,M3.2.0,M11.1.0" },
  { id: "America/Denver", label: "Denver", posix: "MST7MDT,M3.2.0,M11.1.0" },
  { id: "America/Los_Angeles", label: "Los Angeles", posix: "PST8PDT,M3.2.0,M11.1.0" },
  { id: "America/Phoenix", label: "Phoenix", posix: "MST7" },
  { id: "America/Anchorage", label: "Anchorage", posix: "AKST9AKDT,M3.2.0,M11.1.0" },
  { id: "Pacific/Honolulu", label: "Honolulu", posix: "HST10" },
  { id: "America/Toronto", label: "Toronto", posix: "EST5EDT,M3.2.0,M11.1.0" },
  { id: "America/Mexico_City", label: "Mexico City", posix: "CST6" },
  { id: "America/Sao_Paulo", label: "Sao Paulo", posix: "<-03>3" },
  { id: "America/Buenos_Aires", label: "Buenos Aires", posix: "<-03>3" },
  { id: "Asia/Kolkata", label: "India", posix: "IST-5:30" },
  { id: "Asia/Kathmandu", label: "Kathmandu", posix: "<-0545>5:45" },
  { id: "Asia/Dhaka", label: "Dhaka", posix: "+06-6" },
  { id: "Asia/Bangkok", label: "Bangkok, Jakarta", posix: "+07-7" },
  { id: "Asia/Singapore", label: "Singapore", posix: "SGT-8" },
  { id: "Asia/Shanghai", label: "Shanghai, Hong Kong", posix: "CST-8" },
  { id: "Asia/Tokyo", label: "Tokyo", posix: "JST-9" },
  { id: "Asia/Seoul", label: "Seoul", posix: "KST-9" },
  { id: "Asia/Dubai", label: "Dubai", posix: "+04-4" },
  { id: "Asia/Karachi", label: "Karachi", posix: "PKT-5" },
  { id: "Asia/Tehran", label: "Tehran", posix: "+0330-3:30" },
  { id: "Australia/Perth", label: "Perth", posix: "AWST-8" },
  { id: "Australia/Adelaide", label: "Adelaide", posix: "ACST-9:30ACDT,M10.1.0,M4.1.0/3" },
  { id: "Australia/Sydney", label: "Sydney, Melbourne", posix: "AEST-10AEDT,M10.1.0,M4.1.0/3" },
  { id: "Australia/Brisbane", label: "Brisbane", posix: "AEST-10" },
  { id: "Pacific/Auckland", label: "Auckland", posix: "NZST-12NZDT,M9.5.0,M4.1.0/3" },
  { id: "Africa/Johannesburg", label: "Johannesburg", posix: "SAST-2" },
  { id: "Africa/Lagos", label: "Lagos", posix: "WAT-1" },
  { id: "Africa/Nairobi", label: "Nairobi", posix: "EAT-3" },
];
const byId = new Map(COMMON_ZONES.map((z) => [z.id.toLowerCase(), z]));

export function zoneForValue(value: string) {
  return COMMON_ZONES.find((z) => z.posix === value.trim()) ?? null;
}

// Accepts a POSIX TZ string, a common city zone (Asia/Kolkata), or a UTC offset
// (UTC+5:30 / +05:30), and returns the POSIX value to apply.
export function normalizeTimezone(raw: string): { value: string; error?: string } {
  const input = raw.trim();
  if (!input) return { value: "", error: "Enter a time zone." };
  const zone = byId.get(input.toLowerCase());
  if (zone) return { value: zone.posix };
  // Area/City names are letters only; POSIX rules with "/" (M10.5.0/3) have digits.
  if (/^[A-Za-z][A-Za-z_-]*(\/[A-Za-z][A-Za-z_-]*)+$/.test(input)) {
    return {
      value: input,
      error: "Unknown city time zone. Pick a common zone or enter a POSIX TZ string.",
    };
  }
  const offset = input.match(/^(?:UTC|GMT)?\s*([+-])\s*(\d{1,2})(?::?(\d{2}))?$/i);
  if (offset) {
    const sign = offset[1] === "+" ? "-" : "+";
    return { value: `UTC${sign}${Number(offset[2])}:${offset[3] ?? "00"}` };
  }
  if (!/^[A-Za-z0-9<>+\-,:.\/]+$/.test(input))
    return { value: input, error: "Use a POSIX TZ string, a common city name, or a UTC offset." };
  return { value: input };
}

// The city id (Asia/Kolkata) a typed value names, or "" when it is a POSIX string or offset.
// The device keeps the city beside the POSIX rule, so the city is written too.
export function zoneIdForInput(raw: string): string {
  return byId.get(raw.trim().toLowerCase())?.id ?? "";
}
