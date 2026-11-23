import { describe, expect, it } from "vitest";
import type { RoamingMember, RoamingNetwork } from "../types";
import { roamingStatus } from "./wifiRoamingStatus";

const member = (over: Partial<RoamingMember>): RoamingMember => ({
  device_id: "d2",
  device_name: "Living room AP",
  section: "default_radio0",
  band: "5g",
  channel: "36",
  encryption: "sae-mixed",
  disabled: false,
  fast_roaming: false,
  neighbor_reports: true,
  bss_transition: true,
  mobility_domain: "4f57",
  ...over,
});
const network = (members: RoamingMember[], over: Partial<RoamingNetwork> = {}): RoamingNetwork => ({
  ssid: "HomeWiFi",
  members,
  issues: [],
  uniform: true,
  ...over,
});

describe("roamingStatus", () => {
  it("says the choice was kept off when the network is excluded", () => {
    expect(roamingStatus(network([member({})], { excluded: true }))).toEqual({
      tone: "mute",
      label: "Roaming kept off (your choice)",
    });
  });

  it("handles no active radios", () => {
    expect(roamingStatus(network([member({ disabled: true })]))).toEqual({
      tone: "mute",
      label: "Off on every access point",
    });
  });

  it("counts a partial rollout", () => {
    expect(
      roamingStatus(
        network([
          member({ device_id: "d2", fast_roaming: true }),
          member({ device_id: "d3", device_name: "Upstairs AP" }),
        ]),
      ),
    ).toEqual({ tone: "warn", label: "Fast roaming on 1 of 2" });
  });

  it("says all when every active radio has it", () => {
    expect(
      roamingStatus(
        network([member({ fast_roaming: true }), member({ device_id: "d3", fast_roaming: true })]),
      ),
    ).toEqual({ tone: "ok", label: "Fast roaming on all 2 access points" });
  });

  it("ignores a disabled radio in the count", () => {
    expect(
      roamingStatus(
        network([
          member({ fast_roaming: true }),
          member({ device_id: "d3", fast_roaming: false, disabled: true }),
        ]),
      ),
    ).toEqual({ tone: "ok", label: "Fast roaming on all 1 access point" });
  });

  it("says off when no active radio has it", () => {
    expect(roamingStatus(network([member({}), member({ device_id: "d3" })]))).toEqual({
      tone: "mute",
      label: "Fast roaming off",
    });
  });
});
