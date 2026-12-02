import { describe, expect, it } from "vitest";
import { blockedCookieMessage } from "./loginCheck";

describe("blockedCookieMessage", () => {
  it("points plain http users to https", () => {
    expect(blockedCookieMessage("http:")).toMatch(/https:\/\//);
  });
  it("asks https users to allow cookies", () => {
    expect(blockedCookieMessage("https:")).toMatch(/Allow cookies/);
  });
});
