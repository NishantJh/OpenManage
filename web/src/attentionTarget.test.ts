import { describe, expect, it } from "vitest";
import { attentionPath, ipamConflictFocus, ipamPoolFocus, resolvePath } from "./attentionTarget";

const item = (key: string, path = "/") => ({ key, action: { path } });

describe("attentionPath", () => {
  it("opens the exact tab and item", () => {
    expect(attentionPath(item("best_practice:d1:wps"))).toBe(
      "/wifi?tab=networks&focus=best_practice%3Ad1%3Awps",
    );
    expect(attentionPath(item("advisor:far_ap:d1:abcd1234", "/configuration"))).toBe(
      "/wifi?tab=roaming&focus=advisor%3Afar_ap",
    );
    expect(attentionPath(item("firmware:d2"))).toBe("/devices/d2/updates");
    expect(attentionPath(item("setup:snapshots", "/monitoring"))).toBe(
      "/preferences?tab=schedules&focus=snapshot-schedule",
    );
    expect(attentionPath(item("guest_keys_expired:d3"))).toBe("/guest-wifi?focus=guest_keys%3Ad3");
    expect(attentionPath(item("connection:switch_port:d3"))).toBe(
      "/network?focus=connection%3Aswitch_port%3Ad3",
    );
  });
  it("matches the server's address conflict and pool keys", () => {
    const c = { kind: "duplicate_ip", ip: "192.168.1.5", subnet: "192.168.1.0/24" };
    expect(ipamConflictFocus(c)).toBe("ipam_conflict:duplicate_ip:192.168.1.5:192.168.1.0_24");
    expect(attentionPath(item(ipamConflictFocus(c)))).toContain(
      "/addresses?tab=overview&focus=ipam_conflict",
    );
    expect(ipamPoolFocus("d1", "10.0.0.0/24")).toBe("ipam_pool:d1:10.0.0.0_24");
  });
  it("falls back to the server path, rewriting old addresses", () => {
    expect(attentionPath(item("device_offline:d1", "/devices/d1"))).toBe("/devices/d1");
    expect(resolvePath("/monitoring")).toBe("/checks");
    expect(resolvePath("/configuration")).toBe("/wifi?tab=roaming&focus=advisor");
  });
});
