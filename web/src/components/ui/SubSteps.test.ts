import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SubSteps } from "./SubSteps";

describe("SubSteps", () => {
  it("numbers the steps and marks done and current", () => {
    const html = renderToStaticMarkup(
      createElement(SubSteps, {
        steps: [
          { label: "Copy the command", state: "done" },
          { label: "Unplug this computer", state: "current" },
          { label: "Run it and check", state: "todo" },
        ],
      }),
    );
    expect(html).toContain("Copy the command");
    expect(html).toContain("(done)");
    expect(html).toContain("Unplug this computer");
    expect(html).toContain("Run it and check");
    expect(html).toContain('aria-current="step"');
    expect(html.match(/aria-current="step"/g)).toHaveLength(1);
    expect(html.match(/ui-substep-dot/g)).toHaveLength(3);
    expect(html.match(/<svg/g)).toHaveLength(1);
    expect(html).toContain("2");
    expect(html).toContain("3");
  });

  it("renders nothing when empty", () => {
    const html = renderToStaticMarkup(createElement(SubSteps, { steps: [] }));
    expect(html).toBe("");
  });
});
