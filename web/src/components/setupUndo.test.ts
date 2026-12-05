import { describe, expect, it } from "vitest";
import { setupUndoNeedsName, setupUndoOffered, undoOutcomeText } from "./SetupUndo";

const run = (o = {}) => ({
  id: 1,
  status: "done",
  stages: [
    { name: "Device and radios", status: "applied" },
    { name: "Network address", status: "skipped" },
  ],
  undo_ids: [3, 2],
  can_undo: true,
  ...o,
});

describe("setup undo", () => {
  it("offers undo only when the server says the newest batch can go back", () => {
    expect(setupUndoOffered(run())).toBe(true);
    expect(setupUndoOffered(run({ can_undo: false }))).toBe(false);
    expect(setupUndoOffered(run({ undo_ids: [] }))).toBe(false);
    expect(setupUndoOffered(run({ status: "applying" }))).toBe(false);
    expect(setupUndoOffered(null)).toBe(false);
  });
  it("asks for the device name only when the address stage applied", () => {
    expect(setupUndoNeedsName(run() as never)).toBe(false);
    expect(
      setupUndoNeedsName(
        run({ stages: [{ name: "Network address", status: "applied" }] }) as never,
      ),
    ).toBe(true);
  });
  it("words the result", () => {
    expect(undoOutcomeText("applied", "ok")).toBe("ok");
    expect(undoOutcomeText("rolled_back", "x")).toBe("Rolled back: x");
    expect(undoOutcomeText("failed", "x")).toBe("Not applied: x");
  });
});
