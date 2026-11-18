import { describe, expect, it } from "vitest";
import { radarLine } from "./radarLine";

const now = Date.UTC(2026, 10, 17, 20, 0, 0);
const ago = (ms: number) => new Date(now - ms).toISOString();

describe("radarLine", () => {
  it("says one time for a single detection", () => {
    expect(radarLine({ channel: 52, count: 1, last_seen: ago(120000) }, now)).toBe(
      "Radar seen 1 time on channel 52, last 2 min ago.",
    );
  });
  it("says times for several detections", () => {
    expect(radarLine({ channel: 52, count: 3, last_seen: ago(120000) }, now)).toBe(
      "Radar seen 3 times on channel 52, last 2 min ago.",
    );
  });
  it("says at least at one hundred or more", () => {
    expect(radarLine({ channel: 100, count: 100, last_seen: ago(3 * 3600000) }, now)).toBe(
      "Radar seen at least 100 times on channel 100, last 3 h ago.",
    );
    expect(radarLine({ channel: 100, count: 137, last_seen: ago(90000) }, now)).toBe(
      "Radar seen at least 137 times on channel 100, last 1 min ago.",
    );
  });
  it("uses the shared relative time", () => {
    expect(radarLine({ channel: 36, count: 2, last_seen: ago(30 * 86400000) }, now)).toBe(
      "Radar seen 2 times on channel 36, last 30 d ago.",
    );
    expect(radarLine({ channel: 36, count: 2, last_seen: ago(5000) }, now)).toBe(
      "Radar seen 2 times on channel 36, last just now.",
    );
  });
});
