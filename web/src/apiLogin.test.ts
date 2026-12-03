import { afterEach, describe, expect, it, vi } from "vitest";
import { apiJSON } from "./api";

function answer(status: number, body: unknown) {
  vi.stubGlobal(
    "fetch",
    vi.fn(
      async () =>
        new Response(JSON.stringify(body), {
          status,
          headers: { "Content-Type": "application/json" },
        }),
    ),
  );
}
afterEach(() => vi.unstubAllGlobals());

describe("apiJSON 401 handling", () => {
  it("keeps the login error (two-step code needed)", async () => {
    answer(401, { error: "two-step code required", totp_required: true });
    await expect(apiJSON("/api/auth/login", "POST", {}, "x", { csrf: false })).rejects.toThrow(
      "two-step code required",
    );
  });
  it("keeps the login error (wrong password)", async () => {
    answer(401, { error: "invalid username or password" });
    await expect(apiJSON("/api/auth/login", "POST", {}, "x", { csrf: false })).rejects.toThrow(
      "invalid username or password",
    );
  });
  it("still says session expired for other calls", async () => {
    answer(401, { error: "session expired or invalid" });
    await expect(apiJSON("/api/devices")).rejects.toThrow("Your session expired. Sign in again.");
  });
});
