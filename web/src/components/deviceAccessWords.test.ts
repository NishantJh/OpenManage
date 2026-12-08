import { describe, expect, it } from "vitest";
import { accessWordsText, shortFingerprint } from "./deviceAccessWords";

describe("Access card words", () => {
  it("keeps technical names out of the plain words", () => {
    const text = accessWordsText().toLowerCase();
    for (const bad of [
      "dropbear",
      "authorized_keys",
      "uhttpd",
      "uci",
      "passwd",
      "/etc/",
      "root account",
    ]) {
      expect(text).not.toContain(bad);
    }
  });
  it("shortens long fingerprints", () => {
    const fp = "SHA256:abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG";
    expect(shortFingerprint(fp)).toHaveLength(23);
    expect(shortFingerprint("SHA256:short")).toBe("SHA256:short");
  });
});
