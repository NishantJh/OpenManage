import { describe, expect, it } from "vitest";
import { plainPlanValue, planTouchesWifi } from "./setupPlainValue";

describe("plainPlanValue", () => {
  it("turns disabled into On/Off", () => {
    expect(plainPlanValue("wireless.wifinet1.disabled", "0")).toBe("On");
    expect(plainPlanValue("wireless.wifinet1.disabled", "1")).toBe("Off");
  });
  it("turns switches into On/Off and keeps other values", () => {
    expect(plainPlanValue("dhcp.lan.ignore", "1")).toBe("On");
    expect(plainPlanValue("firewall.@defaults[0].flow_offloading", "1")).toBe("On");
    expect(plainPlanValue("network.lan.ipaddr", "1")).toBe("1");
  });
});

describe("planTouchesWifi", () => {
  it("is false for a plan with no wireless items", () => {
    expect(planTouchesWifi([{ key: "system.@system[0].hostname" }])).toBe(false);
  });
  it("ignores unticked wireless items", () => {
    expect(planTouchesWifi([{ key: "wireless.a.ssid" }], { "wireless.a.ssid": true })).toBe(false);
    expect(planTouchesWifi([{ key: "wireless.a.ssid" }])).toBe(true);
  });
});
