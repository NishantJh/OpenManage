// @vitest-environment jsdom
import { createElement } from "react";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Device, NetworkState } from "../types";
import HomeSpeedCard from "./HomeSpeedCard";

const router = {
  id: "d1",
  name: "Main router",
  address: "192.168.1.1",
  model: "x",
  firmware: "OpenWrt",
  role: "router",
  status: "online",
  has_key: true,
} as unknown as Device;

const net = {
  network_mode: "router",
  usage: {
    enabled: true,
    hours: 24,
    interfaces: [
      {
        device_id: "d1",
        name: "eth1",
        kind: "wan",
        label: "WAN",
        uplink_local_port: "eth1",
        series: [],
        clients: [],
      },
    ],
  },
} as unknown as NetworkState;

const speed = {
  down_mbps: 187.3,
  up_mbps: 41.2,
  idle_ms: 12,
  loaded_ms: 30,
  host: "Cloudflare",
  metered: false,
  tested_at: new Date().toISOString(),
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("HomeSpeedCard", () => {
  it("shows nothing for a non-admin", () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => json({})),
    );
    const { container } = render(
      createElement(HomeSpeedCard, {
        role: "readonly",
        devices: [router],
        networkState: net,
        simple: true,
      }),
    );
    expect(container.textContent).toBe("");
  });

  it("runs a fresh test on press and shows the result", async () => {
    const fetchMock = vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === "POST") return json({ speed });
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    render(
      createElement(HomeSpeedCard, {
        role: "admin",
        devices: [router],
        networkState: net,
        simple: true,
      }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Test speed" }));
    await waitFor(() => expect(screen.getByText(/187\.3 Mbit\/s/)).toBeTruthy());
    const post = fetchMock.mock.calls.find((c) => c[1]?.method === "POST");
    expect(post?.[0]).toBe("/api/devices/d1/sqm/speedtest");
  });

  it("shows the busy-line message from the server", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_u: string, init?: RequestInit) =>
        init?.method === "POST" ? json({ error: "the internet line is busy" }, 409) : json({}),
      ),
    );
    render(
      createElement(HomeSpeedCard, {
        role: "admin",
        devices: [router],
        networkState: net,
        simple: true,
      }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Test speed" }));
    await waitFor(() => expect(screen.getByText(/line is busy/)).toBeTruthy());
  });
});
