import { describe, expect, it } from "vitest";
import type { ConfigChangeBatchRecord } from "../types";
import {
  applyProgressSteps,
  changedOptions,
  sectionOpCausesReconnect,
  sectionTitle,
  boolOptionLabels,
  changeLabel,
  changeValue,
  changeValues,
  formatFieldValue,
  isStaleConfigError,
  niceLabel,
  niceValue,
  uniqueChanges,
  reviewTitle,
  fieldValue,
} from "./settingsHelpers";

describe("settingsHelpers", () => {
  it("labels negative-sense bools cleanly", () => {
    expect(boolOptionLabels("disabled")).toEqual([
      { value: "1", label: "Off" },
      { value: "0", label: "On" },
    ]);
    expect(boolOptionLabels("ignore")).toEqual([
      { value: "1", label: "Off (do not serve)" },
      { value: "0", label: "On" },
    ]);
    expect(boolOptionLabels("hidden")).toEqual([
      { value: "0", label: "Visible (broadcast name)" },
      { value: "1", label: "Hidden" },
    ]);
    expect(boolOptionLabels("enabled")).toEqual([
      { value: "0", label: "Off" },
      { value: "1", label: "On" },
    ]);
  });

  it("formats bool and unset values for review summaries", () => {
    expect(formatFieldValue({ kind: "bool", option: "disabled" }, "1")).toBe("Off");
    expect(formatFieldValue({ kind: "bool", option: "disabled" }, "0")).toBe("On");
    expect(formatFieldValue({ kind: "bool", option: "enabled" }, "")).toBe("(not set)");
    expect(formatFieldValue({ kind: "enum", option: "encryption" }, "sae-mixed")).toBe(
      "WPA2/WPA3 mixed",
    );
  });

  it("formats section prefixes into plain labels", () => {
    expect(niceLabel("wan protocol")).toBe("Internet (WAN): Protocol");
    expect(niceLabel("lan netmask")).toBe("LAN: Netmask");
  });

  it("uses the open-network wording only for Wi-Fi encryption", () => {
    expect(niceValue("encryption", "none")).toBe("Open (no password)");
    expect(niceValue("linklayer", "none")).toBe("None");
    expect(niceValue("enabled", "1")).toBe("On");
    expect(niceValue("enable_upnp", "0")).toBe("Off");
    expect(niceValue("metric", "1")).toBe("1");
    expect(changeValue({ setting: "sqm.@queue[0].linklayer" }, "none")).toBe("None");
    expect(changeValue({ setting: "wireless.default_radio0.encryption" }, "none")).toBe(
      "Open (no password)",
    );
  });

  it("reads a Wi-Fi on/off change as a sentence", () => {
    expect(
      changeLabel({
        setting: "wireless.default_radio0.disabled",
        label: "Wi-Fi",
        old_value: "1",
        new_value: "0",
      }),
    ).toBe("Wi-Fi turned on");
    expect(
      changeLabel({
        setting: "wireless.default_radio1.disabled",
        label: "Wi-Fi",
        old_value: "0",
        new_value: "1",
      }),
    ).toBe("Wi-Fi turned off");
    expect(
      changeValues({
        setting: "wireless.default_radio0.disabled",
        old_value: "1",
        new_value: "0",
      }),
    ).toBeNull();
  });

  it("keeps one row for the per-radio copies of a change", () => {
    const changes = [
      {
        setting: "wireless.default_radio0.disabled",
        label: "Wi-Fi",
        old_value: "1",
        new_value: "0",
        config: "wireless",
      },
      {
        setting: "wireless.default_radio1.disabled",
        label: "Wi-Fi",
        old_value: "1",
        new_value: "0",
        config: "wireless",
      },
      {
        setting: "wireless.default_radio0.ssid",
        label: "SSID",
        old_value: "Old",
        new_value: "New",
        config: "wireless",
      },
    ];
    expect(uniqueChanges(changes).map((c) => c.setting)).toEqual([
      "wireless.default_radio0.disabled",
      "wireless.default_radio0.ssid",
    ]);
  });

  it("titles the review drawer without a zero count", () => {
    expect(reviewTitle({ applyPhase: "idle", preview: null, totalCount: 0 })).toBe(
      "Review changes",
    );
    expect(reviewTitle({ applyPhase: "idle", preview: null, totalCount: 1 })).toBe(
      "Review 1 change",
    );
    expect(reviewTitle({ applyPhase: "idle", preview: null, totalCount: 3 })).toBe(
      "Review 3 changes",
    );
    const undo = (count: number) =>
      ({
        undo_of: 1,
        changes: Array.from({ length: count }, () => ({})),
      }) as unknown as ConfigChangeBatchRecord;
    expect(reviewTitle({ applyPhase: "idle", preview: undo(1), totalCount: 0 })).toBe(
      "Undo last change",
    );
    expect(reviewTitle({ applyPhase: "idle", preview: undo(2), totalCount: 0 })).toBe(
      "Undo 2 changes",
    );
  });

  it("detects stale-config 409 while ignoring busy-device 409", () => {
    const staleByStatus = Object.assign(new Error("conflict"), { status: 409 });
    const staleByMsg = new Error(
      "device settings changed since this page was loaded; refresh and review",
    );
    const busyConflict = Object.assign(
      new Error("another configuration change is running on this device"),
      { status: 409 },
    );
    expect(isStaleConfigError(staleByStatus)).toBe(true);
    expect(isStaleConfigError(staleByMsg)).toBe(true);
    expect(isStaleConfigError(busyConflict)).toBe(false);
    const withReason = Object.assign(
      new Error("a selected setting is not available on this device"),
      { status: 409 },
    );
    expect(isStaleConfigError(withReason)).toBe(false);
    expect(isStaleConfigError(new Error("invalid value"))).toBe(false);
  });

  it("maps apply phases to the 5 live steps", () => {
    expect(applyProgressSteps("applying").map((s) => `${s.label}:${s.state}`)).toEqual([
      "Backup:done",
      "Sent:done",
      "Waiting:current",
      "Reachable:todo",
      "Kept:todo",
    ]);
    expect(applyProgressSteps("applied").every((s) => s.state === "done")).toBe(true);
    expect(applyProgressSteps("rolled_back")[3]).toEqual({ label: "Reachable", state: "current" });
    expect(applyProgressSteps("failed")[0]).toEqual({ label: "Backup", state: "current" });
  });
});

