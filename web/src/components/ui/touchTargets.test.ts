import { describe, expect, it } from "vitest";
import styles from "../../styles.css?raw";
import theme from "../../theme.css?raw";
import ui from "./ui.css?raw";

describe("phone 44px touch targets (NB4)", () => {
  it("applies the 44x44 phone rule for .ui-switch > button after the 38x22 base rule", () => {
    const baseRule = ui.indexOf(".ui-switch > button {");
    const phoneRule = ui.indexOf(
      "/* Keep the 38x22 switch visual inside a full 44x44 phone touch box (NB4). */",
    );
    expect(baseRule).toBeGreaterThan(-1);
    expect(phoneRule).toBeGreaterThan(baseRule);
    expect(ui.slice(phoneRule)).toContain("width: 44px;");
    expect(ui.slice(phoneRule)).toContain("height: 44px;");
  });

  it("overrides the 38px input min-height on phone widths in theme.css", () => {
    const baseInput = theme.indexOf(
      'input:not([type="checkbox"]):not([type="radio"]):not([type="file"])',
    );
    expect(baseInput).toBeGreaterThan(-1);
    const tail = theme.slice(baseInput);
    expect(tail).toMatch(/@media\s*\(max-width:\s*760px\)[\s\S]*?min-height:\s*44px;/);
  });

  it("gives .port-note buttons a 44px phone touch target in styles.css", () => {
    const portNote = styles.indexOf(".port-note {");
    expect(portNote).toBeGreaterThan(-1);
    const section = styles.slice(portNote, portNote + 1000);
    expect(section).toMatch(
      /@media\s*\(max-width:\s*760px\)[\s\S]*?\.port-note\s*\{[\s\S]*?min-height:\s*44px;/,
    );
  });
});
