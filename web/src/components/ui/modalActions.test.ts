import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

// Guard: the dialog action row (Confirm / Cancel) is a kit rule with a token gap above it, so a
// Confirm button can never sit flush against the field above. It must live in the kit CSS only.
const read = (p: string) => readFileSync(new URL(p, import.meta.url), "utf8");

describe("dialog action row spacing", () => {
  const kit = read("./ui.css");
  const rule = /\n\.modal-actions\s*\{([^}]*)\}/.exec(kit)?.[1] ?? "";
  it("is defined in the kit with a token margin-top and gap", () => {
    expect(rule).toMatch(/margin-top:\s*var\(--space-[3-8]\)/);
    expect(rule).toMatch(/gap:\s*var\(--space-/);
  });
  it("is not redefined in the legacy stylesheet", () => {
    expect(read("../../styles.css")).not.toMatch(/\n\.modal-actions\s*\{/);
  });
});
