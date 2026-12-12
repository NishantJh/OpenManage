import { describe, expect, it } from "vitest";
import type { DeviceSettings, SettingField } from "../types";
import { filterFieldsForFocus, focusPageKey } from "./settingsFocus";

const mkField = (section: string, option: string): SettingField => ({
  key: `network.${section}.${option}`,
  label: option,
  config: "network",
  section,
  option,
  kind: "string",
  risk: "normal",
  editable: true,
  unlock_required: false,
  secret: false,
  help: "",
  group: section,
});

const sampleSettings: DeviceSettings = {
  device_id: "d1",
  captured_at: "2026-12-12T00:00:00Z",
  read_at: "2026-12-12T00:00:00Z",
  read_source: "store",
  packages: {
    network: {
      version: "1",
      sections: [
        {
          name: "wan",
          type: "interface",
          options: [{ name: "proto", value: "pppoe", secret: false }],
        },
        {
          name: "wan6",
          type: "interface",
          options: [{ name: "proto", value: "dhcpv6", secret: false }],
        },
        {
          name: "lan",
          type: "interface",
          options: [{ name: "proto", value: "static", secret: false }],
        },
      ],
    },
  },
};

describe("settingsFocus", () => {
  it("maps every hub focus value to its DeviceSettings page key", () => {
    expect(focusPageKey("port-forwarding")).toBe("firewall");
    expect(focusPageKey("wan")).toBe("interfaces");
    expect(focusPageKey("ipv6")).toBe("interfaces");
    expect(focusPageKey("ddns")).toBe("ddns");
    expect(focusPageKey("sqm")).toBe("sqm");
    expect(focusPageKey("dhcp")).toBe("dhcp");
    expect(focusPageKey("firewall")).toBe("firewall");
    expect(focusPageKey("upnp")).toBe("upnp");
    expect(focusPageKey("wireguard")).toBe("wireguard");
  });

  it("filters interfaces fields to wan/wan6 for wan focus", () => {
    const fields = [
      mkField("wan", "proto"),
      mkField("wan6", "proto"),
      mkField("lan", "ipaddr"),
      mkField("globals", "ula_prefix"),
    ];
    expect(filterFieldsForFocus("wan", fields, sampleSettings).map((f) => f.key)).toEqual([
      "network.wan.proto",
      "network.wan6.proto",
    ]);
  });

  it("filters interfaces fields to wan6 and globals ula_prefix for ipv6 focus", () => {
    const fields = [
      mkField("wan", "proto"),
      mkField("wan6", "proto"),
      mkField("lan", "ipaddr"),
      mkField("globals", "ula_prefix"),
      mkField("globals", "steering_flows"),
    ];
    expect(filterFieldsForFocus("ipv6", fields, sampleSettings).map((f) => f.key)).toEqual([
      "network.wan6.proto",
      "network.globals.ula_prefix",
    ]);
  });
});
