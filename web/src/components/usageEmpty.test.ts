import { describe, expect, test } from "vitest";
import { usageEmptyTitle } from "./usageEmpty";

describe("usage empty state", () => {
  test("tracking off explains how to start", () => {
    expect(usageEmptyTitle(false, false)).toContain("Usage tracking is off");
  });

  test("a baseline read explains the short wait", () => {
    const text = usageEmptyTitle(true, true);
    expect(text).toContain("Collecting");
    expect(text).toContain("about a minute");
  });

  test("no baseline read does not claim collecting", () => {
    expect(usageEmptyTitle(true, false)).not.toContain("Collecting");
  });
});
