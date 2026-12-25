import { describe, expect, it } from "vitest";
import styles from "../styles.css?raw";
import uiCss from "./ui/ui.css?raw";
import usageSource from "./Usage.tsx?raw";

function ruleBody(css: string, selector: string): string {
  const idx = css.indexOf("\n" + selector + " {");
  expect(idx).toBeGreaterThan(-1);
  const end = css.indexOf("}", idx);
  return css.slice(idx + 1, end + 1);
}

describe("usage device row header wrapping and pill layout (P2)", () => {
  it("constrains .usage-device-title grid track and wraps unbroken device names", () => {
    const titleRule = ruleBody(styles, ".usage-device-title");
    expect(titleRule).toContain("min-width: 0;");
    expect(titleRule).toContain("grid-template-columns: minmax(0, 1fr);");

    const nameRule = ruleBody(styles, ".usage-device-name");
    expect(nameRule).toContain("min-width: 0;");
    expect(nameRule).toContain("overflow-wrap: anywhere;");
  });

  it("truncates .usage-device-meta with ellipsis and keeps .ui-pill non-shrinking", () => {
    const metaRule = ruleBody(styles, ".usage-device-meta");
    expect(metaRule).toContain("white-space: nowrap;");
    expect(metaRule).toContain("overflow: hidden;");
    expect(metaRule).toContain("text-overflow: ellipsis;");
    expect(metaRule).toContain("min-width: 0;");

    const pillRule = ruleBody(styles, ".usage-device-head .ui-pill");
    expect(pillRule).toContain("flex: none;");
    expect(pillRule).toContain("flex-shrink: 0;");
  });

  it("keeps hover title on .usage-device-meta and renders StatusPill in Usage.tsx", () => {
    expect(usageSource).toContain('className="usage-device-meta" title={meta || undefined}');
    expect(usageSource).toContain("<StatusPill");
  });

  it("uses compact unified telemetry strip and container sizing on usage device cards", () => {
    expect(ruleBody(styles, ".usage-device-card")).toContain("container-type: inline-size;");
    expect(ruleBody(styles, ".usage-device-stats")).toContain(
      "grid-template-columns: repeat(3, minmax(0, 1fr));",
    );
    expect(ruleBody(styles, ".usage-device-stats span")).toContain("font-size: var(--fs-micro);");
    expect(ruleBody(styles, ".usage-meter span")).toContain("font-size: var(--fs-micro);");
  });

  it("applies unbroken-name wrapping to similar device-row headers", () => {
    expect(ruleBody(styles, ".live-flow-device-name")).toContain("overflow-wrap: anywhere;");
    expect(ruleBody(styles, ".network-switch-text")).toContain("overflow-wrap: anywhere;");
    expect(ruleBody(uiCss, ".ui-device-name h1")).toContain("overflow-wrap: anywhere;");
  });
});
