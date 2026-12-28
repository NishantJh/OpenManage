import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { IpamAddress } from "../types";
import DeviceName, { marksFor } from "./DeviceName";

const row = (ip: string, mac_hint: string, vendor?: string, type?: string) =>
  ({ ip, mac_hint, vendor, type }) as IpamAddress;

describe("device name with marks", () => {
  it("shows the type icon, the name and the maker logo like the Clients list", () => {
    const html = renderToStaticMarkup(
      createElement(DeviceName, { vendor: "Apple", type: "phone" }, "My phone"),
    );
    expect(html).toContain("ui-client-type-phone");
    expect(html).toContain("My phone");
    expect(html).toContain('aria-label="Apple"');
  });

  it("keeps the logo beside the name, above further lines", () => {
    const html = renderToStaticMarkup(
      createElement(DeviceName, { vendor: "Apple", extra: "second line" }, "My phone"),
    );
    expect(html.indexOf("ui-brand-badge")).toBeLessThan(html.indexOf("second line"));
  });

  it("shows the neutral icon and no logo for an unknown maker", () => {
    const html = renderToStaticMarkup(createElement(DeviceName, {}, "box7"));
    expect(html).toContain("ui-client-type-other");
    expect(html).not.toContain("ui-brand-badge");
  });

  it("finds marks by address and hint, and never guesses between makers", () => {
    const rows = [
      row("10.0.0.2", "aa:bb:cc:••:••:••", "Apple", "phone"),
      row("10.0.0.3", "aa:bb:cc:••:••:••", "Apple", "tv"),
      row("10.0.0.4", "dd:ee:ff:••:••:••", "Sony", "tv"),
      row("10.0.0.5", "dd:ee:ff:••:••:••", "LG", "tv"),
    ];
    expect(marksFor(rows, "10.0.0.3")).toEqual({ vendor: "Apple", type: "tv" });
    // The address now belongs to another device than the logged one.
    expect(marksFor(rows, "10.0.0.4", "aa:bb:cc:••:••:••")).toEqual({ vendor: "Apple" });
    expect(marksFor(rows, "10.0.0.9", "dd:ee:ff:••:••:••")).toEqual({});
    expect(marksFor(rows, "10.0.0.9")).toEqual({});
  });
});
