import { describe, expect, it } from "vitest";
import { deviceTraffic } from "./Usage";
import type { UsageInterface } from "../types";

const row = (
  name: string,
  kind: UsageInterface["kind"],
  rx: number,
  tx: number,
  local = "",
): UsageInterface =>
  ({ name, kind, rx_bytes: rx, tx_bytes: tx, uplink_local_port: local }) as UsageInterface;

describe("deviceTraffic", () => {
  it("uses the Internet port on a router, not every row", () => {
    expect(
      deviceTraffic([
        row("wan", "wan", 630, 12),
        row("lan4", "port", 623, 12),
        row("br-lan", "bridge", 600, 10),
      ]),
    ).toEqual({ rx: 630, tx: 12 });
  });
  it("uses the configured uplink port on an access point", () => {
    expect(
      deviceTraffic([
        row("lan1", "port", 628, 12, "lan1"),
        row("br-lan", "bridge", 12, 619),
        row("phy0-ap0", "wifi", 600, 10),
      ]),
    ).toEqual({ rx: 628, tx: 12 });
  });
  it("falls back to the busiest non-bridge row", () => {
    expect(
      deviceTraffic([
        row("lan1", "port", 10, 640),
        row("br-lan", "bridge", 650, 20),
        row("phy0-ap0", "wifi", 5, 5),
      ]),
    ).toEqual({ rx: 10, tx: 640 });
  });
  it("is zero with no rows", () => {
    expect(deviceTraffic([])).toEqual({ rx: 0, tx: 0 });
  });
});
