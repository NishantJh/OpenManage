import { describe, expect, it } from "vitest";
import { MAX_SIZE, MIN_SIZE, roomKey } from "./geometry";
import { TEMPLATES } from "./templates";

describe("floor plan templates", () => {
  it("every template has a unique id and a non-empty label", () => {
    const ids = new Set<string>();
    for (const t of TEMPLATES) {
      expect(t.id, "template id").toMatch(/./);
      expect(t.label, t.id + " label").not.toBe("");
      expect(ids.has(t.id), t.id + " is duplicated").toBe(false);
      ids.add(t.id);
    }
  });
  it("every room has a name and a size inside the allowed range", () => {
    for (const t of TEMPLATES)
      for (const [name, w, h] of t.rooms) {
        expect(name, t.id + " room name").not.toBe("");
        expect(w, t.id + " " + name + " width").toBeGreaterThanOrEqual(MIN_SIZE);
        expect(w, t.id + " " + name + " width").toBeLessThanOrEqual(MAX_SIZE);
        expect(h, t.id + " " + name + " height").toBeGreaterThanOrEqual(MIN_SIZE);
        expect(h, t.id + " " + name + " height").toBeLessThanOrEqual(MAX_SIZE);
      }
  });
  it("room names inside one template are unique", () => {
    for (const t of TEMPLATES) {
      const names = t.rooms.map(([name]) => name);
      expect(new Set(names).size, t.id + " has duplicate room names").toBe(names.length);
    }
  });
  it("roomKey of the rooms inside one template is unique", () => {
    for (const t of TEMPLATES) {
      const keys = t.rooms.map(([name]) => roomKey(name));
      expect(new Set(keys).size, t.id + " has duplicate room keys").toBe(keys.length);
    }
  });
});
