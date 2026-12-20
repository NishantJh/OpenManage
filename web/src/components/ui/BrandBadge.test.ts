// @vitest-environment jsdom
import { createElement } from "react";
import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { BrandBadge, brandInfo } from "./BrandBadge";

afterEach(cleanup);

describe("BrandBadge", () => {
  it("shows the Raspberry Pi logo instead of a letter", () => {
    const info = brandInfo("Raspberry Pi");
    expect(info?.logo?.path.length).toBeGreaterThan(100);
    expect(info?.className).toBe("ui-brand-raspberry");
    const { container } = render(createElement(BrandBadge, { vendor: "Raspberry Pi" }));
    expect(container.querySelector("svg path")).toBeTruthy();
    expect(container.querySelector(".ui-brand-badge")?.getAttribute("title")).toBe("Raspberry Pi");
  });

  it("maps raw IEEE names to the same brand logo", () => {
    expect(brandInfo("Apple, Inc.")?.key).toBe("Apple");
    expect(brandInfo("Apple, Inc.")?.logo?.path.length).toBeGreaterThan(100);
    expect(brandInfo("Raspberry Pi Trading Ltd")?.key).toBe("Raspberry Pi");
  });

  it("falls back to an initial badge for an unknown maker", () => {
    const info = brandInfo("Acme Widgets");
    expect(info?.logo).toBeUndefined();
    expect(info?.glyph).toBe("A");
    const { container } = render(createElement(BrandBadge, { vendor: "Acme Widgets" }));
    expect(container.querySelector("svg")).toBeNull();
    expect(container.textContent).toBe("A");
  });
});
