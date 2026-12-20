import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { UsageFlowCountry } from "../types";
import ConnectionMap from "./ConnectionMap";

const countries: UsageFlowCountry[] = [
  {
    code: "US",
    name: "United States",
    lat: 39.8,
    lon: -98.6,
    connections: 3,
    up_bytes: 100,
    down_bytes: 1000,
    devices: ["Laptop"],
  },
  {
    code: "AU",
    name: "Australia",
    lat: -25.3,
    lon: 133.8,
    connections: 1,
    up_bytes: 10,
    down_bytes: 20,
    devices: ["Desk PC"],
  },
];

describe("ConnectionMap", () => {
  it("renders the map, country rows, blocked pill and DB-IP attribution", () => {
    const html = renderToStaticMarkup(
      createElement(ConnectionMap, {
        countries,
        accounting: true,
        source: "2026-12",
        blocked: ["AU"],
      }),
    );
    expect(html).toContain("Where connections go");
    expect(html).toContain("United States");
    expect(html).toContain("Australia");
    expect(html).toContain("Blocked");
    expect(html).toContain("IP Geolocation by");
    expect(html).toContain("https://db-ip.com");
    expect(html).toContain("2026-12");
    expect(html).toContain("conn-map-marker");
    expect(html).toContain("conn-map-dots");
  });

  it("shows the empty note when there are no countries", () => {
    const html = renderToStaticMarkup(
      createElement(ConnectionMap, { countries: [], accounting: false }),
    );
    expect(html).toContain("No public IPv4 destinations");
  });
});
