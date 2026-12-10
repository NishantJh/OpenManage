import { describe, expect, it } from "vitest";
import { checkBody } from "./demoStrict";

describe("demoStrict", () => {
  it("rejects an unknown top-level field", () => {
    expect(checkBody("POST", "/api/devices", { name: "x", nope: 1 })).toContain(
      'unknown field "nope"',
    );
  });

  it("accepts known top-level fields", () => {
    expect(checkBody("POST", "/api/devices", { name: "x", address: "192.168.1.2" })).toBeNull();
  });

  it("rejects a nested unknown field", () => {
    const err = checkBody("POST", "/api/devices/abc/config-change-batches", {
      changes: [{ setting: "x", nope: 1 }],
    });
    expect(err).toContain('unknown field "nope"');
  });

  it("accepts any key in an open map", () => {
    expect(checkBody("PUT", "/api/preferences/ui", { anything: { nested: true } })).toBeNull();
  });

  it("matches a {id} path and ignores the query string", () => {
    expect(
      checkBody("POST", "/api/devices/abc/config-change-batches?x=1", { changes: [] }),
    ).toBeNull();
  });

  it("allows an empty body only when allowEmpty is set", () => {
    expect(checkBody("POST", "/api/triage/runbooks/1/run", undefined)).toBeNull();
    expect(checkBody("POST", "/api/devices", undefined)).toBe("empty body");
  });

  it("rejects a non-object root", () => {
    expect(checkBody("POST", "/api/devices", [])).toBe("body must be a JSON object");
  });

  it("rejects the #1154 roaming tuning payload with extra fields", () => {
    const payload = {
      setting: "roam_scan_snr",
      label: "Scan SNR",
      old_value: 10,
      new_value: 12,
      unit: "dB",
      reason: "test",
      evidence: [],
    };
    expect(checkBody("POST", "/api/wifi/usteer/tune/apply", payload)).toContain(
      'unknown field "label"',
    );
  });
});
