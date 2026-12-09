import { describe, expect, it } from "vitest";
import { compareReleases, releaseChoices, releaseWarning } from "./releaseChoices";

const rel = (version: string, snapshot = false, release_candidate = false) => ({
  version,
  branch: "x",
  snapshot,
  release_candidate,
});

describe("releaseChoices", () => {
  const list = [
    rel("SNAPSHOT", true),
    rel("25.12.0-rc1", false, true),
    rel("25.12.6"),
    rel("21.02.7"),
  ];
  it("groups installed, final, candidate, snapshot", () => {
    expect(releaseChoices(list, "25.12.6").map((c) => c.label)).toEqual([
      "25.12.6 (installed)",
      "Release: 21.02.7",
      "Release candidate: 25.12.0-rc1",
      "Snapshot, not final: SNAPSHOT",
    ]);
  });
  it("warns on same, older and non-final", () => {
    expect(releaseWarning(list, "25.12.6", "25.12.6")).toMatch(/already installed/);
    expect(releaseWarning(list, "21.02.7", "25.12.6")).toMatch(/older/);
    expect(releaseWarning(list, "SNAPSHOT", "25.12.6")).toMatch(/not a final/);
    expect(releaseWarning(list, "25.12.7", "25.12.6")).toBe("");
  });
  it("compares numbers", () => {
    expect(compareReleases("24.10.2", "23.05.5")).toBe(1);
    expect(compareReleases("21.02.7", "21.02.7")).toBe(0);
  });
});
