// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderHook, act, waitFor } from "@testing-library/react";
import { useUIPrefs } from "./useUIPrefs";
import type { UIPrefs } from "./useUIPrefs";
import * as api from "./api";

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const basePrefs: UIPrefs = {
  fine_tune_open: false,
  pins: [],
  home_order: [],
  home_hidden: [],
  table_cols: {},
};

describe("useUIPrefs race handling", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("ignores stale out-of-order PUT responses so newer saves are not clobbered", async () => {
    const firstPut = deferred<UIPrefs>();
    const secondPut = deferred<UIPrefs>();
    let putCount = 0;

    vi.spyOn(api, "apiJSON").mockImplementation((_path, method) => {
      if (method === "GET") return Promise.resolve(basePrefs);
      putCount += 1;
      return putCount === 1 ? firstPut.promise : secondPut.promise;
    });

    const { result } = renderHook(() => useUIPrefs());
    await waitFor(() => expect(result.current.prefs.fine_tune_open).toBe(false));

    let p1!: Promise<void>;
    let p2!: Promise<void>;
    act(() => {
      p1 = result.current.setFineTuneOpen(true);
      p2 = result.current.setFineTuneOpen(false);
    });

    // Second save completes first with fine_tune_open=false.
    await act(async () => {
      secondPut.resolve({ ...basePrefs, fine_tune_open: false });
      await p2;
    });
    expect(result.current.prefs.fine_tune_open).toBe(false);

    // First (stale) save resolves later with fine_tune_open=true; must NOT overwrite newer state.
    await act(async () => {
      firstPut.resolve({ ...basePrefs, fine_tune_open: true });
      await p1;
    });
    expect(result.current.prefs.fine_tune_open).toBe(false);
  });

  it("does not roll back newer state when an older save fails", async () => {
    const firstPut = deferred<UIPrefs>();
    const secondPut = deferred<UIPrefs>();
    let putCount = 0;

    vi.spyOn(api, "apiJSON").mockImplementation((_path, method) => {
      if (method === "GET") return Promise.resolve(basePrefs);
      putCount += 1;
      return putCount === 1 ? firstPut.promise : secondPut.promise;
    });

    const { result } = renderHook(() => useUIPrefs());
    await waitFor(() => expect(result.current.prefs.fine_tune_open).toBe(false));

    let p1!: Promise<void>;
    let p2!: Promise<void>;
    act(() => {
      p1 = result.current.setFineTuneOpen(true);
      p2 = result.current.setFineTuneOpen(true);
    });

    await act(async () => {
      secondPut.resolve({ ...basePrefs, fine_tune_open: true });
      await p2;
    });
    expect(result.current.prefs.fine_tune_open).toBe(true);

    await act(async () => {
      firstPut.reject(new Error("stale failure"));
      await p1;
    });
    expect(result.current.prefs.fine_tune_open).toBe(true);
  });
});
