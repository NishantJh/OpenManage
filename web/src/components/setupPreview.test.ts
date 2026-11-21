import { describe, expect, it } from "vitest";
import { groupItems, nextApProfile, runHeadline, stageWord } from "./SetupPreview";
import type { SetupItem } from "./SetupPreview";

const mk = (key: string, group: string): SetupItem => ({
  key,
  group,
  label: key,
  before: "",
  after: "",
  reason: "",
});

describe("groupItems", () => {
  it("keeps first-seen group order and item order", () => {
    const g = groupItems([mk("a", "Wi-Fi"), mk("b", "Network"), mk("c", "Wi-Fi")]);
    expect(g.map(([n]) => n)).toEqual(["Wi-Fi", "Network"]);
    expect(g[0][1].map((i) => i.key)).toEqual(["a", "c"]);
  });
});

describe("nextApProfile", () => {
  it("is null with no other access point", () => {
    expect(nextApProfile(null)).toBeNull();
    expect(nextApProfile({ plan: {} as never, conflicts: [] })).toBeNull();
  });
  it("gives country and Wi-Fi names from the other access points", () => {
    const v = { plan: {} as never, conflicts: [], profile: { Country: "GB", SSIDs: ["Home"] } };
    expect(nextApProfile(v)).toEqual({ country: "GB", ssids: ["Home"] });
  });
});

describe("setup run words", () => {
  it("says what happened in plain words", () => {
    const run = { id: 1, detail: "", stages: [] };
    expect(runHeadline({ ...run, status: "done" }).tone).toBe("ok");
    expect(runHeadline({ ...run, status: "partial" }).tone).toBe("warn");
    expect(runHeadline({ ...run, status: "failed" }).tone).toBe("error");
    expect(stageWord("applied")).toBe("done");
    expect(stageWord("skipped")).toBe("not needed");
    expect(stageWord("waiting")).toBe("waiting");
  });
});
