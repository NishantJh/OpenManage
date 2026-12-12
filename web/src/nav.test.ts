import { describe, expect, it } from "vitest";
import {
  advancedPages,
  deviceTabPath,
  isExpertOnlyPage,
  mergeLegacyPath,
  pages,
  pathOf,
  sectionOf,
} from "./nav";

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

describe("port forwarding page", () => {
  it("has its own address in the Network group and is admin only", async () => {
    const { adminOnlyPages } = await import("./nav");
    expect(pathOf("portForwarding")).toBe("/port-forwarding");
    expect(sectionOf("portForwarding").group).toBe("network");
    expect(adminOnlyPages).toContain("portForwarding");
    expect(pathOf("internetBackup")).toBe("/internet-backup");
    expect(adminOnlyPages).toContain("internetBackup");
  });
});
