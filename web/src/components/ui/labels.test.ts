import { describe, expect, it } from "vitest";
import { wifiLabel } from "./labels";

describe("wifiLabel", () => {
  it("turns the separator into parentheses", () => {
    expect(wifiLabel("HomeWiFi · 5 GHz")).toBe("HomeWiFi (5 GHz)");
  });
  it("leaves a label without a separator unchanged", () => {
    expect(wifiLabel("HomeWiFi")).toBe("HomeWiFi");
  });
  it("splits on the last separator so an SSID may contain one", () => {
    expect(wifiLabel("Café · guest · 2.4 GHz")).toBe("Café · guest (2.4 GHz)");
  });
  it("leaves an empty string unchanged", () => {
    expect(wifiLabel("")).toBe("");
  });
  it("a separator at the very end yields an empty band (today's result)", () => {
    expect(wifiLabel("x · ")).toBe("x ()");
  });
});