describe("fieldValue with positional catalog sections", () => {
  const settings = {
    packages: {
      dropbear: {
        version: "v",
        sections: [
          {
            name: "main",
            type: "dropbear",
            options: [{ name: "PasswordAuth", value: "on", secret: false }],
          },
        ],
      },
    },
  } as unknown as import("../types").DeviceSettings;
  const field = (section: string) =>
    ({
      config: "dropbear",
      section,
      option: "PasswordAuth",
      kind: "enum",
      secret: false,
    }) as unknown as import("../types").SettingField;
  it("reads a named section through its @type[n] position", () => {
    expect(fieldValue(settings, field("@dropbear[0]"))).toBe("on");
  });
  it("still says Not on this device when no section of the type exists", () => {
    expect(fieldValue(settings, field("@dropbear[1]"))).toBe("Not on this device");
  });
});

describe("section change text", () => {
  it("names a zone edit without its id and shows only changed options", () => {
    const c = {
      op: "edit_section" as const,
      section: "cfg03dc81",
      section_type: "zone",
      values: { name: "wan", network: "wan wan6", mtu_fix: "0", masq: "1" },
      old_values: { name: "wan", network: "wan\nwan6", mtu_fix: "0", masq: "0" },
    };
    expect(sectionTitle(c)).toBe("Edit firewall zone “wan”");
    expect(sectionTitle(c, true)).toBe("Edited firewall zone “wan”");
    expect(changedOptions(c)).toEqual(["Masq: Off → On"]);
  });
  it("hides a generated section id and names a plain delete", () => {
    const c = {
      op: "delete_section" as const,
      section_type: "interface",
      values: { proto: "static" },
    };
    expect(sectionTitle(c)).toBe("Delete network");
    expect(changedOptions(c)).toEqual(["Proto: Fixed address"]);
  });
  it("uses mwan3 catalog labels and keeps numeric options as numbers", () => {
    const c = {
      op: "add_section" as const,
      config: "mwan3",
      section: "om_wan_m1_w1",
      section_type: "member",
      values: { interface: "wan", metric: "1", weight: "1" },
    };
    expect(sectionTitle(c)).toBe("Add line entry “om_wan_m1_w1”");
    expect(changedOptions(c)).toEqual(["Interface: wan", "Metric: 1", "Weight: 1"]);
    expect(
      sectionTitle({
        op: "edit_section",
        config: "mwan3",
        section: "wan",
        section_type: "interface",
        values: { count: "1", enabled: "1" },
        old_values: { count: "2", enabled: "0" },
      }),
    ).toBe("Edit internet connection “wan”");
    expect(
      changedOptions({
        op: "edit_section",
        values: { count: "1", enabled: "1" },
        old_values: { count: "2", enabled: "0" },
      }),
    ).toEqual(["Count: 2 → 1", "Enabled: Off → On"]);
  });
  it("detects section ops that make clients reconnect before first preview", () => {
    expect(
      sectionOpCausesReconnect({
        op: "edit_section",
        config: "network",
        section: "cfg1",
        section_type: "device",
        values: { ports: "lan1 lan2" },
      }),
    ).toBe(true);
    expect(
      sectionOpCausesReconnect({
        op: "add_section",
        config: "network",
        section_type: "device",
        values: {},
      }),
    ).toBe(false);
    expect(
      sectionOpCausesReconnect({
        op: "add_section",
        config: "mwan3",
        section: "wan2",
        section_type: "interface",
        values: { enabled: "1" },
      }),
    ).toBe(false);
  });
});
