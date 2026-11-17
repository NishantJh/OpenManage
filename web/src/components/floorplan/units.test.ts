import { afterEach, describe, expect, it, vi } from "vitest";
import { FT } from "./geometry";
import {
  areaText,
  defaultUnit,
  fromMetres,
  lenText,
  round1,
  saveUnit,
  scaleChoices,
  toMetres,
} from "./units";

// The test environment is plain node (see web/vitest.config.ts): there is no window and no real
// localStorage, so the browser globals are stubbed with the same tiny shape the code reads.
function storage(initial: Record<string, string> = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (k: string) => map.get(k) ?? null,
    setItem: (k: string, v: string) => void map.set(k, v),
    dump: () => map,
  };
}

const stubBrowser = (saved: Record<string, string> = {}, language = "en-US") => {
  const s = storage(saved);
  vi.stubGlobal("localStorage", s);
  vi.stubGlobal("navigator", { language });
  return s;
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("defaultUnit", () => {
  it("returns the saved unit", () => {
    stubBrowser({ om_units: "m" });
    expect(defaultUnit()).toBe("m");
    stubBrowser({ om_units: "ft" });
    expect(defaultUnit()).toBe("ft");
  });
  it("ignores any other saved value", () => {
    stubBrowser({ om_units: "yards" }, "de-DE");
    expect(defaultUnit()).toBe("m");
  });
  it("defaults to feet for en-US, case-insensitive", () => {
    stubBrowser({}, "en-US");
    expect(defaultUnit()).toBe("ft");
    stubBrowser({}, "EN-us");
    expect(defaultUnit()).toBe("ft");
  });
  it("defaults to metres for other languages and empty", () => {
    for (const language of ["de-DE", "en-GB", ""]) {
      stubBrowser({}, language);
      expect(defaultUnit()).toBe("m");
    }
  });
  it("falls back to the language default when localStorage throws", () => {
    vi.stubGlobal("localStorage", {
      getItem: () => {
        throw new Error("private mode");
      },
      setItem: () => {
        throw new Error("private mode");
      },
    });
    vi.stubGlobal("navigator", { language: "en-US" });
    expect(defaultUnit()).toBe("ft");
  });
});

describe("saveUnit", () => {
  it("writes the om_units key", () => {
    const s = stubBrowser();
    saveUnit("m");
    expect(s.dump().get("om_units")).toBe("m");
    saveUnit("ft");
    expect(s.dump().get("om_units")).toBe("ft");
  });
  it("does not throw when setItem throws", () => {
    vi.stubGlobal("localStorage", {
      getItem: () => null,
      setItem: () => {
        throw new Error("private mode");
      },
    });
    expect(() => saveUnit("ft")).not.toThrow();
  });
});

describe("conversions", () => {
  it("fromMetres and toMetres are inverses for both units", () => {
    for (const u of ["m", "ft"] as const)
      for (const m of [0, 0.61, 3, 12.5, 100]) {
        expect(toMetres(fromMetres(m, u), u)).toBeCloseTo(m, 9);
        expect(fromMetres(toMetres(m, u), u)).toBeCloseTo(m, 9);
      }
    expect(fromMetres(1, "ft")).toBeCloseTo(1 / FT, 12);
  });
  it("round1 rounds to one decimal", () => {
    expect(round1(1.25)).toBe(1.3);
    expect(round1(1.24)).toBe(1.2);
    expect(round1(2)).toBe(2);
  });
  it("lenText appends the unit", () => {
    expect(lenText(3, "m")).toBe("3 m");
    expect(lenText(3, "ft")).toBe("9.8 ft");
  });
  it("areaText uses square units", () => {
    expect(areaText(3, 5, "m")).toBe("15 m²");
    expect(areaText(3, 5, "ft")).toBe("161.5 ft²");
  });
});

describe("scaleChoices", () => {
  it("starts big and ends at one, in the chosen unit", () => {
    expect(scaleChoices("ft")[0]).toBe(100);
    expect(scaleChoices("ft").at(-1)).toBe(1);
    expect(scaleChoices("m")[0]).toBe(50);
    expect(scaleChoices("m").at(-1)).toBe(1);
  });
});
