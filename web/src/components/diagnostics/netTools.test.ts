import { describe, expect, it } from "vitest";
import { addRound, lossText, msText, mtuVerdict, portVerdict } from "./netTools";

const round = (rtt: number[], dest: number[]) => ({
  hops: [{ hop: 1, addr: "192.168.1.1", sent: 2, rtts: rtt }],
  destination: { hop: 0, addr: "", sent: 2, rtts: dest },
});

describe("diagnostics helpers", () => {
  it("adds rounds hop by hop and keeps the destination last", () => {
    let rows = addRound([], round([1, 3], [10]));
    rows = addRound(rows, round([2], []));
    expect(rows.map((r) => r.hop)).toEqual(["1", "Destination"]);
    expect(lossText(rows[0]!)).toBe("25%");
    expect(lossText(rows[1]!)).toBe("75%");
    expect(msText(rows[0]!.rtts, "avg")).toBe("2.0 ms");
    expect(msText(rows[0]!.rtts, "max")).toBe("3.0 ms");
  });
  it("shows no loss figure for a hop that never answers", () => {
    expect(lossText({ key: "2", hop: "2", addr: "", sent: 4, rtts: [] })).toBe("-");
  });
  it("explains results", () => {
    expect(portVerdict({ state: "open", millis: 4 }, "a:22").tone).toBe("ok");
    expect(portVerdict({ state: "closed", millis: 4 }, "a:22").title).toBe("Closed");
    expect(mtuVerdict({ status: "ok", mtu: 1400, silent: true }, "a").tone).toBe("warn");
    expect(mtuVerdict({ status: "ok", mtu: 1492, silent: false }, "a").text).toContain("PPPoE");
    expect(mtuVerdict({ status: "no_answer", mtu: 0, silent: false }, "a").tone).toBe("warn");
  });
});
