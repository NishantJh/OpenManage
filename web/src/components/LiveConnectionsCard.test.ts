import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { Device, Role, UsageFlowsView, UsageFlowTop } from "../types";
import LiveConnectionsCard from "./LiveConnectionsCard";
import {
  anyOffloadedFlows,
  fetchLiveFlows,
  flowCountries,
  formatConnectionCount,
  formatFlowReadTime,
  formatFlowService,
  liveConnectionsViewKind,
  liveConnectionsVisible,
  toggleExpandedDevice,
} from "./liveConnections";
import type { LiveConnectionsState } from "./liveConnections";

function makeTopRows(count: number, offloadedIndex = -1): UsageFlowTop[] {
  return Array.from({ length: count }, (_, i) => ({
    dst: `198.51.100.${i + 1}`,
    port: i === 0 ? 443 : 8000 + i,
    proto: i % 2 === 0 ? "tcp" : "udp",
    service: i === 0 ? "HTTPS" : undefined,
    up_bytes: (10 - i) * 100_000,
    down_bytes: (10 - i) * 1_000_000,
    offloaded: i === offloadedIndex,
  }));
}

const sampleNormalView: UsageFlowsView = {
  available: true,
  accounting: true,
  total_connections: 46,
  read_at: "2026-11-26T01:00:00Z",
  devices: [
    {
      name: "Laptop",
      ip: "192.168.1.41",
      connections: 42,
      up_bytes: 84_000_000,
      down_bytes: 1_120_000_000,
      top: makeTopRows(12, 0),
    },
    {
      name: "192.168.1.99",
      ip: "192.168.1.99",
      connections: 4,
      up_bytes: 1000,
      down_bytes: 2000,
      top: [
        {
          dst: "2001:db8::1",
          port: 0,
          proto: "icmpv6",
          up_bytes: 500,
          down_bytes: 600,
          offloaded: false,
        },
      ],
    },
  ],
};

function renderCard(
  role: Role,
  enabled: boolean | undefined,
  initialState?: LiveConnectionsState,
  initialExpanded?: string[],
  devices: Device[] = [],
  onAddRouter?: () => void,
): string {
  return renderToStaticMarkup(
    createElement(LiveConnectionsCard, {
      role,
      enabled,
      initialState,
      initialExpanded,
      devices,
      onAddRouter,
    }),
  );
}

