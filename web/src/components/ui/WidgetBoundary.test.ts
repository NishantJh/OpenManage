// @vitest-environment jsdom
import { createElement } from "react";
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { WidgetBoundary } from "./WidgetBoundary";

function Boom(): never {
  throw new Error("boom");
}

describe("WidgetBoundary", () => {
  it("keeps siblings when one card throws", () => {
    const spy = vi.spyOn(console, "error").mockImplementation(() => {});
    render(
      createElement(
        "div",
        null,
        createElement(WidgetBoundary, { name: "Broken card", children: createElement(Boom) }),
        createElement("p", null, "Sibling still here"),
      ),
    );
    expect(screen.getByText("Sibling still here")).toBeTruthy();
    expect(screen.getByText("Broken card could not load.")).toBeTruthy();
    expect(spy).toHaveBeenCalledWith("Broken card", expect.any(Error));
    spy.mockRestore();
  });
});
