import { describe, expect, it } from "vitest";
import type { FloorDoor } from "../../types";
import { doorIsOpen, doorLabel, doorMaterialOf, doorStateOf, wallChoices } from "./geometry";
import { fitText } from "./WallsExpert";

const base = { id: "d", room: "r", side: "e", at: 0, width: 0.9 } as const;

describe("door material and state", () => {
  it("reads old kind values", () => {
    const doorway: FloorDoor = { ...base, kind: "doorway" };
    const wood: FloorDoor = { ...base, kind: "door" };
    const glass: FloorDoor = { ...base, kind: "glass" };
    expect([doorMaterialOf(doorway), doorStateOf(doorway)]).toEqual(["none", "open"]);
    expect([doorMaterialOf(wood), doorStateOf(wood)]).toEqual(["wood", "closed"]);
    expect([doorMaterialOf(glass), doorStateOf(glass)]).toEqual(["glass", "closed"]);
  });
  it("prefers material and state, a missing state is closed", () => {
    const d: FloorDoor = { ...base, kind: "doorway", material: "metal" };
    expect(doorMaterialOf(d)).toBe("metal");
    expect(doorStateOf(d)).toBe("closed");
    expect(doorIsOpen(d)).toBe(false);
    expect(doorIsOpen({ ...d, state: "open" })).toBe(true);
    expect(doorIsOpen({ ...base, material: "none", state: "closed" })).toBe(true);
    expect(doorLabel({ ...d, state: "open" })).toBe("Metal or fire door, open");
  });
});

describe("wall choices and fit text", () => {
  it("lists tinted glass and metal", () => {
    const names = wallChoices.map((c) => c.value);
    expect(names).toContain("coated_glass");
    expect(names).toContain("metal");
  });
  it("says what the estimate rests on", () => {
    expect(fitText(undefined)).toBe("Using typical values.");
    expect(fitText({ level: "full", points: 7, rmse_db: 4.6, p0: -40, n: 2.5, k: 1.2 })).toBe(
      "Checked against 7 readings, typical error 5 dB.",
    );
  });
});
