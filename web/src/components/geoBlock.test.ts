import { describe, expect, it } from "vitest";
import { blockedCountryCodes, canApplyGeoBlock, formatGeoSize } from "./geoBlock";

describe("geoBlock helpers", () => {
  it("formats rule sizes", () => {
    expect(formatGeoSize(512)).toBe("512 bytes");
    expect(formatGeoSize(2048)).toBe("2 KB");
    expect(formatGeoSize(2 * 1024 * 1024)).toBe("2.0 MB");
  });

  it("lists blocked country codes", () => {
    expect(blockedCountryCodes([{ country_code: "US" }, { country_code: "AU" }])).toEqual([
      "US",
      "AU",
    ]);
  });

  it("requires the acknowledgement before a block can be applied", () => {
    expect(canApplyGeoBlock(null, true, false)).toBe(false);
    expect(canApplyGeoBlock({ requires_ack: true }, false, false)).toBe(false);
    expect(canApplyGeoBlock({ requires_ack: true }, true, false)).toBe(true);
    expect(canApplyGeoBlock({ requires_ack: true }, true, true)).toBe(false);
    expect(canApplyGeoBlock({ requires_ack: false }, false, false)).toBe(true);
  });
});
