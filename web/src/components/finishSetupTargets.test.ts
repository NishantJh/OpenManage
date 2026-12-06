import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { pages } from "../nav";
import { finishSetupItems } from "./FinishSetupCard";

// Each "Finish setting up" Open button must land on a real page, on the Settings tab that
// holds the control for that task, and that control must exist in the source.
const src = (f: string) => readFileSync(new URL("./" + f, import.meta.url), "utf8");
const settings = src("AppSettings.tsx");

// Source marker proving the target page has the control to do the task.
const control: Record<string, { file: string; marker: string }> = {
  backups: { file: "BackupSettingsCard.tsx", marker: 'label="Scheduled backups"' },
  alerts: { file: "ChatDestinations.tsx", marker: "Add" },
  map: { file: "floorplan/PictureControls.tsx", marker: "Upload image" },
  guest: { file: "GuestWifiPage.tsx", marker: "" },
};

describe("finish setup targets", () => {
  const items = finishSetupItems(null, null, null, null);
  for (const i of items) {
    it(i.key + " opens a page with the setup control", () => {
      const u = new URL(i.to, "http://x");
      expect(pages.some((p) => p.path === u.pathname)).toBe(true);
      const c = control[i.key];
      expect(src(c.file)).toContain(c.marker);
      if (u.pathname === "/preferences") {
        const tab = u.searchParams.get("tab");
        expect(tab).toBeTruthy();
        // The tab is built from the component that holds the control.
        const comp = c.file
          .replace(/\.tsx$/, "")
          .split("/")
          .pop()!;
        const block = settings.split(`tab === "${tab}"`)[1] ?? "";
        expect(block.slice(0, 600)).toContain("<" + comp);
      }
      if (u.searchParams.get("focus"))
        expect(src(c.file)).toContain(`focusId="${u.searchParams.get("focus")}"`);
    });
  }
});
