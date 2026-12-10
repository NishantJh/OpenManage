import { describe, expect, it } from "vitest";
import { netRows } from "./healthNet";
import type { HealthNet } from "../types";

const base: HealthNet = {
  checked_at: "2026-12-08T00:00:00Z",
  findings: [],
  wan_up: true,
  ip_changes_7d: 0,
  gateway_ping: { sent: false, loss_pct: 0 },
  internet_ping: { sent: false, loss_pct: 0 },
  ipv6_ping: { sent: false, loss_pct: 0 },
  dnssec: "off",
  reboots_24h: 0,
  reboots_7d: 0,
};

describe("netRows", () => {
  it("shows only what the device reported", () => {
    const rows = netRows(base);
    expect(rows.map((r) => r[0])).toEqual(["DNSSEC", "Restarts 24 h / 7 d"]);
  });
  it("shows WAN, ping and DNS numbers", () => {
    const rows = netRows({
      ...base,
      wan_iface: "wan",
      wan_proto: "pppoe",
      wan_addr: "10.1.1.1",
      wan_private: true,
      gateway: "10.0.0.1",
      gateway_ping: { sent: true, loss_pct: 25, avg_ms: 4.25 },
      dns: [{ server: "127.0.0.1", name: "openwrt.org", ok: false, ms: 900 }],
    });
    const m = Object.fromEntries(rows);
    expect(m["WAN wan (pppoe)"]).toContain("10.1.1.1 (private)");
    expect(m["Gateway 10.0.0.1"]).toBe("25% lost · 4.3 ms");
    expect(m["openwrt.org @ 127.0.0.1"]).toBe("no answer · 900 ms");
  });
});
