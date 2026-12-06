import kitCss from "./ui.css?raw";
import legacyCss from "../../styles.css?raw";
import { describe, expect, it } from "vitest";

// Guard: the dialog action row (Confirm / Cancel) is a kit rule with a token gap above it, so a
// Confirm button can never sit flush against the field above. It must live in the kit CSS only.

describe("dialog action row spacing", () => {
  const kit = kitCss;
  const rule = /\n\.modal-actions\s*\{([^}]*)\}/.exec(kit)?.[1] ?? "";
  it("is defined in the kit with a token margin-top and gap", () => {
    expect(rule).toMatch(/margin-top:\s*var\(--space-[3-8]\)/);
    expect(rule).toMatch(/gap:\s*var\(--space-/);
  });
  it("is not redefined in the legacy stylesheet", () => {
    expect(legacyCss).not.toMatch(/\n\.modal-actions\s*\{/);
  });
});
