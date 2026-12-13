import { describe, expect, it } from "vitest";
import { summarizeRoams } from "./RoamsTab";

describe("summarizeRoams", () => {
  it("writes a plain sentence when there were no moves", () => {
    expect(
      summarizeRoams({
        window_days: 7,
        roam_count: 0,
        ping_pong_count: 0,
        time_on_ap: [{ device_id: "ap1", device_name: "Living Room AP", seconds: 3600 }],
      }),
    ).toBe("Stayed on Living Room AP with no moves in the last 7 days.");
  });

  it("includes dominant AP share, move count, and bounces", () => {
    expect(
      summarizeRoams({
        window_days: 7,
        roam_count: 3,
        ping_pong_count: 1,
        time_on_ap: [
          { device_id: "ap1", device_name: "Living Room AP", seconds: 800 },
          { device_id: "ap2", device_name: "Hall AP", seconds: 200 },
        ],
      }),
    ).toBe("Spent most of the last 7 days on Living Room AP (80%), with 3 moves (1 quick bounce).");
  });
});
