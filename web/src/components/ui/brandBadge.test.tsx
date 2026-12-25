import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { BrandBadge } from "./BrandBadge";

const badge = (vendor: string) =>
  render(<BrandBadge vendor={vendor} />).container.querySelector(".ui-brand-badge");

describe("BrandBadge", () => {
  it("shows a word logo in a pill and a symbol in a circle", () => {
    expect(badge("Samsung Electronics")?.classList.contains("ui-brand-word")).toBe(true);
    expect(badge("Apple, Inc.")?.classList.contains("ui-brand-word")).toBe(false);
  });
});
