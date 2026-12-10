// @vitest-environment jsdom
import { createElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, waitFor } from "@testing-library/react";
import NetworkTopologyPage from "./NetworkTopology";
import { NetworkStateProvider } from "../networkState";
import * as api from "../api";
import type { NetworkTopology } from "../types";

function makeTopology(routerName: string, apPort: string): NetworkTopology {
  return {
    captured_at: "2026-12-10T00:00:00Z",
    links: [],
    devices: [
      {
        device_id: "r1",
        device_name: routerName,
        name: routerName,
        address: "192.168.1.1",
        role: "router",
        ports: [{ name: "lan1", up: true, speed: "1000Mb/s", role: "lan" }],
        bridges: [],
        vlans: [],
        networks: [],
        uplink: { kind: "wan" },
      },
      {
        device_id: "ap1",
        device_name: "Hallway AP",
        name: "Hallway AP",
        address: "192.168.1.2",
        role: "access_point",
        ports: [{ name: "lan1", up: true, speed: "1000Mb/s", role: "lan" }],
        bridges: [],
        vlans: [],
        networks: [],
        uplink: { kind: "device", device_id: "r1", port: apPort },
      },
    ],
  } as unknown as NetworkTopology;
}

describe("NetworkTopologyPage mapView store sync (#1139)", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    Object.defineProperty(window, "matchMedia", {
      writable: true,
      value: vi.fn().mockReturnValue({
        matches: false,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      }),
    });
  });

  afterEach(cleanup);

  it("re-reads store-only GET endpoints on mapView toggle both ways and keeps last good data on transient error", async () => {
    let topologyVersion = 1;
    let failTransient = false;
    const calls: Array<{ path: string; method: string }> = [];

    vi.spyOn(api, "apiFetch").mockResolvedValue(
      new Response(JSON.stringify({ state_version: 1 }), { status: 200 }),
    );
    vi.spyOn(api, "apiJSON").mockImplementation((path, method = "GET") => {
      calls.push({ path, method });
      if (path === "/api/network/topology") {
        if (failTransient) return Promise.reject(new Error("transient topology error"));
        return Promise.resolve(
          topologyVersion === 1
            ? makeTopology("Main Router", "lan1")
            : makeTopology("Updated Router", "lan2"),
        );
      }
      if (path === "/api/network/links") {
        if (failTransient) return Promise.reject(new Error("transient links error"));
        return Promise.resolve({ links: [] });
      }
      if (path === "/api/network/switches") return Promise.resolve([]);
      if (path === "/api/network/link-events") return Promise.resolve({ events: [] });
      if (path === "/api/network/state") {
        return Promise.resolve({ devices: [], links: [], switches: [] });
      }
      if (path.startsWith("/api/wifi/clients")) return Promise.resolve([]);
      return Promise.resolve([]);
    });

    const { getByRole, container } = render(
      createElement(NetworkStateProvider, {
        children: createElement(NetworkTopologyPage, { role: "admin", simple: false }),
      }),
    );

    await waitFor(() => {
      expect(container.textContent).toContain("Main Router");
    });

    // Switch to Infrastructure, simulate an updated store, then switch back to Topology.
    topologyVersion = 2;
    await act(async () => {
      fireEvent.click(getByRole("radio", { name: "Infrastructure" }));
    });
    await act(async () => {
      fireEvent.click(getByRole("radio", { name: "Topology" }));
    });

    await waitFor(() => {
      expect(container.textContent).toContain("Updated Router");
    });

    // Never triggers an SSH probe on view toggle.
    expect(calls.some((c) => c.path === "/api/network/probe")).toBe(false);
    expect(
      calls.filter((c) => c.path === "/api/network/topology" && c.method === "GET").length,
    ).toBeGreaterThanOrEqual(2);

    // Transient failure on next toggle must preserve the last good topology snapshot.
    failTransient = true;
    await act(async () => {
      fireEvent.click(getByRole("radio", { name: "Infrastructure" }));
    });
    await act(async () => {
      fireEvent.click(getByRole("radio", { name: "Topology" }));
    });
    await waitFor(() => {
      expect(container.textContent).toContain("Updated Router");
    });
  });
});
