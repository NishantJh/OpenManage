import { describe, expect, it } from "vitest";
import { matchesActivity } from "./AuditLog";

describe("activity filters", () => {
  it("keeps every event in All, groups by kind, and puts outside changes under their own filter", () => {
    expect(matchesActivity("backup.run", "all")).toBe(true);
    expect(matchesActivity("backup.run", "backups")).toBe(true);
    expect(matchesActivity("backup.run", "firmware")).toBe(false);
    expect(matchesActivity("config.change", "changed")).toBe(true);
    expect(matchesActivity("config.drift", "changed")).toBe(true);
    expect(matchesActivity("backup.run", "changed")).toBe(false);
  });
});
