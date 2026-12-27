import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import DeviceTemp from "./DeviceTemp";

const html = (t?: number, limit?: number) =>
  renderToStaticMarkup(<DeviceTemp device={{ temperature_c: t, temperature_limit_c: limit }} />);

describe("DeviceTemp", () => {
  it("shows nothing without a reading", () => {
    expect(html()).toBe("");
  });
  it("shows a rounded number, red at the warning point", () => {
    expect(html(52.3, 115)).toContain("52 °C");
    expect(html(52.3, 115)).not.toContain("is-hot");
    expect(html(61, 70)).toContain("is-hot");
    expect(html(80)).toContain("is-hot");
  });
});
