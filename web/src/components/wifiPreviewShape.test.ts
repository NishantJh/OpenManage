import { expect, it } from "vitest";
import { normalizeWifiPreview } from "./wifiPreviewShape";
import type { WifiPackagePreview } from "../types";

it("turns null lists into empty ones so the page cannot crash", () => {
  const p = normalizeWifiPreview({
    eligible: true,
    also_upgraded: null,
    checks: null,
  } as unknown as WifiPackagePreview);
  expect(p.also_upgraded).toEqual([]);
  expect(p.checks).toEqual([]);
  expect(p.eligible).toBe(true);
});
