import type { DnsProtocol, DnsSpeedResult } from "../../types";

export const protocolLabel: Record<DnsProtocol, string> = {
  plain: "Plain",
  https: "HTTPS",
  tls: "TLS",
  quic: "QUIC",
};

/** Fastest first, by the time to look up a new name, then a cached one. Silent servers last. */
export function rankDns(rows: DnsSpeedResult[]): DnsSpeedResult[] {
  const key = (v: number | null) => v ?? Number.POSITIVE_INFINITY;
  return [...rows].sort((a, b) => {
    const [ua, ub] = [key(a.uncached_ms), key(b.uncached_ms)];
    if (ua !== ub) return ua < ub ? -1 : 1;
    const [ma, mb] = [key(a.median_ms), key(b.median_ms)];
    return ma === mb ? 0 : ma < mb ? -1 : 1;
  });
}
