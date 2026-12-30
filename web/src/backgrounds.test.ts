import { describe, expect, it } from "vitest";
import backgrounds from "./backgrounds.css?raw";
import theme from "./theme.css?raw";

function luminance(hex: string) {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
function contrast(a: string, b: string) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}
function tokens(name: string) {
  const start = backgrounds.indexOf(`:root[data-bg="${name}"] {`);
  const body = backgrounds.slice(start, backgrounds.indexOf("\n}", start));
  return Object.fromEntries(
    [...body.matchAll(/--([a-z0-9-]+): (#[0-9a-f]{6});/g)].map((m) => [m[1], m[2]]),
  );
}

describe("background themes", () => {
  for (const name of ["gray", "black"])
    it(`${name} keeps text readable on every surface`, () => {
      const t = tokens(name);
      for (const surface of ["bg", "surface", "surface-2", "surface-3"])
        for (const text of ["text", "text-soft", "muted", "faint"])
          expect(contrast(t[text], t[surface]), `${text} on ${surface}`).toBeGreaterThanOrEqual(
            4.5,
          );
    });

  // Text checks alone passed while gray looked broken: buttons darker than their card read as
  // disabled, edges almost vanished, and accent links fell under 4.5 on gray.
  it("gray keeps controls lighter than cards, edges visible and links readable", () => {
    const t = tokens("gray");
    expect(luminance(t["surface-2"])).toBeGreaterThan(luminance(t["surface"]));
    expect(contrast(t["line"], t["surface"])).toBeGreaterThanOrEqual(1.4);
    expect(contrast(t["line"], t["surface-2"])).toBeGreaterThanOrEqual(1.5);
    expect(backgrounds).toContain(
      ':where(:root[data-bg="gray"]) a {\n  color: var(--primary-text);',
    );
    const linkColour = theme.match(/--primary-text: (#[0-9a-f]{6});/)![1];
    for (const surface of ["bg", "surface", "surface-2", "surface-3"])
      expect(contrast(linkColour, t[surface]), surface).toBeGreaterThanOrEqual(4.5);
  });

  it("black is true black and gray has no tint", () => {
    expect(tokens("black")["bg"]).toBe("#000000");
    expect(tokens("gray")["bg"]).toMatch(/^#([0-9a-f]{2})\1\1$/);
  });

  // A new neutral token in theme.css needs a regenerated file.
  it("covers the surfaces the light and dark palettes define", () => {
    for (const token of ["bg", "surface", "surface-2", "surface-3", "line", "text"]) {
      expect(theme).toContain(`  --${token}:`);
      for (const name of ["gray", "black"]) expect(tokens(name)[token]).toBeDefined();
    }
  });
});
