import type { WifiPackagePreview } from "../../types";

export type WpadOffer = "none" | "offer" | "nospace" | "wifioff" | "blocked";

// What the add-device card shows for one read-only preview: nothing, the install offer, or a plain
// reason it cannot be installed now (no space, Wi-Fi off, or another failed check).
export function wpadOfferFor(p: WifiPackagePreview): { state: WpadOffer; blocker: string } {
  if (p.full || /^wpad-mesh-/.test(p.current_package)) return { state: "none", blocker: "" };
  if (p.eligible) return { state: "offer", blocker: "" };
  const failed = (p.checks ?? []).filter((c) => c.status === "failed");
  if (failed.some((c) => /space/.test(c.name))) return { state: "nospace", blocker: "" };
  if (failed.some((c) => /Wi-Fi is up/.test(c.name))) return { state: "wifioff", blocker: "" };
  if (failed.length) return { state: "blocked", blocker: failed[0].detail };
  return { state: "none", blocker: "" };
}
