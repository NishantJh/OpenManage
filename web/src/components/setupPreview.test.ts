import { describe, expect, it } from "vitest";
import { groupItems } from "./SetupPreview";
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
