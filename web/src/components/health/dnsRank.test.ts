import { describe, expect, it } from "vitest";
import type { DnsSpeedResult } from "../../types";
import { rankDns } from "./dnsRank";

const row = (name: string, uncached: number | null, median: number | null): DnsSpeedResult => ({
  name,
  protocol: "plain",
  address: "192.0.2.1",
  uncached_ms: uncached,
  median_ms: median,
  connect_ms: null,
  answered: 0,
  total: 5,
  error: "",
});

describe("rankDns", () => {
  it("puts the fastest real lookup first and silent servers last", () => {
    const got = rankDns([
      row("silent", null, null),
      row("cached only", null, 1),
      row("slow", 90, 5),
      row("fast", 20, 30),
    ]);
    expect(got.map((r) => r.name)).toEqual(["fast", "slow", "cached only", "silent"]);
  });
});
