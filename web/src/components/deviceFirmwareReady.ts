import type { AttentionItem } from "../types";

// The attention feed is the server's stored verdict that a newer release exists on the device's
// own branch (docs/device-data.md). The device page only needs the key check and the version the
// server already put in the detail line, so opening the update stays one click and no new call.
export type FirmwareReady = { version: string };

const DETAIL = /It runs \S+; (\S+) is available/;

export function firmwareReadyFromAttention(
  items: AttentionItem[] | undefined,
  deviceId: string,
): FirmwareReady | null {
  for (const item of items ?? []) {
    if (item.source !== "firmware" || item.key !== "firmware:" + deviceId) continue;
    const match = DETAIL.exec(item.detail);
    if (match) return { version: match[1] };
  }
  return null;
}
