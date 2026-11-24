import { describe, expect, it } from "vitest";
import { shouldFinishOnClose } from "./addApWizardClose";

describe("shouldFinishOnClose", () => {
  it("keeps a plain close before the device exists", () => {
    expect(shouldFinishOnClose(null, 1)).toBe(false);
    expect(shouldFinishOnClose(null, 2)).toBe(false);
  });
  it("finishes once the device has been added", () => {
    expect(shouldFinishOnClose({ id: "d1" }, 2)).toBe(false);
    expect(shouldFinishOnClose({ id: "d1" }, 3)).toBe(true);
    expect(shouldFinishOnClose({ id: "d1" }, 4)).toBe(true);
  });
});
