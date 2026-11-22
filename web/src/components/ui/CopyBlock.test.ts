import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { CopyBlock, CopyBlockView, copyText, tabIndex } from "./CopyBlock";
import type { CopyTab } from "./CopyBlock";

const tabs: CopyTab[] = [
  { key: "command", label: "One command", text: "ssh root@192.168.1.1 sh /tmp/prepare.sh" },
  { key: "luci", label: "LuCI paste", text: "Network > Interfaces > LAN > Edit" },
];

describe("CopyBlock", () => {
  it("renders both ways in and the first one's text", () => {
    const html = renderToStaticMarkup(createElement(CopyBlock, { tabs }));
    expect(html).toContain("One command");
    expect(html).toContain("LuCI paste");
    expect(html).toContain("ssh root@192.168.1.1");
    expect(html).toContain('aria-live="polite"');
    expect(html).toContain('class="sr-only"');
    expect(html).toContain('tabindex="0"');
    expect(html).toContain('role="region"');
  });

  it("hides the switcher for a single tab and clamps out-of-bounds index", () => {
    const single = renderToStaticMarkup(createElement(CopyBlock, { tabs: [tabs[0]] }));
    expect(single).toContain("ssh root@192.168.1.1");
    expect(single).not.toContain('role="radiogroup"');

    const clamped = renderToStaticMarkup(
      createElement(CopyBlockView, {
        tabs: [tabs[0]],
        at: 3,
        copied: false,
        onPick: () => {},
        onCopy: () => {},
      }),
    );
    expect(clamped).toContain("ssh root@192.168.1.1");
  });

  it("shows the block for the picked tab", () => {
    const html = renderToStaticMarkup(
      createElement(CopyBlockView, {
        tabs,
        at: 1,
        copied: false,
        onPick: () => {},
        onCopy: () => {},
      }),
    );
    expect(html).toContain("Network &gt; Interfaces");
    expect(html).not.toContain("ssh root@");
    expect(html.match(/aria-checked="true"/g)).toHaveLength(1);
  });

  it("switches tabs by key and falls back to the first", () => {
    expect(tabIndex(tabs, "luci")).toBe(1);
    expect(tabIndex(tabs, "command")).toBe(0);
    expect(tabIndex(tabs, "missing")).toBe(0);
  });

  it("says Copied after the copy callback runs once", async () => {
    const write = vi.fn(async () => {});
    const ok = await copyText("ssh root@192.168.1.1", write);
    expect(ok).toBe(true);
    expect(write).toHaveBeenCalledTimes(1);
    expect(write).toHaveBeenCalledWith("ssh root@192.168.1.1");
    const html = renderToStaticMarkup(
      createElement(CopyBlockView, {
        tabs,
        at: 0,
        copied: true,
        onPick: () => {},
        onCopy: () => {},
      }),
    );
    expect(html).toContain("Copied");
    expect(html).toContain('role="status"');
  });

  it("keeps the plain label when the browser refuses", async () => {
    const write = vi.fn(async () => {
      throw new Error("Not allowed");
    });
    expect(await copyText("text", write)).toBe(false);
    expect(write).toHaveBeenCalledTimes(1);
  });
});
