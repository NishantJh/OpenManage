import { describe, expect, it } from "vitest";
import { heroVerdict } from "./HomeHero";
import { pictureLayout } from "./NetworkPicture";

const d = (id: string, role: "router" | "access_point", status: "online" | "offline") => ({
  id,
  name: id,
  role,
  status,
});

describe("heroVerdict", () => {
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
