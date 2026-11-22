import { describe, expect, it } from "vitest";
import {
  matchesActivity,
  matchesFeedEntry,
  mergeActivityFeed,
  parseActivityFilter,
} from "./AuditLog";
import type { AuditEvent, DeviceChange } from "../types";

const sampleEvent: AuditEvent = {
  id: 1,
  username: "admin",
  action: "backup.create",
  resource_type: "device",
  resource_id: "d1",
  details: {},
  created_at: "2026-11-21T10:00:00Z",
};

const outsideChange: DeviceChange = {
  id: 10,
  device_id: "d1",
  device_name: "Main router",
  at: "2026-11-21T11:00:00Z",
  source: "poll",
  outside: true,
  reviewed: false,
  summary: "Changed LAN DNS server",
};

const ownChange: DeviceChange = {
  id: 11,
  device_id: "d1",
  device_name: "Main router",
  at: "2026-11-21T12:00:00Z",
  source: "apply",
  outside: false,
  reviewed: true,
  summary: "Updated hostname",
};

describe("AuditLog activity helpers", () => {
  it("matches every action for all and filters audit kinds", () => {
    expect(matchesActivity("backup.create", "all")).toBe(true);
    expect(matchesActivity("backup.create", "backups")).toBe(true);
    expect(matchesActivity("backup.create", "devices")).toBe(false);
    expect(matchesActivity("firmware.plan", "firmware")).toBe(true);
    expect(matchesActivity("config.apply", "changed")).toBe(false);
  });

  it("merges outside changes chronologically and filters them under changed", () => {
    const merged = mergeActivityFeed([sampleEvent], [outsideChange, ownChange]);
    expect(merged).toHaveLength(2);
    expect(merged[0].kind).toBe("outside");
    expect(merged[1].kind).toBe("audit");
    expect(merged.filter((e) => matchesFeedEntry(e, "changed"))).toHaveLength(1);
    expect(merged.filter((e) => matchesFeedEntry(e, "backups"))).toHaveLength(1);
    expect(merged.filter((e) => matchesFeedEntry(e, "all"))).toHaveLength(2);
  });

  it("parses ?filter= from URL query", () => {
    expect(parseActivityFilter("")).toBe("all");
    expect(parseActivityFilter("?filter=changed")).toBe("changed");
    expect(parseActivityFilter("?filter=backups")).toBe("backups");
    expect(parseActivityFilter("?filter=bogus")).toBe("all");
  });
});
