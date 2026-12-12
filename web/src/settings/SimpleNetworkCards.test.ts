import { describe, expect, it } from "vitest";
import type { DeviceSettings } from "../types";
import { findLanSection, findWanSection } from "./SimpleNetworkCards";

function settings(nets: Record<string, string>): DeviceSettings {
  return {
    packages: {
      network: {
        version: "1",
        sections: Object.entries(nets).map(([name, proto]) => ({
          name,
          type: "interface",
          options: [{ name: "proto", value: proto, secret: false }],
        })),
      },
    },
  } as unknown as DeviceSettings;
}

describe("simple network cards", () => {
  it("finds the internet network by login, then by name, never by position", () => {
    expect(findWanSection(settings({ lan: "static", uplink: "pppoe" }))).toBe("uplink");
    expect(findWanSection(settings({ lan: "static", wan: "dhcp", wan6: "dhcpv6" }))).toBe("wan");
    expect(findWanSection(settings({ lan: "static", loopback: "static" }))).toBeNull();
  });
  it("finds a WAN whose name is not wan from the firewall zone", () => {
    const s = settings({ lan: "static", uplink: "dhcp" });
    s.packages.firewall = {
      version: "1",
      sections: [
        {
          name: "wan",
          type: "zone",
          options: [{ name: "network", value: "uplink", secret: false }],
        },
      ],
    } as unknown as DeviceSettings["packages"][string];
    expect(findWanSection(s)).toBe("uplink");
  });
  it("finds the local network", () => {
    expect(findLanSection(settings({ loopback: "static", lan: "static" }))).toBe("lan");
    expect(findLanSection(settings({ loopback: "static", home: "static" }))).toBe("home");
  });
});
