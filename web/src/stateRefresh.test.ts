import { describe, expect, it } from "vitest";
import { freshnessText, versionMoved } from "./stateRefresh";

const now = Date.parse("2026-11-15T12:00:00Z");

describe("freshnessText", () => {
  it("says nothing was read yet", () => {
    expect(freshnessText(null, "", now)).toBe("Not read from the devices yet.");
    expect(freshnessText("garbage", "refresh", now)).toBe("Not read from the devices yet.");
  });
  it("names the age and the source in plain words", () => {
    expect(freshnessText("2026-11-15T11:58:00Z", "refresh", now)).toBe(
      "Updated 2 min ago, from a Refresh.",
    );
    expect(freshnessText("2026-11-15T11:59:50Z", "scheduled", now)).toBe(
      "Updated just now, from a scheduled snapshot.",
    );
    expect(freshnessText("2026-11-15T09:00:00Z", "apply", now)).toBe(
      "Updated 3 h ago, from a change you made.",
    );
    expect(freshnessText("2026-11-13T12:00:00Z", "backup", now)).toBe(
      "Updated 2 d ago, from a backup.",
    );
  });
  it("drops an unknown source instead of showing a code", () => {
    expect(freshnessText("2026-11-15T11:58:00Z", "mystery", now)).toBe("Updated 2 min ago.");
  });
});

describe("versionMoved", () => {
  it("reads again only when the number changed", () => {
    expect(versionMoved(null, 4)).toBe(true);
    expect(versionMoved(4, 4)).toBe(false);
    expect(versionMoved(4, 5)).toBe(true);
    expect(versionMoved(4, undefined)).toBe(false);
    expect(versionMoved(4, "5")).toBe(false);
  });
});
