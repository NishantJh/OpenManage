// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import NetworkTopologyGraph from "./NetworkTopologyGraph";
import { NetworkPicture } from "./NetworkPicture";
import { portClients } from "./Usage";
import { Events } from "./InternetHealthParts";
import { ToastProvider } from "./ui";
import type { NetworkDevice, UsageInterface, WifiClient } from "../types";

afterEach(cleanup);

const dev = (id: string, role: string) =>
  ({
    device_id: id,
    device_name: id,
    address: "192.0.2.1",
    role,
    status: "ready",
    ports: [],
    vlans: [],
    networks: [],
    uplink_kind: "auto",
    uplink_name: "",
  }) as unknown as NetworkDevice;

const wifi = (deviceID: string, n: number) =>
  Array.from({ length: n }, (_, i) => ({
    id: deviceID + i,
    device_id: deviceID,
    label: `${deviceID}-phone-${i}`,
    name: "",
    connected: true,
    interface: "",
    interface_label: "",
    signal_dbm: null,
  })) as unknown as WifiClient[];

const graph = (devices: NetworkDevice[], clients: WifiClient[]) =>
  render(
    createElement(
      ToastProvider,
      null,
      createElement(NetworkTopologyGraph, {
        devices,
        clients,
        links: [],
        switches: [],
        usage: [],
        connectionLinks: [],
        hasLinkFeed: true,
        canEdit: false,
        onLinksChanged: () => {},
      }),
    ),
  );

describe("overflow counts open what they count", () => {
  it("topology: +3 more under an access point works by click and keyboard", () => {
    graph([dev("ap", "access_point")], wifi("ap", 7));
    expect(screen.queryByText("ap-phone-6")).toBeNull();
    const more = screen.getByRole("button", { name: /show 3 more clients of ap/i });
    fireEvent.click(more);
    expect(screen.getByText("ap-phone-6")).toBeTruthy();
    fireEvent.keyDown(screen.getByRole("button", { name: /hide 3 more/i }), { key: "Enter" });
    expect(screen.queryByText("ap-phone-6")).toBeNull();
    fireEvent.keyDown(screen.getByRole("button", { name: /show 3 more/i }), { key: " " });
    expect(screen.getByText("ap-phone-6")).toBeTruthy();
  });

  it("topology: the router's overflow opens too", () => {
    graph([dev("gw", "router")], wifi("gw", 9));
    expect(screen.queryByText("gw-phone-8")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /show 3 more clients of gw/i }));
    for (let i = 0; i < 9; i++) expect(screen.getByText(`gw-phone-${i}`)).toBeTruthy();
  });

  it("topology: the details list shows every client", () => {
    graph([dev("ap", "access_point")], wifi("ap", 23));
    fireEvent.click(screen.getByRole("button", { name: /^apAccess point/ }));
    fireEvent.click(screen.getByRole("button", { name: "Show 3 more" }));
    expect(document.querySelectorAll(".topo-clients li span").length).toBe(23);
  });

  it("home picture: +N more opens Devices", () => {
    const go = vi.spyOn(window.history, "pushState");
    const devices = Array.from({ length: 7 }, (_, i) => ({
      id: "a" + i,
      name: "a" + i,
      role: "access_point" as const,
      status: "ready" as const,
    }));
    render(createElement(NetworkPicture, { devices: devices as never, clientsBy: {} }));
    fireEvent.click(screen.getByRole("link", { name: /2 more access points/i }));
    expect(go).toHaveBeenCalled();
    expect(window.location.pathname).toBe("/devices");
  });

  it("usage: +N more lists the rest of the port's clients", () => {
    const port = {
      clients: Array.from({ length: 5 }, (_, i) => ({ name: "pc" + i, mac_hint: "m" + i })),
    } as unknown as UsageInterface;
    const { container } = render(
      createElement(
        "div",
        null,
        portClients(port, () => {}),
      ),
    );
    fireEvent.click(screen.getByRole("button", { name: "+2 more" }));
    expect(container.textContent).toContain("pc4");
  });

  it("internet health: earlier events can be shown", () => {
    const events = Array.from({ length: 8 }, (_, i) => ({
      kind: "slow" as const,
      t: i,
      title: "event " + i,
      detail: "",
    }));
    render(createElement(Events, { events, rangeLabel: "Today", at: String }));
    fireEvent.click(screen.getByRole("button", { name: "Show 2 earlier" }));
    expect(screen.getByText("event 7")).toBeTruthy();
  });
});
