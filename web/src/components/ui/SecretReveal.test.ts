import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";

// Guard: the reveal keeps the value in memory only (no browser storage) and hides on a timer.
describe("SecretReveal", () => {
  const src = readFileSync(new URL("./SecretReveal.tsx", import.meta.url), "utf8");
  it("never writes the secret to browser storage", () => {
    expect(src).not.toMatch(/localStorage|sessionStorage|indexedDB/);
  });
  it("hides on a timer", () => {
    expect(src).toMatch(/setTimeout\(hide, ttl\)/);
  });
});
