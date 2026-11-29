import { describe, expect, it } from "vitest";
import theme from "../../theme.css?raw";
import ui from "./ui.css?raw";
import parts from "./parts.css?raw";
import prompt from "../AdminPasswordPrompt.tsx?raw";
import confirmDialog from "./confirm.tsx?raw";
const z = (css: string, sel: string) => {
  const m = css.match(new RegExp(`${sel.replace(/\./g, "\\.")}\\s*\\{[^}]*?z-index:\\s*([^;]+);`));
  return m?.[1].trim();
};

describe("confirm dialog layering", () => {
  const tok = (n: string) => Number(theme.match(new RegExp(`--z-${n}:\\s*(\\d+)`))?.[1]);

  it("confirm layer is above wizard/sheet overlays and below toasts", () => {
    expect(z(ui, ".ui-modal-overlay-confirm")).toBe("var(--z-confirm)");
    const flow = Number(z(parts, ".ui-flow-overlay"));
    const sheet = Number(z(parts, ".ui-sheet-overlay"));
    const toasts = Number(z(parts, ".ui-toasts"));
    expect(tok("confirm")).toBeGreaterThan(Math.max(flow, sheet));
    expect(tok("confirm")).toBeLessThan(toasts);
  });

  it("password prompt and confirm dialog use the confirm layer", () => {
    expect(prompt).toMatch(/<Modal\s+confirm\b/);
    expect(confirmDialog).toMatch(/<Modal confirm\b/);
  });
});
