import type { IpamAddress } from "../types";

const OFFLINE_MS = 15 * 60 * 1000;

// isOfflineWakeable reports whether an Addresses row is offline (not seen live recently) and has
// a known MAC address from a stored DHCP lease or reservation, so Wake on LAN can target it.
export function isOfflineWakeable(a: IpamAddress, nowMs = Date.now()): boolean {
  const hasLeaseOrRes = a.sources.includes("lease") || a.sources.includes("reservation");
  const hasMac = Boolean(a.mac_hint || (a.macs && a.macs.length > 0));
  if (!hasLeaseOrRes || !hasMac) return false;
  if (!a.last_seen) return true;
  const seen = Date.parse(a.last_seen);
  if (Number.isNaN(seen)) return true;
  return nowMs - seen >= OFFLINE_MS;
}
