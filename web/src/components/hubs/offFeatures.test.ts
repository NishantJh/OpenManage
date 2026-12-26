import { describe, expect, it } from "vitest";
import type { DeviceSettings } from "../../types";
import { offFeatures } from "./offFeatures";

const section = (type: string, name: string, options: Record<string, string>) => ({
  name,
  type,
  options: Object.entries(options).map(([n, value]) => ({ name: n, value })),
});
const read = (packages: Record<string, ReturnType<typeof section>[]>) =>
  offFeatures({
    packages: Object.fromEntries(
      Object.entries(packages).map(([k, sections]) => [k, { sections }]),
    ),
  } as unknown as DeviceSettings);

describe("offFeatures", () => {
  it("says nothing when the network settings are missing", () => {
    expect(read({}).size).toBe(0);
  });

  it("marks everything off on a plain router", () => {
    const off = read({ network: [section("interface", "lan", { proto: "static" })] });
    expect([...off].sort()).toEqual(["ddns", "dual-wan", "ipv6", "upnp", "vpn"]);
  });

  it("drops the label when a feature is set up", () => {
    const off = read({
      network: [
        section("interface", "wan6", { proto: "dhcpv6" }),
        section("interface", "wg0", { proto: "wireguard" }),
      ],
      ddns: [section("service", "home", { enabled: "1" })],
      upnpd: [section("upnpd", "config", { enabled: "1" })],
      mwan3: [section("interface", "uplink_b", {})],
    });
    expect(off.size).toBe(0);
  });
});
