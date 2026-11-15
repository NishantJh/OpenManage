import { describe, expect, it } from "vitest";
import type { IpamConflict, IpamFixOption } from "../types";
import { fixText, optionDraft, optionLabel } from "./ipamFix";

const conflict = (cause: string, extra: Partial<IpamConflict> = {}): IpamConflict => ({
  kind: "x",
  severity: "warning",
  message: "m",
  ip: "192.168.1.50",
  mac_hints: ["aa", "bb"],
  fix: { cause, options: [], recommended: "" },
  ...extra,
});
const opt = (o: Partial<IpamFixOption>) => o as IpamFixOption;

describe("fixText", () => {
  it("is null without a planned fix", () => {
    expect(fixText({ ...conflict("x"), fix: undefined })).toBeNull();
  });
  it("names the address and device count", () => {
    expect(fixText(conflict("different_devices"))?.title).toBe(
      "192.168.1.50 is claimed by 2 different devices",
    );
  });
  it("marks self-healing causes with a 'nothing to fix' text", () => {
    for (const c of ["private_only", "moving", "name_moving"])
      expect(fixText(conflict(c))?.nothing).toBeTruthy();
    expect(fixText(conflict("two_entries"))?.nothing).toBeUndefined();
  });
  it("counts name addresses, with a default for unknown causes", () => {
    expect(fixText(conflict("name_two_leases", { ips: ["a", "b", "c"] }))?.title).toBe(
      "One name on 3 addresses",
    );
    expect(fixText(conflict("brand_new"))?.title).toBe("One name on 2 addresses");
  });
});

describe("optionLabel", () => {
  it("labels reserve differently for same_maker", () => {
    const o = opt({ action: "reserve", ip: "1.1.1.1", mac_hints: ["aa"] });
    expect(optionLabel(o, "same_maker")).toBe("Keep 1.1.1.1 for both (one device)");
    expect(optionLabel(o, "other")).toBe("Keep 1.1.1.1 for aa");
  });
  it("adds lease and live hints", () => {
    expect(
      optionLabel(opt({ action: "give", ip: "i", mac_hints: ["a", "b"], lease: true }), "c"),
    ).toBe("Give i to the device using it now (a and b)");
    expect(
      optionLabel(opt({ action: "reserve", ip: "i", mac_hints: ["a"], live: true }), "c"),
    ).toContain("(here now)");
  });
  it("covers remove, merge and rename", () => {
    expect(optionLabel(opt({ action: "remove", ip: "1", other_ip: "2" }), "c")).toBe(
      "Keep 1, remove the reservation for 2",
    );
    expect(optionLabel(opt({ action: "merge", ip: "1" }), "c")).toContain("moves back to 1");
    expect(optionLabel(opt({ action: "rename", ip: "1" }), "c")).toBe("Give 1 its own name");
  });
});

describe("optionDraft", () => {
  it("uses the other address when removing", () => {
    const d = optionDraft(opt({ op: "remove", ip: "1", other_ip: "2" }));
    expect(d.ip).toBe("2");
  });
  it("needs a name only for rename", () => {
    expect(optionDraft(opt({ op: "add", action: "rename", ip: "1" })).needName).toBe(true);
    const d = optionDraft(opt({ op: "add", action: "reserve", ip: "1" }));
    expect(d.needName).toBe(false);
    expect(d.name).toBe("");
    expect(d.macs).toBe("");
  });
});
