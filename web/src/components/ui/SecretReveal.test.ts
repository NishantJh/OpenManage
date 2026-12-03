import { describe, expect, it } from "vitest";
import src from "./SecretReveal.tsx?raw";

// Guard: the reveal keeps the value in memory only (no browser storage) and hides on a timer.
describe("SecretReveal", () => {
  it("never writes the secret to browser storage", () => {
    expect(src).not.toMatch(/localStorage|sessionStorage|indexedDB/);
  });
  it("hides on a timer", () => {
    expect(src).toMatch(/setTimeout\(hide, ttl\)/);
  });
});
