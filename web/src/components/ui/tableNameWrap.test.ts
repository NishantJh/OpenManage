import { describe, expect, it } from "vitest";
import ui from "./ui.css?raw";
import devicesTable from "../devices/DevicesTable.tsx?raw";
import monitoringHistory from "../MonitoringHistory.tsx?raw";
import wifiClients from "../WifiClients.tsx?raw";
import wifiNetworks from "../WifiNetworks.tsx?raw";
import usersSection from "../UsersSection.tsx?raw";

function block(css: string, selector: string): string {
  const idx = css.indexOf(selector + " {");
  expect(idx).toBeGreaterThan(-1);
  const end = css.indexOf("}", idx);
  return css.slice(idx, end + 1);
}

describe("list and table primary name cell wrapping (P5)", () => {
  it("gives .ui-home-device and .ui-table-name enough width and word-boundary wrapping", () => {
    const homeDevice = block(ui, ".ui-home-device");
    expect(homeDevice).toContain("min-width: 15.5rem;");

    const homeBold = block(ui, ".ui-home-device b");
    expect(homeBold).toContain("word-break: normal;");
    expect(homeBold).toContain("overflow-wrap: break-word;");
    expect(homeBold).toContain("overflow-wrap: anywhere;");

    const tableName = block(ui, ".ui-table td.ui-table-name");
    expect(tableName).toContain("min-width: 13rem;");
    expect(tableName).toContain("word-break: normal;");
    expect(tableName).toContain("overflow-wrap: break-word;");

    const tableNameInner = block(
      ui,
      ".ui-table td.ui-table-name > b,\n.ui-table td.ui-table-name > .ui-table-name-text",
    );
    expect(tableNameInner).toContain("display: block;");
    expect(tableNameInner).toContain("min-width: 12.5rem;");
    expect(tableNameInner).toContain("word-break: normal;");
    expect(tableNameInner).toContain("overflow-wrap: anywhere;");
  });

  it("applies ui-table-name to device and client name columns across tables", () => {
    expect(devicesTable).toContain('className: "ui-table-name"');
    expect(monitoringHistory).toContain('className: "ui-table-name"');
    expect(wifiClients).toContain('className: "ui-table-name"');
    expect(wifiClients).toContain("ui-table-name-text");
    expect(wifiNetworks).toContain('className: "ui-table-name"');
    expect(usersSection).toContain('className: "ui-table-name"');
  });
});
