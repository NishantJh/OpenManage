import { afterEach, describe, expect, it, vi } from "vitest";
import { isFresh, readDevice } from "./liveRead";

const apiJSON = vi.hoisted(() => vi.fn());
vi.mock("./api", () => ({ apiJSON }));

afterEach(() => apiJSON.mockReset());

describe("isFresh", () => {
  const now = Date.parse("2026-01-01T00:01:00Z");
  it("is false with no stored read", () => {
    expect(isFresh(undefined, now)).toBe(false);
    expect(isFresh("0001-01-01T00:00:00Z", now)).toBe(false);
  });
  it("is true only for a few seconds", () => {
    expect(isFresh("2026-01-01T00:00:50Z", now)).toBe(true);
    expect(isFresh("2026-01-01T00:00:40Z", now)).toBe(false);
  });
});

describe("readDevice", () => {
  it("shares one running read and starts a new one after it ends", async () => {
    apiJSON.mockResolvedValue({ ok: true });
    const first = readDevice("/a", "no");
    expect(readDevice("/a", "no")).toBe(first);
    await first;
    await readDevice("/a", "no");
    expect(apiJSON).toHaveBeenCalledTimes(2);
  });
  it("forgets a failed read", async () => {
    apiJSON.mockRejectedValueOnce(new Error("down")).mockResolvedValue({});
    await expect(readDevice("/b", "no")).rejects.toThrow("down");
    await readDevice("/b", "no");
    expect(apiJSON).toHaveBeenCalledTimes(2);
  });
});
