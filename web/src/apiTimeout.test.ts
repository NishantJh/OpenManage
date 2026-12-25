import { afterEach, describe, expect, it, vi } from "vitest";
import { apiFetch, requestLimitMs } from "./api";

afterEach(() => vi.unstubAllGlobals());

describe("request time limit", () => {
  it("ends a request that never answers, in plain words", async () => {
    const saved = requestLimitMs.read;
    requestLimitMs.read = 10;
    vi.stubGlobal("fetch", (_: string, init: RequestInit) => {
      return new Promise((_, reject) =>
        init.signal!.addEventListener("abort", () => reject(init.signal!.reason)),
      );
    });
    await expect(apiFetch("/api/devices")).rejects.toThrow("No answer in time");
    requestLimitMs.read = saved;
  });
});
