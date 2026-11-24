import { describe, expect, it } from "vitest";
import { advancedPages, deviceTabPath, pages, pathOf, sectionOf } from "./nav";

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

  it("has unique paths that start with a slash", () => {
    const paths = pages.map((p) => p.path);
    expect(new Set(paths).size).toBe(paths.length);
    for (const path of paths) {
      expect(path.startsWith("/")).toBe(true);
    }
  });
});
