import { describe, expect, it } from "vitest";
import type { AttentionItem } from "../types";
import { firmwareReadyFromAttention } from "./deviceFirmwareReady";

const item = (key: string, detail: string, source = "firmware"): AttentionItem => ({
  key,
  severity: "note",
  source,
  title: "Firmware update available",
  detail,
  evidence: {},
  action: { kind: "navigate", path: "/firmware" },
  since: "2026-11-21T00:00:00Z",
  dismissible: true,
});

describe("firmwareReadyFromAttention", () => {
  it("reads the version from the attention detail", () => {
    expect(
      firmwareReadyFromAttention(
        [item("firmware:d2", "It runs 24.10.4; 24.10.5 is available on the same release branch.")],
        "d2",
      ),
    ).toEqual({ version: "24.10.5" });
  });

  it("ignores other devices and other sources", () => {
    expect(
      firmwareReadyFromAttention(
        [
          item("firmware:d3", "It runs 24.10.4; 24.10.5 is available."),
          item("firmware:d2", "It runs 24.10.4; 24.10.5 is available.", "devices"),
        ],
        "d2",
      ),
    ).toBeNull();
  });

  it("stays quiet when the detail has no version", () => {
    expect(
      firmwareReadyFromAttention([item("firmware:d2", "A new release exists.")], "d2"),
    ).toBeNull();
    expect(firmwareReadyFromAttention(undefined, "d2")).toBeNull();
  });

  it("finds the right device among many long-named devices", () => {
    const items = Array.from({ length: 5 }, (_, i) =>
      item(
        "firmware:stress" + i,
        "It runs 24.10.4; 24.10." + (5 + i) + " is available on the same release branch.",
      ),
    );
    expect(firmwareReadyFromAttention(items, "stress4")).toEqual({ version: "24.10.9" });
  });
});
