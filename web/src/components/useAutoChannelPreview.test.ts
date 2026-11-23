import { describe, expect, test } from "vitest";
import { autoChannelOutcome } from "./useAutoChannelPreview";
import type { AutoChannelRun } from "../types";

const run = (patch: Partial<AutoChannelRun>): AutoChannelRun => ({
  id: 4,
  status: "running",
  created_at: "2026-11-23T10:00:00Z",
  ...patch,
});

describe("autoChannelOutcome", () => {
  test("a running check keeps the card in the checking state", () => {
    expect(autoChannelOutcome(run({ status: "running" }))).toEqual({
      run: run({ status: "running" }),
      checking: true,
      error: "",
      preview: null,
    });
  });

  test("a failed check shows its device reason, or the fallback", () => {
    expect(
      autoChannelOutcome(run({ status: "failed", detail: "Hallway AP: unreachable" })).error,
    ).toBe("Hallway AP: unreachable");
    expect(autoChannelOutcome(run({ status: "failed" })).error).toBe("Could not check channels");
  });

  test("a done check shows the stored report", () => {
    const preview = {
      radios: [
        {
          device_id: "d1",
          device_name: "Living room AP",
          radio: "radio1",
          band: "5g",
          channel: 36,
          action: "keep",
          cost_now: 1,
          cost_best: 1,
          reason: "ok",
          clients: 0,
        },
      ],
      applied: 0,
      note: "Nothing was changed.",
    };
    const got = autoChannelOutcome(run({ status: "done", result: preview }));
    expect(got.checking).toBe(false);
    expect(got.error).toBe("");
    expect(got.preview).toEqual(preview);
  });

  test("a done check without a stored report still renders an empty result", () => {
    expect(autoChannelOutcome(run({ status: "done" })).preview).toEqual({ radios: [], applied: 0 });
  });
});
