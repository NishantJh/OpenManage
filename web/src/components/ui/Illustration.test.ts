import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { Illustration } from "./Illustration";
import type { IllustrationName } from "./Illustration";

const names: IllustrationName[] = [
  "empty",
  "setup",
  "success",
  "error",
  "offline",
  "search",
  "devices",
  "map",
  "usage",
  "activity",
  "guest",
  "addresses",
  "wifi",
];

describe("Illustration", () => {
  it("renders every name as a hidden token-built SVG with no text", () => {
    for (const name of names) {
      const html = renderToStaticMarkup(Illustration({ name }));
      expect(html).toContain('aria-hidden="true"');
      expect(html).toContain("<svg");
      expect(html).not.toContain("<text");
      expect(html.length).toBeLessThan(3000);
    }
  });
});
