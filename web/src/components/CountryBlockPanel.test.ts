import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import CountryBlockPanel from "./CountryBlockPanel";

describe("CountryBlockPanel", () => {
  it("shows the locked note while the feature gate is closed", () => {
    const html = renderToStaticMarkup(createElement(CountryBlockPanel));
    expect(html).toContain("Country blocking");
    expect(html).toContain("still being tested on real hardware");
  });
});
