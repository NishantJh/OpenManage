import { describe, expect, it } from "vitest";
import { heroVerdict } from "./HomeHero";
import { pictureLayout } from "./NetworkPicture";
import stylesCss from "../styles.css?raw";
import uiCss from "./ui/ui.css?raw";

const d = (
  id: string,
  role: "router" | "access_point",
  status: "online" | "offline" | "unknown",
) => ({
  id,
  name: id,
  role,
  status,
});

describe("heroVerdict", () => {
  it("never says the network is up while the internet is down", () => {
    expect(heroVerdict([d("r", "router", "online")], 0, "down")).toEqual({
      text: "Your internet is down.",
      calm: false,
    });
    expect(heroVerdict([d("r", "router", "online")], 2, "down").text).toBe(
      "Your internet is down. 2 things need you.",
    );
  });
  it("shows the internet as working only after a reading", () => {
    const sub = (internet?: "working" | "down" | null) =>
      pictureLayout([{ ...d("r", "router", "online"), id: "r", name: "R" }], {}, { internet })
        .nodes[0].sub;
    expect([sub("working"), sub("down"), sub(undefined), sub(null)]).toEqual([
      "Working",
      "Down",
      "Not checked",
      "",
    ]);
  });

  it("does not say all is well for a device that was never reached", () => {
    expect(heroVerdict([d("a", "access_point", "unknown")], 0)).toEqual({
      text: "1 device has not been checked.",
      calm: false,
    });
  });
  it("is calm with nothing wrong", () => {
    expect(heroVerdict([d("r", "router", "online")], 0)).toEqual({
      text: "Everything is working.",
      calm: true,
    });
  });
  it("counts things that need you", () => {
    expect(heroVerdict([d("r", "router", "online")], 1).text).toBe(
      "Your network is up. 1 thing needs you.",
    );
    expect(heroVerdict([d("r", "router", "online")], 3).text).toBe(
      "Your network is up. 3 things need you.",
    );
  });
  it("names a router that is not answering first", () => {
    expect(
      heroVerdict([d("r", "router", "offline"), d("a", "access_point", "online")], 2).text,
    ).toBe("Your main router is not answering.");
  });
  it("names an offline access point when no item is open", () => {
    expect(
      heroVerdict([d("r", "router", "online"), d("a", "access_point", "offline")], 0).text,
    ).toBe("1 device is not answering.");
  });
});

describe("pictureLayout", () => {
  it("draws an offline device with a broken link and keeps it drawn", () => {
    const { nodes, links } = pictureLayout(
      [
        d("r", "router", "online"),
        d("a", "access_point", "offline"),
        d("b", "access_point", "online"),
      ],
      { b: 4 },
    );
    expect(nodes.find((n) => n.id === "a")?.down).toBe(true);
    expect(links.find((l) => l.to === "a")?.down).toBe(true);
    expect(links.find((l) => l.to === "b")?.down).toBe(false);
    expect(nodes.find((n) => n.id === "b")?.clients).toBe(4);
  });
  it("shows five access points and says how many more", () => {
    const aps = Array.from({ length: 7 }, (_, i) => d("a" + i, "access_point", "online"));
    const out = pictureLayout([d("r", "router", "online"), ...aps], {});
    expect(out.nodes.filter((n) => n.role === "ap")).toHaveLength(5);
    expect(out.more).toBe(2);
  });
  it("works with no router", () => {
    const out = pictureLayout([d("a", "access_point", "online")], {});
    expect(out.links[0].from).toBe("internet");
  });
});

describe("pictureLayout boxes", () => {
  // Tile is 56 wide (router 68); an access point label sits to the right, two lines, up to
  // 18 characters. No two boxes may overlap for 1 to 5 access points.
  const boxes = (n: number) => {
    const devs = [
      d("r", "router", "online"),
      ...Array.from({ length: n }, (_, i) =>
        d("a" + i, "access_point", i === 1 ? "offline" : "online"),
      ),
    ];
    const { nodes } = pictureLayout(devs, {});
    const out: { id: string; x1: number; y1: number; x2: number; y2: number }[] = [];
    for (const nd of nodes) {
      const half = nd.role === "router" ? 34 : 28;
      out.push({
        id: nd.id + "-tile",
        x1: nd.x - half,
        y1: nd.y - half,
        x2: nd.x + half,
        y2: nd.y + half,
      });
      if (nd.role === "ap")
        out.push({
          id: nd.id + "-label",
          x1: nd.x + half + 12,
          y1: nd.y - 16,
          x2: nd.x + half + 12 + 140,
          y2: nd.y + 18,
        });
    }
    return out;
  };
  for (const n of [1, 2, 3, 4, 5]) {
    it("has no overlapping tiles or labels with " + n + " access points", () => {
      const b = boxes(n);
      for (let i = 0; i < b.length; i++)
        for (let j = i + 1; j < b.length; j++) {
          const o =
            b[i].x1 < b[j].x2 && b[j].x1 < b[i].x2 && b[i].y1 < b[j].y2 && b[j].y1 < b[i].y2;
          expect(o, b[i].id + " vs " + b[j].id).toBe(false);
        }
    });
  }
});

describe("Home hero, attention rows, and KPI tile narrow-width CSS (P1)", () => {
  it("gives buttons and pills flex-shrink: 0 and keeps link/tile buttons shrinkable", () => {
    expect(uiCss).toMatch(/\.ui-btn\s*\{[^}]*flex-shrink:\s*0;/);
    expect(uiCss).toMatch(/\.ui-btn-link\s*\{[^}]*flex-shrink:\s*1;/);
    expect(uiCss).toMatch(/\.ui-pill\s*\{[^}]*flex-shrink:\s*0;/);
  });

  it("wraps list rows and lets grow text shrink cleanly below 220px", () => {
    expect(uiCss).toMatch(/\.ui-list-row\s*\{[^}]*flex-wrap:\s*wrap;/);
    expect(uiCss).toMatch(/\.ui-list-grow\s*\{[^}]*flex:\s*1\s+1\s+220px;[^}]*min-width:\s*0;/);
    expect(uiCss).toMatch(/\.ui-list-row > \.ui-cluster\s*\{[^}]*flex-shrink:\s*0;/);
  });

  it("wraps KPI footers and keeps min-width: 0 on KPI and legend text", () => {
    expect(uiCss).toMatch(/\.ui-kpi\s*\{[^}]*min-width:\s*0;/);
    expect(uiCss).toMatch(/\.ui-kpi-label\s*\{[^}]*min-width:\s*0;/);
    expect(uiCss).toMatch(/\.ui-kpi-foot\s*\{[^}]*flex-wrap:\s*wrap;[^}]*min-width:\s*0;/);
    expect(uiCss).toMatch(/\.ui-home-legend > span:last-child\s*\{[^}]*min-width:\s*0;/);
    expect(stylesCss).toMatch(/\.home-wifi-kpi-foot\s*\{[^}]*min-width:\s*0;/);
  });

  it("keeps Home hero headline line-height and narrow-desktop grid roomy", () => {
    expect(stylesCss).toMatch(/\.home-hero-text\s*\{[^}]*min-width:\s*0;/);
    expect(stylesCss).toMatch(/\.home-hero h2\s*\{[^}]*var\(--fs-display\)\/1\.28/);
    expect(stylesCss).toMatch(/@media\s*\(max-width:\s*1100px\)\s*\{\s*\.home-hero\s*\{/);
  });
});
