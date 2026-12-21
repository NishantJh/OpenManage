import { describe, expect, it } from "vitest";
import {
  advancedPages,
  deviceTabPath,
  hubTabLinks,
  isExpertOnlyPage,
  LIVE_CONNECTIONS_PATH,
  mergeLegacyPath,
  pages,
  pathOf,
  resolveLegacyPath,
  sectionOf,
  sections,
} from "./nav";
import { filterItems } from "./components/ui/palette";

describe("deviceTabPath", () => {
  it("builds the overview address", () => {
    expect(deviceTabPath("abc", "overview")).toBe("/devices/abc");
  });

  it("builds the backups address", () => {
    expect(deviceTabPath("abc", "backups")).toBe("/devices/abc/backups");
  });

  it("builds the updates address", () => {
    expect(deviceTabPath("abc", "updates")).toBe("/devices/abc/updates");
  });

  it("builds the status and tools addresses", () => {
    expect(deviceTabPath("abc", "status")).toBe("/devices/abc/status");
    expect(deviceTabPath("abc", "tools")).toBe("/devices/abc/tools");
  });

  it("keeps the settings tab on its own address", () => {
    expect(deviceTabPath("abc", "settings")).toBe("/settings/abc");
  });
});

describe("pathOf", () => {
  for (const page of pages) {
    it(`returns the path for ${page.key}`, () => {
      expect(pathOf(page.key)).toBe(page.path);
    });
  }
});

describe("sectionOf", () => {
  for (const page of pages) {
    it(`finds a section that lists ${page.key}`, () => {
      expect(sectionOf(page.key).pages).toContain(page.key);
    });
  }
});

describe("page tables", () => {
  it("lists only real page keys as advanced pages", () => {
    const keys = new Set(pages.map((p) => p.key));
    for (const key of advancedPages) {
      expect(keys.has(key)).toBe(true);
    }
  });

  it("marks exactly the advanced pages as expert-only", () => {
    for (const page of pages) {
      expect(isExpertOnlyPage(page.key)).toBe(advancedPages.includes(page.key));
    }
    expect(isExpertOnlyPage("firmwareRollouts")).toBe(true);
    expect(isExpertOnlyPage("firmware")).toBe(false);
  });

  it("has unique paths that start with a slash", () => {
    const paths = pages.map((p) => p.path);
    expect(new Set(paths).size).toBe(paths.length);
    for (const path of paths) {
      expect(path.startsWith("/")).toBe(true);
    }
  });
});

describe("mergeLegacyPath", () => {
  it("merges query parameters with & when the target already has a query string", () => {
    expect(mergeLegacyPath("/preferences?tab=people", "?stress&expert", "")).toBe(
      "/preferences?tab=people&stress&expert",
    );
  });

  it("keeps search and hash intact when the target has no query string", () => {
    expect(mergeLegacyPath("/wifi", "?tab=roaming", "#top")).toBe("/wifi?tab=roaming#top");
    expect(mergeLegacyPath("/preferences?tab=people", "", "#top")).toBe(
      "/preferences?tab=people#top",
    );
  });
});

describe("task hubs shell (H0)", () => {
  it("keeps sidebar at 12 items across overview, network, and system", () => {
    expect(sections.length).toBe(12);
    expect(sections.filter((s) => s.group === "overview").map((s) => s.label)).toEqual([
      "Home",
      "Devices",
      "Map",
      "Usage",
    ]);
    expect(sections.filter((s) => s.group === "network").map((s) => s.label)).toEqual([
      "Wi-Fi & mesh",
      "Guest Wi-Fi",
      "Internet",
      "Local network",
      "Security",
    ]);
    expect(sections.filter((s) => s.group === "system").map((s) => s.label)).toEqual([
      "Updates",
      "Health & logs",
      "Settings",
    ]);
  });

  it("redirects every moved route and keeps older chains working", () => {
    expect(resolveLegacyPath("/addresses")).toBe("/local-network");
    expect(resolveLegacyPath("/addresses", "?tab=reservations")).toBe(
      "/local-network?tab=reservations",
    );
    expect(resolveLegacyPath("/port-forwarding")).toBe("/security?tab=port-forwarding");
    expect(resolveLegacyPath("/checks")).toBe("/health?tab=checks");
    expect(resolveLegacyPath("/activity")).toBe("/health?tab=activity");
    expect(resolveLegacyPath("/network")).toBe("/floor-plan?tab=picture");
    expect(resolveLegacyPath("/network/plan")).toBe("/local-network?tab=segments");
    expect(resolveLegacyPath("/network/path-test")).toBe("/local-network?tab=path-test");
    expect(resolveLegacyPath("/monitoring")).toBe("/health?tab=checks");
    expect(resolveLegacyPath("/access")).toBe("/health?tab=activity");
    expect(resolveLegacyPath("/checks", "?stress&expert", "#top")).toBe(
      "/health?tab=checks&stress&expert#top",
    );
  });

  it("exposes hub tabs in the command palette", () => {
    const items = hubTabLinks.map((t) => ({
      id: t.id,
      group: "Go to" as const,
      label: t.label,
      hint: t.hint,
      keywords: t.keywords,
      run: () => {},
    }));
    expect(filterItems(items, "network picture").map((i) => i.id)).toContain("tab-map-picture");
    expect(filterItems(items, "port forwarding").map((i) => i.id)).toContain(
      "tab-security-port-forwarding",
    );
    expect(filterItems(items, "segments").map((i) => i.id)).toContain("tab-local-segments");
    expect(filterItems(items, "vlan").map((i) => i.id)).toContain("tab-local-segments");
    expect(filterItems(items, "checks").map((i) => i.id)).toContain("tab-health-checks");
    expect(filterItems(items, "activity").map((i) => i.id)).toContain("tab-health-activity");
    expect(filterItems(items, "path test").map((i) => i.id)).toContain("tab-local-path-test");
    expect(filterItems(items, "live connections").map((i) => i.id)).toContain("tab-map-live");
    expect(hubTabLinks.find((t) => t.id === "tab-map-live")?.path).toBe(LIVE_CONNECTIONS_PATH);
  });

  it("points live connections entry points at the Map tab", () => {
    expect(LIVE_CONNECTIONS_PATH).toBe("/floor-plan?tab=live");
  });
});
