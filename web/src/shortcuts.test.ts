import { describe, expect, it } from "vitest";
import { shortcutFor } from "./shortcuts";

const key = (k: string, extra: Partial<Parameters<typeof shortcutFor>[0]> = {}) => ({
  key: k,
  ctrlKey: false,
  metaKey: false,
  altKey: false,
  target: null,
  ...extra,
});
const field = (tagName: string) =>
  ({ tagName, isContentEditable: false }) as unknown as EventTarget;

describe("shortcutFor", () => {
  it("opens the palette with / and Ctrl K", () => {
    expect(shortcutFor(key("/"), false)).toEqual({ type: "palette" });
    expect(shortcutFor(key("k", { ctrlKey: true }), false)).toEqual({ type: "palette" });
  });
  it("never fires a single key while typing in a field", () => {
    for (const tag of ["INPUT", "TEXTAREA", "SELECT"]) {
      for (const k of ["/", "?", "[", "g"])
        expect(shortcutFor(key(k, { target: field(tag) }), false)).toBeNull();
    }
    expect(shortcutFor(key("h", { target: field("INPUT") }), true)).toBeNull();
  });
  it("Ctrl K still works in a field", () => {
    expect(shortcutFor(key("k", { metaKey: true, target: field("INPUT") }), false)).toEqual({
      type: "palette",
    });
  });
  it("g starts a chord and the next key goes to a page", () => {
    expect(shortcutFor(key("g"), false)).toEqual({ type: "chord" });
    expect(shortcutFor(key("h"), true)).toEqual({ type: "go", page: "home" });
    expect(shortcutFor(key("w"), true)).toEqual({ type: "go", page: "wifi" });
    expect(shortcutFor(key("i"), true)).toEqual({ type: "go", page: "internet" });
    expect(shortcutFor(key("l"), true)).toEqual({ type: "go", page: "localNetwork" });
    expect(shortcutFor(key("a"), true)).toEqual({ type: "go", page: "localNetwork" });
    expect(shortcutFor(key("z"), true)).toBeNull();
  });
  it("ignores keys with modifiers", () => {
    expect(shortcutFor(key("/", { altKey: true }), false)).toBeNull();
    expect(shortcutFor(key("g", { ctrlKey: true }), false)).toBeNull();
  });
});
