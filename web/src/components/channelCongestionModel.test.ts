import { describe, expect, it } from "vitest";
import type { ChannelCongestionDevice, ChannelCongestionRadio } from "../types";
import {
  bandLabels,
  channelBarTitle,
  channelPercent,
  channelTone,
  primaryRadio,
  radioInsights,
  radioSourceNote,
  radioSummary,
} from "./channelCongestionModel";

const radio: ChannelCongestionRadio = {
  band: "5g",
  channel: 44,
  measured: true,
  channels: [
    { channel: 36, busy: 15, measured: true },
    { channel: 40, busy: 0, measured: true },
    { channel: 44, busy: 82, measured: true, current: true, neighbours: 3 },
  ],
};

describe("channelCongestionModel helpers", () => {
  it("classifies busy percentages into clear, busy and crowded", () => {
    expect(channelTone(0)).toBe("clear");
    expect(channelTone(29.9)).toBe("clear");
    expect(channelTone(30)).toBe("busy");
    expect(channelTone(59.9)).toBe("busy");
    expect(channelTone(60)).toBe("crowded");
    expect(channelTone(Number.NaN)).toBe("clear");
  });

  it("rounds and clamps busy percentages", () => {
    expect(channelPercent(Number.NaN)).toBe(0);
    expect(channelPercent(-4)).toBe(0);
    expect(channelPercent(12.4)).toBe(12);
    expect(channelPercent(120)).toBe(100);
  });

  it("finds the busiest, clearest and current channel", () => {
    const insights = radioInsights(radio);
    expect(insights.busiest?.channel).toBe(44);
    expect(insights.clearest?.channel).toBe(40);
    expect(insights.current?.channel).toBe(44);
    expect(radioInsights({ ...radio, channels: [] })).toEqual({
      busiest: null,
      clearest: null,
      current: null,
    });
  });

  it("picks the primary band for the summary", () => {
    const device: ChannelCongestionDevice = {
      device_id: "d1",
      device_name: "Living room AP",
      radios: [
        { band: "2g", measured: true, channels: [] },
        { band: "6g", measured: true, channels: [] },
        { band: "5g", measured: true, channels: [] },
      ],
    };
    expect(primaryRadio(device)?.band).toBe("5g");
    expect(primaryRadio({ ...device, radios: device.radios.slice(0, 2) })?.band).toBe("6g");
    expect(primaryRadio({ ...device, radios: device.radios.slice(0, 1) })?.band).toBe("2g");
    expect(primaryRadio({ ...device, radios: [] })).toBeNull();
  });

  it("summarises the busiest and clearest channels in words", () => {
    expect(radioSummary(radio)).toBe("Channel 44 is crowded (82% busy). Channel 40 is clear.");
    expect(bandLabels["5g"]).toBe("5 GHz");
  });

  it("says whether bars are measured or estimated", () => {
    expect(radioSourceNote(radio)).toBe("Measured busy time");
    expect(
      radioSourceNote({
        ...radio,
        channels: [{ channel: 36, busy: 10, measured: false }],
      }),
    ).toBe("Estimated from nearby networks");
    expect(
      radioSourceNote({
        ...radio,
        channels: [
          { channel: 36, busy: 10, measured: true },
          { channel: 40, busy: 20, measured: false },
        ],
      }),
    ).toBe("Measured busy time and nearby networks");
  });

  it("labels a bar with its value, source, current state and neighbour count", () => {
    expect(channelBarTitle(radio.channels[2])).toBe(
      "Channel 44, 82% busy, current channel, 3 nearby networks",
    );
    expect(channelBarTitle({ channel: 40, busy: 12.4, measured: false, neighbours: 1 })).toBe(
      "Channel 40, 12% estimated busy, 1 nearby network",
    );
  });
});
