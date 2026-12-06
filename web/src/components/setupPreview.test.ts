import { describe, expect, it } from "vitest";
import {
  failedStage,
  groupItems,
  modeLine,
  needsText,
  nextApProfile,
  passwordApplied,
  plainPlanValue,
  runHeadline,
  stageWord,
} from "./SetupPreview";
import type { SetupItem, SetupRun } from "./SetupPreview";

const mk = (key: string, group: string): SetupItem => ({
  key,
  group,
  label: key,
  before: "",
  after: "",
  reason: "",
});

describe("groupItems", () => {
  it("keeps first-seen group order and item order", () => {
    const g = groupItems([mk("a", "Wi-Fi"), mk("b", "Network"), mk("c", "Wi-Fi")]);
    expect(g.map(([n]) => n)).toEqual(["Wi-Fi", "Network"]);
    expect(g[0][1].map((i) => i.key)).toEqual(["a", "c"]);
  });
});

describe("plainPlanValue", () => {
  it("turns UCI values into plain words", () => {
    expect(plainPlanValue("wireless.radio0.disabled", "0")).toBe("On");
    expect(plainPlanValue("wireless.radio0.disabled", "1")).toBe("Off");
    expect(plainPlanValue("wireless.default_radio0.encryption", "psk2+ccmp")).toBe(
      "WPA2 password (AES)",
    );
    expect(plainPlanValue("wireless.radio0.htmode", "HE20")).toBe("20 MHz (Wi-Fi 6)");
    expect(plainPlanValue("dhcp.lan.ra", "disabled")).toBe("Off");
    expect(plainPlanValue("system.hostname", "hall-ap")).toBe("hall-ap");
  });
});

describe("nextApProfile", () => {
  it("is null with no other access point", () => {
    expect(nextApProfile(null)).toBeNull();
    expect(nextApProfile({ plan: {} as never, conflicts: [] })).toBeNull();
  });
  it("gives country and Wi-Fi names from the other access points", () => {
    const v = { plan: {} as never, conflicts: [], profile: { Country: "GB", SSIDs: ["Home"] } };
    expect(nextApProfile(v)).toEqual({ country: "GB", ssids: ["Home"] });
  });
});

describe("setup run words", () => {
  it("says what happened in plain words", () => {
    const run = { id: 1, detail: "", stages: [] };
    expect(runHeadline({ ...run, status: "done" }).tone).toBe("ok");
    expect(runHeadline({ ...run, status: "partial" }).tone).toBe("warn");
    expect(runHeadline({ ...run, status: "failed" }).tone).toBe("error");
    expect(stageWord("applied")).toBe("done");
    expect(stageWord("skipped")).toBe("not needed");
    expect(stageWord("waiting")).toBe("waiting");
  });
});

const run = (wifi: string): SetupRun => ({
  id: 1,
  status: wifi === "applied" ? "done" : "failed",
  detail: "",
  stages: [
    { name: "Device and radios", status: "applied", detail: "" },
    { name: "Wi-Fi networks", status: wifi, detail: wifi === "failed" ? "no passphrase" : "" },
    { name: "Network address", status: "skipped", detail: "" },
  ],
});

describe("passwordApplied", () => {
  it("is true only once the Wi-Fi step applied", () => {
    expect(passwordApplied(run("applied"))).toBe(true);
    expect(passwordApplied(run("failed"))).toBe(false);
    expect(passwordApplied(run("applying"))).toBe(false);
    expect(passwordApplied(null)).toBe(false);
  });
  it("names the failed step", () => {
    expect(failedStage(run("failed"))?.name).toBe("Wi-Fi networks");
    expect(failedStage(run("applied"))).toBeUndefined();
  });
});

describe("plan wording", () => {
  const plan = (mode: "fresh" | "adopt", kept: string[]) =>
    ({ mode, kept: kept.map((label) => ({ label, reason: "" })) }) as never;
  it("does not claim the Wi-Fi is kept when the device has none", () => {
    expect(modeLine(plan("adopt", []))).not.toContain("Wi-Fi is kept");
    expect(modeLine(plan("adopt", ["Wi-Fi networks already on this device"]))).toContain(
      "Wi-Fi is kept",
    );
    expect(modeLine(plan("fresh", []))).toBe("This device is new.");
  });
  it("explains each missing answer", () => {
    expect(needsText("ssid")).toContain("no Wi-Fi network yet");
    expect(needsText("whatever")).toBe("whatever");
  });
});