describe("LiveConnectionsCard", () => {
  it("stays completely hidden when locked (live_connections_enabled is false or missing)", () => {
    expect(liveConnectionsVisible("admin", false)).toBe(false);
    expect(liveConnectionsVisible("admin", undefined)).toBe(false);
    expect(renderCard("admin", false)).toBe("");
    expect(renderCard("admin", undefined)).toBe("");
  });

  it("stays hidden for non-admin roles even when the gate is open", () => {
    expect(liveConnectionsVisible("operator", true)).toBe(false);
    expect(liveConnectionsVisible("readonly", true)).toBe(false);
    expect(renderCard("operator", true)).toBe("");
    expect(renderCard("readonly", true)).toBe("");
  });

  it("renders the idle card with Show now and no automatic data when unlocked for admin", () => {
    const html = renderCard("admin", true);
    expect(html).toContain("Live connections");
    expect(html).toContain("Show now");
    expect(html).toContain("Nothing is stored.");
  });

  it("renders the destination map and the locked country blocking note", () => {
    const html = renderCard("admin", true, { phase: "ready", data: sampleNormalView });
    expect(html).toContain("Where connections go");
    expect(html).toContain("IP Geolocation by");
    expect(html).toContain("https://db-ip.com");
    expect(html).toContain("Country blocking");
    expect(html).toContain("still being tested on real hardware");
  });

  it("groups top rows by country when the server does not send a country summary", () => {
    const view: UsageFlowsView = {
      ...sampleNormalView,
      devices: [
        {
          name: "Laptop",
          ip: "192.168.1.41",
          connections: 2,
          up_bytes: 10,
          down_bytes: 20,
          top: [
            {
              dst: "8.8.8.8",
              port: 443,
              proto: "tcp",
              up_bytes: 10,
              down_bytes: 20,
              offloaded: false,
              country_code: "US",
              country_name: "United States",
              country_lat: 39.8,
              country_lon: -98.6,
            },
            {
              dst: "1.1.1.1",
              port: 443,
              proto: "tcp",
              up_bytes: 5,
              down_bytes: 6,
              offloaded: false,
              country_code: "AU",
              country_name: "Australia",
              country_lat: -25.3,
              country_lon: 133.8,
            },
          ],
        },
      ],
    };
    const countries = flowCountries(view);
    expect(countries.map((c) => c.code)).toEqual(["US", "AU"]);
    expect(countries[0].devices).toEqual(["Laptop"]);
  });

  it("renders the unavailable state when available is false", () => {
    const unavailable: UsageFlowsView = {
      available: false,
      accounting: false,
      total_connections: 0,
      read_at: "0001-01-01T00:00:00Z",
      devices: [],
    };
    expect(liveConnectionsViewKind(unavailable)).toBe("unavailable");
    const html = renderCard("admin", true, { phase: "ready", data: unavailable });
    expect(html).toContain("Live connections are not available yet");
    expect(html).toContain("Show now");
    expect(html).not.toContain("739");
  });

  it("offers a read or add-device action when live connections are unavailable", () => {
    const unavailable: UsageFlowsView = {
      available: false,
      accounting: false,
      total_connections: 0,
      read_at: "0001-01-01T00:00:00Z",
      devices: [],
    };
    const router = [{ id: "r1", role: "router" } as unknown as Device];
    const withRouter = renderCard("admin", true, { phase: "ready", data: unavailable }, [], router);
    expect(withRouter).toContain("Read the router now");
    expect(withRouter).not.toContain("Add device");

    const withoutRouter = renderCard(
      "admin",
      true,
      { phase: "ready", data: unavailable },
      [],
      [],
      () => {},
    );
    expect(withoutRouter).toContain("Add device");
    expect(withoutRouter).not.toContain("Read the router now");
  });

  it("renders the accounting-off notice and omits guessed byte sizes", () => {
    const noAcct: UsageFlowsView = {
      available: true,
      accounting: false,
      total_connections: 19,
      read_at: "2026-11-26T01:00:00Z",
      devices: [
        {
          name: "Desk PC",
          ip: "192.168.1.30",
          connections: 19,
          up_bytes: 0,
          down_bytes: 0,
          top: [
            {
              dst: "93.184.216.34",
              port: 443,
              proto: "tcp",
              service: "HTTPS",
              up_bytes: 0,
              down_bytes: 0,
              offloaded: false,
            },
          ],
        },
      ],
    };
    expect(liveConnectionsViewKind(noAcct)).toBe("accounting_off");
    const html = renderCard("admin", true, { phase: "ready", data: noAcct }, ["192.168.1.30"]);
    expect(html).toContain(
      "Byte accounting is off on this router; only connection counts are shown",
    );
    expect(html).toContain("19 connections");
    expect(html).toContain("93.184.216.34");
    expect(html).toContain("HTTPS (443)");
    expect(html).toContain("TCP");
    expect(html).not.toContain("0 B");
    expect(html).not.toContain("so far");
    expect(html).not.toContain("may read low");
  });

  it("renders normal device rows, top 10 expanded destinations, and offloaded badge/note", () => {
    expect(liveConnectionsViewKind(sampleNormalView)).toBe("normal");
    expect(anyOffloadedFlows(sampleNormalView.devices)).toBe(true);

    const collapsedHtml = renderCard("admin", true, { phase: "ready", data: sampleNormalView });
    expect(collapsedHtml).toContain("Bytes since each connection opened, not speed.");
    expect(collapsedHtml).toContain("Laptop");
    expect(collapsedHtml).toContain("192.168.1.41");
    expect(collapsedHtml).toContain("42 connections");
    expect(collapsedHtml).toContain("1.12 GB");
    expect(collapsedHtml).toContain("84.0 MB");
    expect(collapsedHtml).toContain("1.20 GB so far");
    expect(collapsedHtml).toContain('aria-expanded="false"');
    expect(collapsedHtml).not.toContain("198.51.100.1");

    const expandedHtml = renderCard("admin", true, { phase: "ready", data: sampleNormalView }, [
      "192.168.1.41",
      "192.168.1.99",
    ]);
    expect(expandedHtml).toContain('aria-expanded="true"');
    expect(expandedHtml).toContain("198.51.100.1");
    expect(expandedHtml).toContain("198.51.100.10");
    // Top 10 cap on UI rendering even if payload had 12
    expect(expandedHtml).not.toContain("198.51.100.11");
    expect(expandedHtml).toContain("HTTPS (443)");
    expect(expandedHtml).toContain("Port 8001");
    expect(expandedHtml).toContain("Offloaded");
    expect(expandedHtml).toContain("Offloaded connections skip router byte counters");
    // Only one offloaded note sentence even when multiple devices are expanded
    expect(expandedHtml.match(/Offloaded connections skip router byte counters/g)).toHaveLength(1);
    expect(expandedHtml).toContain("2001:db8::1");
    expect(expandedHtml).toContain("ICMPV6");
  });

  it("renders the empty state and singular header counts cleanly", () => {
    const empty: UsageFlowsView = {
      available: true,
      accounting: true,
      total_connections: 0,
      read_at: "2026-11-26T01:00:00Z",
      devices: [],
    };
    expect(liveConnectionsViewKind(empty)).toBe("empty");
    const emptyHtml = renderCard("admin", true, { phase: "ready", data: empty });
    expect(emptyHtml).toContain("No active device connections right now.");

    const single: UsageFlowsView = {
      available: true,
      accounting: true,
      total_connections: 1,
      read_at: "0001-01-01T00:00:00Z",
      devices: [
        {
          name: "Tablet",
          ip: "192.168.1.55",
          connections: 1,
          up_bytes: 100,
          down_bytes: 200,
          top: [],
        },
      ],
    };
    const singleHtml = renderCard("admin", true, { phase: "ready", data: single }, [
      "192.168.1.55",
    ]);
    expect(singleHtml).toContain("1 open connection");
    expect(singleHtml).not.toContain("1 open connections");
    expect(singleHtml).not.toContain("read ");
    expect(singleHtml).toContain("No destination rows for this device.");
  });

  it("keeps Offloaded badge on rows without byte-size caveats when accounting is off", () => {
    const noAcctOffload: UsageFlowsView = {
      available: true,
      accounting: false,
      total_connections: 3,
      read_at: "2026-11-26T01:00:00Z",
      devices: [
        {
          name: "Router",
          ip: "192.168.1.10",
          connections: 3,
          up_bytes: 0,
          down_bytes: 0,
          top: [
            {
              dst: "151.101.1.69",
              port: 443,
              proto: "tcp",
              service: "HTTPS",
              up_bytes: 0,
              down_bytes: 0,
              offloaded: true,
            },
          ],
        },
      ],
    };
    const html = renderCard("admin", true, { phase: "ready", data: noAcctOffload }, [
      "192.168.1.10",
    ]);
    expect(html).toContain("Offloaded");
    expect(html).not.toContain("may read low");
  });

  it("renders loading skeleton and error callout states cleanly", () => {
    const loadingHtml = renderCard("admin", true, { phase: "loading", previous: null });
    expect(loadingHtml).toContain('role="status"');
    expect(loadingHtml).toContain("ui-skeleton");
    expect(loadingHtml).toContain("Reading…");

    const loadingWithPrevHtml = renderCard("admin", true, {
      phase: "loading",
      previous: sampleNormalView,
    });
    expect(loadingWithPrevHtml).not.toContain("ui-skeleton");
    expect(loadingWithPrevHtml).toContain("Reading…");
    expect(loadingWithPrevHtml).toContain("Laptop");

    const errHtml = renderCard("admin", true, {
      phase: "error",
      message: "could not open a verified SSH session to the router",
      previous: sampleNormalView,
    });
    expect(errHtml).toContain('role="alert"');
    expect(errHtml).toContain("could not open a verified SSH session to the router");
    expect(errHtml).toContain("Try again");
    expect(errHtml).not.toContain("192.168.1.41");
  });

  it("fetches once on demand with no polling", async () => {
    const fetcher = vi.fn(async () => sampleNormalView);
    const result = await fetchLiveFlows(fetcher);
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(result).toEqual({ phase: "ready", data: sampleNormalView });

    const failFetcher = vi.fn(async () => {
      throw new Error("router offline");
    });
    const errResult = await fetchLiveFlows(failFetcher, sampleNormalView);
    expect(failFetcher).toHaveBeenCalledTimes(1);
    expect(errResult).toEqual({
      phase: "error",
      message: "router offline",
      previous: sampleNormalView,
    });
  });

  it("formats connection counts, services, read times, and expand toggles", () => {
    expect(formatConnectionCount(1)).toBe("1 connection");
    expect(formatConnectionCount(0)).toBe("0 connections");
    expect(
      formatFlowService({
        dst: "1.1.1.1",
        port: 53,
        proto: "udp",
        service: "DNS",
        up_bytes: 0,
        down_bytes: 0,
        offloaded: false,
      }),
    ).toBe("DNS (53)");
    expect(
      formatFlowService({
        dst: "1.1.1.1",
        port: 8444,
        proto: "tcp",
        up_bytes: 0,
        down_bytes: 0,
        offloaded: false,
      }),
    ).toBe("Port 8444");
    expect(
      formatFlowService({
        dst: "2001:db8::1",
        port: 0,
        proto: "icmpv6",
        up_bytes: 0,
        down_bytes: 0,
        offloaded: false,
      }),
    ).toBe("—");
    expect(formatFlowReadTime("0001-01-01T00:00:00Z")).toBe("");
    expect(formatFlowReadTime("2026-11-26T01:00:00Z", Date.parse("2026-11-26T01:02:00Z"))).toBe(
      "2 min ago",
    );

    const open1 = toggleExpandedDevice(new Set(), "192.168.1.41");
    expect(open1.has("192.168.1.41")).toBe(true);
    const closed = toggleExpandedDevice(open1, "192.168.1.41");
    expect(closed.has("192.168.1.41")).toBe(false);
  });
});
