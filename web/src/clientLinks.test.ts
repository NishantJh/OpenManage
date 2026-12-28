import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { Device, WifiClient } from "./types";
import HomeConnectedDevices from "./components/HomeConnectedDevices";
import WifiClients from "./components/WifiClients";

const client = {
  id: "c1",
  device_id: "d1",
  name: "Pixel",
  mac_hint: "aa:bb",
  connected: true,
  signal_dbm: -50,
  last_seen: new Date().toISOString(),
} as WifiClient;
const lost = { ...client, id: "c2", name: "Laptop", device_id: "gone" };
const devices = [{ id: "d1", name: "Hall AP" }] as Device[];

vi.mock("./networkState", () => ({
  useNetworkState: () => ({
    state: { clients: [client, lost] },
    error: "",
    loading: false,
    refresh: () => {},
  }),
}));
vi.mock("./components/TrackingOff", () => ({
  default: () => null,
  useTracking: () => [true, () => {}],
}));
vi.mock("./components/StateFreshness", () => ({ default: () => null }));

// The text of every link-styled control.
const links = (html: string) =>
  [...html.matchAll(/<a[^>]*ui-inline-link[^>]*>(.*?)<\/a>/g)].map((m) =>
    m[1].replace(/<[^>]+>/g, ""),
  );

describe("client lists link to the client and its access point", () => {
  it("Wi-Fi clients table", () => {
    const html = renderToStaticMarkup(createElement(WifiClients, { devices, role: "admin" }));
    expect(links(html)).toEqual(expect.arrayContaining(["Pixel", "Hall AP", "Laptop"]));
    // An access point that matches no managed device has no page to open.
    expect(links(html).filter((l) => l === "-")).toEqual([]);
  });

  it("Home connected devices", () => {
    const html = renderToStaticMarkup(
      createElement(HomeConnectedDevices, { clients: [client, lost], devices, loading: false }),
    );
    expect(links(html)).toEqual(expect.arrayContaining(["Pixel", "Hall AP", "Laptop"]));
    expect(links(html)).not.toContain("Access point");
  });
});
