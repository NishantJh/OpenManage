import type { WifiPackagePreview } from "../../types";

// Any installed full wpad (wpad, wpad-openssl/-wolfssl/-mbedtls, or a wpad-mesh-* build) already does
// 802.11k/v/r and SAE. A mesh build is only needed when a mesh is started, and that flow switches it
// itself, so a full build is never offered a swap at add time.
export const isFullWpad = (n: string) => /^wpad(-mesh)?(-(openssl|wolfssl|mbedtls))?$/.test(n);

export type WpadOffer = "none" | "offer" | "nospace" | "wifioff" | "blocked";

// What the add-device card shows for one read-only preview: nothing, the install offer, or a plain
// reason it cannot be installed now (no space, Wi-Fi off, or another failed check).
export function wpadOfferFor(p: WifiPackagePreview): {
  state: WpadOffer;
  blocker: string;
  noInternet?: boolean;
} {
  if (p.full || isFullWpad(p.current_package)) return { state: "none", blocker: "" };
  if (p.eligible) return { state: "offer", blocker: "" };
  const failed = (p.checks ?? []).filter((c) => c.status === "failed");
  if (failed.some((c) => /space/.test(c.name))) return { state: "nospace", blocker: "" };
  if (failed.some((c) => /Wi-Fi is up/.test(c.name))) return { state: "wifioff", blocker: "" };
  if (failed.length) {
    // These checks need the device's package servers, so a failure there usually means the
    // device has no internet right now. Say so and let the user check again.
    const noInternet = failed.some((c) => /dependency simulation|download/.test(c.name));
    return { state: "blocked", blocker: failed[0].detail, noInternet };
  }
  return { state: "none", blocker: "" };
}
