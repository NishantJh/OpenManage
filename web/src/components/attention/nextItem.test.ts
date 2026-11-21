import { describe, expect, it } from "vitest";
import { nextItemLabel } from "./nextItem";

const item = (title: string) => ({ title });

describe("nextItemLabel", () => {
  it("has no line when nothing waits", () => {
    expect(nextItemLabel([], 0)).toBeUndefined();
  });

  it("has no line on the only item", () => {
    expect(nextItemLabel([item("Garage AP is offline")], 0)).toBeUndefined();
  });

  it("names the item after the current one", () => {
    const items = [item("Address conflict"), item("Garage AP is offline"), item("Update ready")];
    expect(nextItemLabel(items, 0)).toBe("Next: Garage AP is offline");
    expect(nextItemLabel(items, 1)).toBe("Next: Update ready");
  });

  it("has no line on the last item of a long list", () => {
    const items = Array.from({ length: 12 }, (_, i) => item(`Item ${i + 1}`));
    expect(nextItemLabel(items, 10)).toBe("Next: Item 12");
    expect(nextItemLabel(items, 11)).toBeUndefined();
  });

  it("keeps a long name whole for the page to shorten", () => {
    const long = "The living room access point that we moved behind the television in November";
    expect(nextItemLabel([item("One"), item(long)], 0)).toBe(`Next: ${long}`);
  });
});
