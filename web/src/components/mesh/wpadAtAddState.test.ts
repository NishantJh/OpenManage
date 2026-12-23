import { describe, expect, it, vi } from "vitest";
import { wpadOfferFor } from "./wpadAtAddState";
import type { WifiPackagePreview } from "../../types";

const base = {
  full: false,
  eligible: false,
  current_package: "wpad-basic-mbedtls",
  checks: [],
} as unknown as WifiPackagePreview;
const chk = (name: string, status: string, detail = "d") => ({ name, status, detail });

describe("wpadOfferFor", () => {
  it("says nothing on a device without a Wi-Fi radio", () => {
    expect(wpadOfferFor({ ...base, no_radios: true, eligible: true }).state).toBe("none");
  });
  it("offers when eligible", () => {
    expect(wpadOfferFor({ ...base, eligible: true }).state).toBe("offer");
  });
  it("is silent when a full build is already there", () => {
    expect(wpadOfferFor({ ...base, current_package: "wpad-mesh-openssl" }).state).toBe("none");
  });
  it("is silent for any full wpad, even when eligible for the mesh build", () => {
    for (const n of ["wpad-openssl", "wpad-wolfssl", "wpad-mbedtls", "wpad", "wpad-mesh-wolfssl"])
      expect(wpadOfferFor({ ...base, eligible: true, current_package: n }).state).toBe("none");
    expect(
      wpadOfferFor({ ...base, eligible: true, current_package: "wpad-basic-openssl" }).state,
    ).toBe("offer");
  });
  it("says Wi-Fi is off instead of showing nothing", () => {
    const p = { ...base, checks: [chk("Wi-Fi is up", "failed")] } as WifiPackagePreview;
    expect(wpadOfferFor(p).state).toBe("wifioff");
  });
  it("names no space and other blockers", () => {
    const space = { ...base, checks: [chk("flash space", "failed")] } as WifiPackagePreview;
    expect(wpadOfferFor(space).state).toBe("nospace");
    const other = { ...base, checks: [chk("device probe", "failed", "could not read")] };
    expect(wpadOfferFor(other as WifiPackagePreview)).toEqual({
      state: "blocked",
      blocker: "could not read",
      noInternet: false,
    });
  });
  it("says no internet when a package-server check failed", () => {
    const p = { ...base, checks: [chk("full package download", "failed", "x")] };
    expect(wpadOfferFor(p as WifiPackagePreview).noInternet).toBe(true);
  });
});

describe("runWifiSwapJob failure paths", () => {
  it("returns a sentence-terminated failure and calls back each step", async () => {
    vi.resetModules();
    const calls: string[] = [];
    vi.doMock("../../api", () => ({
      apiJSON: async (_u: string, method: string) => {
        calls.push(method);
        return method === "POST"
          ? { id: 7, status: "running", detail: "" }
          : [
              {
                id: 7,
                status: "failed",
                step: "refreshing the package lists",
                detail: "Not changed. This device has no internet connection",
              },
            ];
      },
    }));
    vi.useFakeTimers();
    const { runWifiSwapJob } = await import("./wifiSwapJob");
    const steps: string[] = [];
    const p = runWifiSwapJob("d1", "wpad-mesh-openssl", (s) => steps.push(s));
    await vi.advanceTimersByTimeAsync(3100);
    const msg = await p;
    vi.useRealTimers();
    expect(msg).toBe(
      "Not changed. This device has no internet connection. The old software was kept or restored.",
    );
    expect(steps).toEqual(["refreshing the package lists"]);
    expect(calls).toEqual(["POST", "GET"]);
  });
  it("resolves empty on success", async () => {
    vi.resetModules();
    vi.doMock("../../api", () => ({
      apiJSON: async () => ({ id: 1, status: "done", detail: "" }),
    }));
    const { runWifiSwapJob } = await import("./wifiSwapJob");
    expect(await runWifiSwapJob("d1", "wpad-mesh-openssl")).toBe("");
  });
});
