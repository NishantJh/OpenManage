import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { DfsRulesCard } from "./DfsRulesCard";

function view(props: Partial<Parameters<typeof DfsRulesCard>[0]> = {}) {
  return renderToStaticMarkup(
    createElement(DfsRulesCard, {
      deviceId: "d1",
      deviceName: "Hall AP",
      country: "IN",
      fix: "available",
      simple: true,
      ...props,
    }),
  );
}

describe("DfsRulesCard", () => {
  it("offers the reviewed fix with one button", () => {
    const html = view();
    expect(html).toContain("Turn on radar rules");
    expect(html).toContain("OpenManage can add them");
  });

  it("with no reviewed rule says why and links a prefilled GitHub issue", () => {
    const url = "https://github.com/NishantJh/OpenManage/issues/new?title=DFS+rules+for+BR";
    const html = view({ fix: "none", country: "BR", issueUrl: url });
    expect(html).toContain("no reviewed radar rule");
    expect(html).toContain("Share a solution on GitHub");
    expect(html).toContain('rel="noopener noreferrer"');
    expect(html).toContain('target="_blank"');
    expect(html).toContain("issues/new");
    expect(html).not.toContain("Turn on radar rules");
  });

  it("renders nothing for a device that needs nothing", () => {
    expect(view({ fix: "" })).toBe("");
  });
});
