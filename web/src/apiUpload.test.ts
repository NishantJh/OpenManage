// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { apiFetch, onUnauthorized } from "./api";

const originalFetch = globalThis.fetch;

afterEach(() => {
  globalThis.fetch = originalFetch;
});

describe("apiFetch binary/FormData uploads", () => {
  it("passes FormData through without JSON Content-Type and dispatches unauthorized on 401", async () => {
    document.cookie = "om_csrf=test-csrf-token";
    const fetchSpy = vi
      .fn()
      .mockResolvedValue(
        new Response(JSON.stringify({ error: "unauthorized" }), {
          status: 401,
          headers: { "Content-Type": "application/json" },
        }),
      );
    globalThis.fetch = fetchSpy as unknown as typeof fetch;

    const unauth = vi.fn();
    const off = onUnauthorized(unauth);
    const form = new FormData();
    form.append("file", new Blob(["abc"]), "pkg.ipk");

    await apiFetch("/api/package-sources", "POST", form);
    off();

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [, init] = fetchSpy.mock.calls[0];
    expect(init.body).toBe(form);
    expect(init.headers["Content-Type"]).toBeUndefined();
    expect(init.headers["X-CSRF-Token"]).toBe("test-csrf-token");
    expect(unauth).toHaveBeenCalledTimes(1);
  });

  it("passes Blob bodies directly without JSON stringifying", async () => {
    const fetchSpy = vi
      .fn()
      .mockResolvedValue(new Response(JSON.stringify({ ok: true }), { status: 200 }));
    globalThis.fetch = fetchSpy as unknown as typeof fetch;

    const blob = new Blob(["png-bytes"], { type: "image/png" });
    await apiFetch("/api/floor-plan/image", "PUT", blob);

    const [, init] = fetchSpy.mock.calls[0];
    expect(init.body).toBe(blob);
    expect(init.headers["Content-Type"]).toBeUndefined();
  });
});
