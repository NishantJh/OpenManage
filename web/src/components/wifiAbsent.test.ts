import { describe, expect, it } from "vitest";
import { showWifiAbsentCard } from "./wifiAbsent";

describe("showWifiAbsentCard", () => {
  it("stays quiet for a device with radios", () => {
    expect(showWifiAbsentCard({ wifiAbsent: false, radiosKnown: true, radios: 2 })).toBe(false);
  });
  it("offers the card when the snapshot has no radios", () => {
    expect(showWifiAbsentCard({ wifiAbsent: false, radiosKnown: true, radios: 0 })).toBe(true);
  });
  it("offers the card when the user already set it, so it can be undone", () => {
    expect(showWifiAbsentCard({ wifiAbsent: true, radiosKnown: true, radios: 2 })).toBe(true);
    expect(showWifiAbsentCard({ wifiAbsent: true, radiosKnown: false, radios: 0 })).toBe(true);
  });
  it("stays quiet until a snapshot is known", () => {
    expect(showWifiAbsentCard({ wifiAbsent: false, radiosKnown: false, radios: 0 })).toBe(false);
  });
});
