import { describe, expect, it } from "vitest";
import { nextToastItems, type ToastItem } from "./Toast";

describe("nextToastItems", () => {
  it("replaces an older action toast when a new action toast arrives", () => {
    const noop = () => {};
    let list: ToastItem[] = [];
    list = nextToastItems(list, { id: 1, text: "Info", tone: "info" });
    list = nextToastItems(list, {
      id: 2,
      text: "First move",
      tone: "ok",
      action: { label: "Undo", run: noop },
    });
    list = nextToastItems(list, {
      id: 3,
      text: "Second move",
      tone: "ok",
      action: { label: "Undo", run: noop },
    });
    expect(list.map((t) => t.id)).toEqual([1, 3]);
    expect(list.filter((t) => t.action)).toHaveLength(1);
    expect(list[1].text).toBe("Second move");
  });

  it("keeps at most 3 non-action toasts", () => {
    let list: ToastItem[] = [];
    for (let i = 1; i <= 4; i++) {
      list = nextToastItems(list, { id: i, text: `msg ${i}`, tone: "info" });
    }
    expect(list.map((t) => t.id)).toEqual([2, 3, 4]);
  });
});
