import { describe, expect, it } from "vitest";
import {
  DFS_CHANNELS,
  NON_DFS_5GHZ_CHANNELS,
  channelChoices,
  dfsApplyText,
  dfsRegionIsKnown,
  isDFSChannel,
  regionFromLive,
} from "./dfsChannels";

describe("dfsChannels", () => {
  it("lists the 5 GHz radar channels but never the weather range", () => {
    expect(DFS_CHANNELS[0]).toBe(52);
    expect(DFS_CHANNELS.at(-1)).toBe(144);
    expect(DFS_CHANNELS).toContain(100);
    expect(DFS_CHANNELS).not.toContain(120);
    expect(DFS_CHANNELS).not.toContain(124);
    expect(DFS_CHANNELS).not.toContain(128);
  });

  it("recognises a DFS channel from a number or a form value", () => {
    expect(isDFSChannel(52)).toBe(true);
    expect(isDFSChannel("100")).toBe(true);
    expect(isDFSChannel("144")).toBe(true);
    expect(isDFSChannel("36")).toBe(false);
    expect(isDFSChannel("149")).toBe(false);
    expect(isDFSChannel("auto")).toBe(false);
    expect(isDFSChannel("")).toBe(false);
    expect(isDFSChannel(undefined)).toBe(false);
  });

  it("offers choices only for 5 GHz, with the non-DFS channels first", () => {
    expect(channelChoices("2g")).toEqual([]);
    expect(channelChoices("6g")).toEqual([]);
    const five = channelChoices("5g");
    expect(five.slice(0, NON_DFS_5GHZ_CHANNELS.length)).toEqual(
      NON_DFS_5GHZ_CHANNELS.map((channel) => ({ channel, dfs: false })),
    );
    expect(five.filter((c) => c.dfs).map((c) => c.channel)).toEqual(DFS_CHANNELS);
  });

  it("counts the radar check down without claiming it finished", () => {
    expect(dfsApplyText(40)).toBe("Checking for radar, about 40 s");
    expect(dfsApplyText(0)).toContain("Still checking for radar");
  });
});

describe("regionFromLive", () => {
  const st = (state: string, region = "ETSI") => ({
    state,
    country: "DE",
    region,
    reason: "why",
    issue_url: "u",
  });
  it("a device with ETSI rules is usable, not unreadable", () => {
    expect(regionFromLive(st("ready")).region).toBe("ETSI");
    expect(dfsRegionIsKnown(regionFromLive(st("ready")))).toBe(true);
  });
  it("maps no-rules states to UNSET with the right fix", () => {
    expect(regionFromLive(st("fix_available", "UNSET"))).toMatchObject({
      region: "UNSET",
      fix: "available",
    });
    expect(regionFromLive(st("no_info", "UNSET"))).toMatchObject({ fix: "none", issueUrl: "u" });
  });
  it("keeps unknown only when the read really failed", () => {
    expect(regionFromLive(st("unknown", "unknown")).region).toBe("unknown");
  });
});
