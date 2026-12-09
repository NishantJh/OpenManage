import { describe, expect, it } from "vitest";
import {
  buildCron,
  defaultSchedule,
  describeCron,
  parseCron,
  scheduleProblem,
} from "./cronBuilder";

describe("cron builder", () => {
  it("builds each frequency", () => {
    expect(buildCron({ ...defaultSchedule, freq: "minutes", every: 15 })).toBe("*/15 * * * *");
    expect(buildCron({ ...defaultSchedule, freq: "hourly", minute: 5 })).toBe("5 * * * *");
    expect(buildCron({ ...defaultSchedule, freq: "daily", time: "04:30" })).toBe("30 4 * * *");
    expect(buildCron({ ...defaultSchedule, freq: "weekly", time: "22:00", days: [5, 1, 1] })).toBe(
      "0 22 * * 1,5",
    );
    expect(buildCron({ ...defaultSchedule, freq: "monthly", time: "01:15", dom: 31 })).toBe(
      "15 1 28 * *",
    );
    expect(buildCron({ ...defaultSchedule, freq: "custom", custom: " 0  4 * *  1-5 " })).toBe(
      "0 4 * * 1-5",
    );
  });
  it("reads schedules back into the form", () => {
    expect(parseCron("*/10 * * * *")).toMatchObject({ freq: "minutes", every: 10 });
    expect(parseCron("0 * * * *")).toMatchObject({ freq: "hourly", minute: 0 });
    expect(parseCron("30 4 * * *")).toMatchObject({ freq: "daily", time: "04:30" });
    expect(parseCron("0 22 * * 1,5")).toMatchObject({ freq: "weekly", days: [1, 5] });
    expect(parseCron("0 9 * * 7")).toMatchObject({ freq: "weekly", days: [0] });
    expect(parseCron("0 9 15 * *")).toMatchObject({ freq: "monthly", dom: 15 });
    expect(parseCron("0 9 * 6 *").freq).toBe("custom");
    expect(parseCron("0 9-17 * * *").freq).toBe("custom");
    expect(parseCron("nonsense").freq).toBe("custom");
  });
  it("round-trips what it builds", () => {
    for (const e of ["*/5 * * * *", "0 * * * *", "0 3 * * *", "30 4 * * 1,3,5", "0 6 1 * *"])
      expect(buildCron(parseCron(e))).toBe(e);
  });
  it("says schedules in plain words", () => {
    expect(describeCron("*/15 * * * *")).toBe("Every 15 minutes");
    expect(describeCron("0 3 * * *")).toBe("Every day at 03:00");
    expect(describeCron("0 22 * * 1,5")).toBe("Every Monday and Friday at 22:00");
    expect(describeCron("0 1 2 * *")).toBe("On the 2nd of every month at 01:00");
    expect(describeCron("0 1 22 * *")).toBe("On the 22nd of every month at 01:00");
    expect(describeCron("0 9-17 * * 1-5")).toBe("Custom schedule (0 9-17 * * 1-5)");
  });
  it("checks custom schedules like the server", () => {
    expect(scheduleProblem("0 9-17 * * 1-5")).toBe("");
    expect(scheduleProblem("*/0 * * * *")).not.toBe("");
    expect(scheduleProblem("60 * * * *")).not.toBe("");
    expect(scheduleProblem("* * * *")).not.toBe("");
    expect(scheduleProblem("a * * * *")).not.toBe("");
    expect(scheduleProblem("0 0 * * 8")).not.toBe("");
  });
});
