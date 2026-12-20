import { describe, expect, it } from "vitest";
import { readMapTab } from "./HubPlaceholders";

describe("Map hub tabs", () => {
  it("reads the live connections tab from the URL", () => {
    expect(readMapTab("?tab=live")).toBe("live");
    expect(readMapTab("?tab=picture")).toBe("picture");
    expect(readMapTab("")).toBe("floor-plan");
  });
});
