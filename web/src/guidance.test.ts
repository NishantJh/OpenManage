import { describe, expect, it } from "vitest";
import { looksEnrollable } from "./guidance";

describe("looksEnrollable", () => {
  it("accepts private IPv4", () => {
    for (const a of ["10.0.0.1", "172.16.0.1", "172.31.255.1", "192.168.1.1", " 192.168.1.1 "])
      expect(looksEnrollable(a)).toBe(true);
  });
  it("rejects public or malformed IPv4", () => {
    for (const a of [
      "8.8.8.8",
      "172.15.0.1",
      "172.32.0.1",
      "192.169.1.1",
      "10.0.0",
      "10.0.0.256",
      "router.lan",
      "",
    ])
      expect(looksEnrollable(a)).toBe(false);
  });
  it("accepts unique-local IPv6 only", () => {
    expect(looksEnrollable("fd12:3456::1")).toBe(true);
    expect(looksEnrollable("FC00::1")).toBe(true);
    expect(looksEnrollable("2001:db8::1")).toBe(false);
    expect(looksEnrollable("fd12::1::2")).toBe(false);
  });
});
