import type { DnsProtocol, DnsSpeedResult } from "../../types";

export const protocolLabel: Record<DnsProtocol, string> = {
  plain: "Plain",
  https: "HTTPS",
  tls: "TLS",
  quic: "QUIC",
};

/** Fastest first, by the time to look up a new name, then a cached one. Silent and hijacked
 * servers last. */
export function rankDns(rows: DnsSpeedResult[]): DnsSpeedResult[] {
  const key = (r: DnsSpeedResult, v: number | null) =>
    r.hijacked ? Number.POSITIVE_INFINITY : (v ?? Number.POSITIVE_INFINITY);
  return [...rows].sort((a, b) => {
    // Servers that were not asked go below the ones that were asked and failed.
    if (!a.hijacked !== !b.hijacked) return a.hijacked ? 1 : -1;
    const [ua, ub] = [key(a, a.uncached_ms), key(b, b.uncached_ms)];
    if (ua !== ub) return ua < ub ? -1 : 1;
    const [ma, mb] = [key(a, a.median_ms), key(b, b.median_ms)];
    return ma === mb ? 0 : ma < mb ? -1 : 1;
  });
}
