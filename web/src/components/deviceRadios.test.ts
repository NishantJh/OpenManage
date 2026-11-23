import { describe, expect, it } from "vitest";
import type { DeviceSettings, WifiClient } from "../types";
import { clientsOnBand, deviceRadios } from "./deviceRadios";

const radio = (name: string, options: Record<string, string>) => ({
  name,
  type: "wifi-device",
  options: Object.entries(options).map(([n, value]) => ({ name: n, value, secret: false })),
});

const settings = {
  device_id: "d2",
  captured_at: "2026-11-21T00:00:00Z",
  read_at: "2026-11-21T00:00:00Z",
  read_source: "poll",
  packages: {
    wireless: {
      version: "1",
      sections: [
        radio("radio1", { band: "2g", channel: "6", htmode: "HT20", disabled: "0" }),
        radio("radio0", { band: "5g", channel: "36", htmode: "HE80", disabled: "0" }),
      ],
    },
  },
} satisfies DeviceSettings;

describe("deviceRadios", () => {
  it("reads band, channel and width, with 5 GHz first", () => {
    expect(deviceRadios(settings)).toEqual([
      {
        key: "radio0",
        band: "5g",
        bandLabel: "5 GHz",
        channel: "36",
        width: "80",
        enabled: true,
        clients: 0,
      },
      {
        key: "radio1",
        band: "2g",
        bandLabel: "2.4 GHz",
        channel: "6",
        width: "20",
        enabled: true,
        clients: 0,
      },
    ]);
  });

  it("shows a disabled radio and one without a channel", () => {
    const [r] = deviceRadios({
      ...settings,
      packages: {
        wireless: { version: "2", sections: [radio("radio0", { band: "5g", disabled: "1" })] },
      },
    });
    expect(r.channel).toBe("Auto");
    expect(r.width).toBe("");
    expect(r.enabled).toBe(false);
  });

  it("is empty without stored wireless settings", () => {
    expect(deviceRadios(null)).toEqual([]);
    expect(deviceRadios({ ...settings, packages: {} })).toEqual([]);
  });
});

describe("clientsOnBand", () => {
  const client = (label: string) => ({ interface_label: label }) as WifiClient;
  it("counts only connected clients on that band", () => {
    expect(
      clientsOnBand(
        [
          client("HomeWiFi · 5 GHz"),
          client("HomeWiFi · 5 GHz"),
          client("HomeWiFi · 2.4 GHz"),
          client("Guest · no band"),
        ],
        "5 GHz",
      ),
    ).toBe(2);
  });
});
