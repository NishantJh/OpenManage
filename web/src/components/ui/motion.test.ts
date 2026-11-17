import { describe, expect, it } from "vitest";
import motion from "./motion.css?raw";
import theme from "../../theme.css?raw";

// Top-level blocks of a stylesheet as [prelude, body].
function blocks(css: string): [string, string][] {
  const out: [string, string][] = [];
  const text = css.replace(/\/\*[\s\S]*?\*\//g, "");
  let depth = 0,
    start = 0,
    open = 0;
  for (let i = 0; i < text.length; i++) {
    if (text[i] === "{" && depth++ === 0) open = i;
    if (text[i] === "}" && --depth === 0) {
      out.push([text.slice(start, open).trim(), text.slice(open + 1, i)]);
      start = i + 1;
    }
  }
  return out;
}

const all = blocks(motion);
const keyframes = all.filter(([p]) => p.startsWith("@keyframes"));
const moving = keyframes
  .filter(([, body]) => body.includes("transform"))
  .map(([p]) => p.replace("@keyframes", "").trim());
const reducedMedia = all.filter(([p]) => p.includes("prefers-reduced-motion")).map(([, b]) => b);
const reducedAttr = all.filter(([p]) => p.includes('[data-motion="reduce"]'));
const normal = all.filter(
  ([p]) =>
    !p.startsWith("@keyframes") &&
    !p.includes("prefers-reduced-motion") &&
    !p.includes('[data-motion="reduce"]'),
);

describe("motion helpers", () => {
  it("has keyframes that move and one that only fades", () => {
    expect(moving.sort()).toEqual(["m-rise", "m-sheen"]);
    expect(keyframes.map(([p]) => p)).toContain("@keyframes m-fade");
  });

  it("runs no transform animation with reduced motion", () => {
    const reduced =
      reducedMedia.join("\n") + reducedAttr.map(([p, b]) => p + "{" + b + "}").join("\n");
    for (const name of moving) expect(reduced).not.toContain(name);
    // Every rule that starts a moving animation or a transform has a reduced-motion override.
    for (const [prelude, body] of normal.flatMap(([p, b]) =>
      p.startsWith("@media") ? blocks(b) : [[p, b] as [string, string]],
    )) {
      const moves =
        moving.some((name) => body.includes(name)) ||
        /(^|[\s;])transform\s*:\s*(?!translateX\(-100%\))/.test(body);
      if (!moves) continue;
      for (const selector of prelude.split(",").map((s) => s.trim())) {
        if (/nth-child/.test(selector)) continue; // only sets a delay
        expect(reducedMedia.join("\n"), selector + " (system setting)").toContain(selector);
        expect(
          reducedAttr.some(([p]) => p.includes(selector)),
          selector + " (Reduce motion setting)",
        ).toBe(true);
      }
    }
    // The setting also stops every other animation and transition in the app.
    expect(reducedAttr.some(([p, b]) => p.endsWith("*") && /animation:\s*none/.test(b))).toBe(true);
  });

  it("uses tokens only", () => {
    expect(motion).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(/);
    const light = theme.slice(0, theme.indexOf('[data-theme="dark"]'));
    for (const token of motion.match(/var\(--[a-z0-9-]+/g) ?? [])
      expect(light, token).toContain(token.replace("var(", "  ") + ":");
  });
});

describe("v3 tokens", () => {
  const dark = theme.slice(theme.indexOf('[data-theme="dark"]'));
  const light = theme.slice(0, theme.indexOf('[data-theme="dark"]'));
  it("defines the foundation tokens", () => {
    for (const t of [
      "hero-a",
      "hero-b",
      "hero-c",
      "glass",
      "r-hero",
      "shadow-1",
      "shadow-2",
      "art-body",
      "art-body2",
      "art-line",
      "row-h",
      "card-pad",
      "dur-1",
      "dur-2",
      "dur-3",
      "dur-4",
      "ease-out",
      "ease-spring",
    ])
      expect(light, t).toContain("  --" + t + ":");
  });
  it("gives every colour token a dark value", () => {
    for (const t of [
      "hero-a",
      "hero-b",
      "hero-c",
      "shadow-1",
      "shadow-2",
      "art-body",
      "art-body2",
      "art-line",
    ])
      expect(dark, t).toContain("  --" + t + ":");
  });
  it("has a compact density", () => {
    expect(theme).toMatch(
      /\[data-density="compact"\]\s*\{[^}]*--row-h: 32px;[^}]*--card-pad: 14px;/,
    );
  });
});
