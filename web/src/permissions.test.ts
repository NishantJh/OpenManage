import { afterEach, describe, expect, it } from "vitest";
import { can, setActions, toRole } from "./permissions";

afterEach(() => setActions([]));

describe("toRole", () => {
  it("keeps the three server roles; anything else falls back to read-only", () => {
    expect(toRole("admin")).toBe("admin");
    expect(toRole("operator")).toBe("operator");
    expect(toRole("readonly")).toBe("readonly");
    expect(toRole("root")).toBe("readonly");
    expect(toRole("")).toBe("readonly");
    expect(toRole(undefined)).toBe("readonly");
    expect(toRole(null)).toBe("readonly");
  });
});

describe("can", () => {
  it("allows nothing before any actions are set", () => {
    expect(can("a.b")).toBe(false);
    expect(can("*")).toBe(false);
  });

  it("allows only the actions the server sent", () => {
    setActions(["a.b"]);
    expect(can("a.b")).toBe(true);
    expect(can("a.c")).toBe(false);
    expect(can("*")).toBe(false);
  });

  it("allows anything in demo mode", () => {
    setActions(["*"]);
    expect(can("*")).toBe(true);
    expect(can("a.b")).toBe(true);
    expect(can("some.other")).toBe(true);
  });

  it("denies everything again when the actions are cleared", () => {
    setActions(["a.b"]);
    expect(can("a.b")).toBe(true);
    setActions(undefined);
    expect(can("a.b")).toBe(false);
  });
});
