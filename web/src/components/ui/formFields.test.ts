import { describe, expect, it } from "vitest";
import styles from "../../styles.css?raw";
import parts from "./parts.css?raw";
import ui from "./ui.css?raw";

function ruleBody(css: string, selector: string): string {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const match = css.match(new RegExp(`(^|\\n)${escaped}\\s*\\{([^}]*)\\}`));
  return match?.[2] ?? "";
}

describe("form fields, help text, and notifications layout (P3)", () => {
  it("gives .ui-field-label and .ui-field-help min-width: 0 inside single-column .ui-field grids", () => {
    expect(ruleBody(ui, ".ui-field-label")).toContain("min-width: 0;");
    expect(ruleBody(ui, ".ui-field-help")).toContain("min-width: 0;");
    const field = ruleBody(ui, ".ui-field");
    expect(field).toContain("display: grid;");
    expect(field).toContain("grid-template-columns: minmax(0, 1fr);");
    expect(field).toContain("align-content: start;");
    expect(ruleBody(parts, ".ui-fieldrow-label")).toContain("min-width: 0;");
    expect(ruleBody(parts, ".ui-fieldrow-help")).toContain("min-width: 0;");
  });

  it("does not override .ui-field grid layout inside .form-grid or .chat-destinations forms", () => {
    expect(ui).toContain(".form-grid label:not(.ui-field)");
    expect(ui).toContain(".chat-destinations .audit-section form label:not(.ui-field)");
    expect(ruleBody(ui, ".chat-destinations > .audit-section")).toContain("padding: 16px;");
  });

  it("uses minmax(0, 1fr) tracks and phone stacking for .desired-set-fields, .form-row, and .form-grid", () => {
    expect(ruleBody(styles, ".desired-set-fields")).toContain(
      "grid-template-columns: repeat(2, minmax(0, 1fr));",
    );
    expect(ruleBody(styles, ".form-row")).toContain(
      "grid-template-columns: repeat(2, minmax(0, 1fr));",
    );
    expect(ui).toMatch(
      /@media\s*\(max-width:\s*760px\)[\s\S]*?\.form-grid\s*\{[\s\S]*?minmax\(0,\s*1fr\)/,
    );
  });
});
