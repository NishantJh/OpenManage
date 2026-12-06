import { describe, expect, it } from "vitest";
import { focusAfterClose } from "./dialog";

function element(connected: boolean) {
  return { isConnected: connected } as unknown as HTMLElement;
}

describe("focusAfterClose", () => {
  it("restores focus to the trigger when it is still in the document", () => {
    const trigger = element(true);
    const fallback = element(true);
    expect(focusAfterClose(trigger, fallback)).toBe(trigger);
  });

  it("uses the app landmark when the trigger was removed", () => {
    const trigger = element(false);
    const fallback = element(true);
    expect(focusAfterClose(trigger, fallback)).toBe(fallback);
  });

  it("uses the app landmark when there was no trigger", () => {
    const fallback = element(true);
    expect(focusAfterClose(null, fallback)).toBe(fallback);
  });

  it("returns null when neither the trigger nor the landmark exists", () => {
    expect(focusAfterClose(null, null)).toBeNull();
  });
});
