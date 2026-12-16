import { describe, expect, it } from "vitest";
import {
  coalescedRunner,
  freshnessText,
  sourceWords,
  userFactText,
  versionMoved,
} from "./stateRefresh";

const now = Date.parse("2026-11-15T12:00:00Z");

describe("freshnessText", () => {
  it("says nothing was read yet", () => {
    expect(freshnessText(null, "", now)).toBe("Not read from the devices yet.");
    expect(freshnessText("garbage", "refresh", now)).toBe("Not read from the devices yet.");
  });
  it("names the age and the source in plain words", () => {
    expect(freshnessText("2026-11-15T11:58:00Z", "refresh", now)).toBe(
      "Updated 2 min ago, from a refresh.",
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
  it("maps a read source to plain words for settings", () => {
    expect(sourceWords("poll")).toBe("the regular check");
    expect(sourceWords("refresh")).toBe("a refresh");
    expect(sourceWords("mystery")).toBe("");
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

describe("userFactText", () => {
  const facts = [
    { kind: "ipam_note", key: "192.168.1.9", updated_at: "2026-11-03T10:00:00", updated_by: "sam" },
  ];
  it("says who set it", () => {
    expect(userFactText(facts, "ipam_note", "192.168.1.9", "sam")).toBe("You set this, 3 Nov.");
    expect(userFactText(facts, "ipam_note", "192.168.1.9", "kim")).toBe("Set by sam, 3 Nov.");
    expect(userFactText(facts, "ipam_note", "192.168.1.9")).toBe("Set by sam, 3 Nov.");
  });
  it("is empty when the user never set it", () => {
    expect(userFactText(facts, "ipam_note", "192.168.1.10", "sam")).toBe("");
    expect(userFactText(undefined, "ipam_note", "x")).toBe("");
    expect(userFactText([{ kind: "a", key: "b", updated_at: "garbage" }], "a", "b")).toBe("");
  });
});

describe("coalescedRunner", () => {
  it("runs once more, not in parallel, when asked during a run", async () => {
    let active = 0;
    let maxActive = 0;
    let runs = 0;
    let release: () => void = () => {};
    const call = coalescedRunner(async () => {
      runs++;
      active++;
      maxActive = Math.max(maxActive, active);
      await new Promise<void>((r) => (release = r));
      active--;
    });
    const first = call();
    void call();
    void call();
    expect(runs).toBe(1);
    release();
    await first;
    await Promise.resolve();
    expect(runs).toBe(2);
    release();
    await Promise.resolve();
    expect(maxActive).toBe(1);
  });
});
