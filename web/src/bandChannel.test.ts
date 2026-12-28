import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { bandChannel as words, networkBandChannel as network } from "./bandChannel";
import HomeConnectedDevices from "./components/HomeConnectedDevices";
import type { Device, WifiClient } from "./types";

vi.mock("./components/TrackingOff", () => ({
  default: () => null,
  useTracking: () => [true, () => {}],
}));
vi.mock("./networkState", () => ({ useNetworkState: () => ({ refresh: () => {} }) }));

const plain = (s: string) => s.replace(/\u00a0/g, " ");
const bandChannel = (c: Parameters<typeof words>[0]) => plain(words(c));
const networkBandChannel = (c: Parameters<typeof network>[0]) => plain(network(c));

describe("bandChannel", () => {
  it("words band and channel, and leaves out what is unknown", () => {
    expect(bandChannel({ band: "5 GHz", channel: 36 })).toBe("5 GHz, channel 36");
    expect(bandChannel({ band: "5 GHz" })).toBe("5 GHz");
    expect(bandChannel({})).toBe("");
    expect(
      networkBandChannel({ interface_label: "Home · 5 GHz", band: "5 GHz", channel: 36 }),
    ).toBe("Home · 5 GHz, channel 36");
    expect(networkBandChannel({ band: "6 GHz", channel: 5 })).toBe("6 GHz, channel 5");
  });

  it("shows next to the access point name on Home", () => {
    const client = {
      id: "a",
      name: "Phone",
      device_id: "d",
      connected: true,
      band: "5 GHz",
      channel: 36,
      signal_dbm: -50,
    } as WifiClient;
    const html = renderToStaticMarkup(
      createElement(HomeConnectedDevices, {
        clients: [client],
        devices: [{ id: "d", name: "Hall" } as Device],
        loading: false,
      }),
    );
    expect(plain(html).replace(/<[^>]+>/g, "")).toContain("Hall · 5 GHz, channel 36");
  });
});
