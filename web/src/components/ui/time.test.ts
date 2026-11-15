import { describe, expect, it } from "vitest";
import { dayLabel, fullTime, shortDate, shortTime, timeAgo } from "./time";

const now = Date.parse("2026-11-15T12:00:00Z");
const ago = (s: number) => new Date(now - s * 1000).toISOString();

describe("timeAgo", () => {
  it("buckets seconds, minutes, hours, days", () => {
    expect(timeAgo(ago(5), now)).toBe("just now");
    expect(timeAgo(ago(120), now)).toBe("2 min ago");
    expect(timeAgo(ago(7200), now)).toBe("2 h ago");
    expect(timeAgo(ago(3 * 86400), now)).toBe("3 d ago");
  });
  it("treats future times as just now and bad input as never", () => {
    expect(timeAgo(ago(-500), now)).toBe("just now");
    expect(timeAgo("garbage", now)).toBe("never");
  });
});

describe("date formatters", () => {
  it("fall back on invalid input", () => {
    expect(shortTime("x")).toBe("Never");
    expect(shortDate("x")).toBe("Never");
    expect(fullTime("x")).toBe("Never");
    expect(dayLabel("x")).toBe("Unknown date");
  });
  it("show the year only when asked or not this year", () => {
    expect(fullTime("2020-03-04T05:06:00")).toContain("2020");
    expect(shortTime("2001-03-04T05:06:00")).toContain("2001");
    expect(shortTime(Date.now())).not.toMatch(/\d{4}/);
  });
});
