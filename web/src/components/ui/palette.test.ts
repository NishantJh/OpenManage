import { describe, expect, it } from "vitest";
import { filterItems, groupItems } from "./palette";
import type { PaletteItem } from "./palette";

const it_ = (
  id: string,
  group: PaletteItem["group"],
  label: string,
  hint = "",
  keywords = "",
): PaletteItem => ({
  id,
  group,
  label,
  hint,
  keywords,
  run: () => {},
});
const items = [
  it_("home", "Go to", "Home"),
  it_("wifi", "Go to", "Wi-Fi", "", "wireless"),
  it_("roll", "Go to", "Rollouts", "Updates"),
  it_("ap", "Devices", "Garage AP", "192.168.1.5"),
  it_("dark", "Actions", "Switch to dark theme"),
];

describe("filterItems", () => {
  it("hides devices when the query is empty", () => {
    expect(filterItems(items, "").map((i) => i.id)).toEqual(["home", "wifi", "roll", "dark"]);
  });
  it("matches label, hint and keywords", () => {
    expect(filterItems(items, "wireless").map((i) => i.id)).toEqual(["wifi"]);
    expect(filterItems(items, "192.168").map((i) => i.id)).toEqual(["ap"]);
    expect(filterItems(items, "updates").map((i) => i.id)).toEqual(["roll"]);
  });
  it("ranks a label that starts with the query first", () => {
    expect(filterItems(items, "ho")[0].id).toBe("home");
  });
  it("needs every word", () => {
    expect(filterItems(items, "garage 99")).toEqual([]);
  });
  it("respects the limit", () => {
    expect(filterItems(items, "", 2)).toHaveLength(2);
  });
});

describe("groupItems", () => {
  it("keeps a fixed group order and drops empty groups", () => {
    const g = groupItems([items[4], items[0]]);
    expect(g.map((x) => x.group)).toEqual(["Go to", "Actions"]);
  });
});
