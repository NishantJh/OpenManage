import { describe, expect, it } from "vitest";
import css from "./accents.css?raw";
import { accents } from "./components/ui/labels";

function channel(v: number) {
  const c = v / 255;
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
}
function luminance(hex: string) {
  const [r, g, b] = [1, 3, 5].map((i) => channel(parseInt(hex.slice(i, i + 2), 16)));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
function contrast(a: string, b: string) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}
function vars(selector: string) {
  const start = css.indexOf("\n" + selector + " {");
  const body = css.slice(start, css.indexOf("\n}", start + 1));
  return Object.fromEntries(
    [...body.matchAll(/--([a-z-]+): (#[0-9a-f]{6});/g)].map((m) => [m[1], m[2]]),
  );
}

describe("accent colors", () => {
  const named = accents.filter((a) => a.value !== "standard");
  for (const { value } of named)
    for (const [mode, prefix, surface] of [
      ["light", "", "#ffffff"],
      ["dark", '[data-theme="dark"]', "#121930"],
    ] as const)
      it(`${value} is readable in ${mode}`, () => {
        const v = vars(`:root${prefix}[data-accent="${value}"]`);
        expect(contrast(v["ac"], v["ac-ink"])).toBeGreaterThanOrEqual(4.5);
        expect(contrast(v["ac-hover"], v["ac-ink"])).toBeGreaterThanOrEqual(4.5);
        expect(contrast(v["ac-text"], surface)).toBeGreaterThanOrEqual(4.5);
        // Home hero keeps white text.
        expect(contrast(v["hero-a"], "#ffffff")).toBeGreaterThanOrEqual(4.5);
      });
});
