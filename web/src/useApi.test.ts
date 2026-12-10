// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { useApi } from "./useApi";
import * as api from "./api";

describe("useApi abort and race handling", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("aborts in-flight request on unmount and on path change", async () => {
    const signals: AbortSignal[] = [];
    vi.spyOn(api, "apiJSON").mockImplementation((path, _method, _body, _fb, opts) => {
      if (opts?.signal) signals.push(opts.signal);
      return new Promise((resolve) => {
        if (path === "/api/b") resolve({ id: "b" });
      });
    });

    const { result, rerender, unmount } = renderHook(({ path }) => useApi<{ id: string }>(path), {
      initialProps: { path: "/api/a" },
    });

    expect(signals).toHaveLength(1);
    expect(signals[0].aborted).toBe(false);

    rerender({ path: "/api/b" });
    expect(signals[0].aborted).toBe(true);
    await waitFor(() => expect(result.current.data).toEqual({ id: "b" }));

    rerender({ path: "/api/c" });
    const cSignal = signals[signals.length - 1];
    expect(cSignal.aborted).toBe(false);
    unmount();
    expect(cSignal.aborted).toBe(true);
  });
});
