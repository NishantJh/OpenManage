import type { WifiPackagePreview } from "../types";

// The page reads these lists with .length and .map; a device or an older server may send null.
export function normalizeWifiPreview(p: WifiPackagePreview): WifiPackagePreview {
  return { ...p, also_upgraded: p.also_upgraded ?? [], checks: p.checks ?? [] };
}
