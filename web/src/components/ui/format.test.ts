import { describe, expect, it } from "vitest";
import { bytesText } from "./format";

describe("bytesText", () => {
  it("uses plain bytes under 1000", () => {
    expect(bytesText(0)).toBe("0 B");
    expect(bytesText(999)).toBe("999 B");
  });
  it("scales units and precision", () => {
    expect(bytesText(1000)).toBe("1.00 KB");
    expect(bytesText(12400)).toBe("12.4 KB");
    expect(bytesText(123456)).toBe("123 KB");
    expect(bytesText(3_100_000)).toBe("3.10 MB");
    expect(bytesText(1_200_000_000)).toBe("1.20 GB");
  });
  it("stops at TB", () => {
    expect(bytesText(5e15)).toBe("5000 TB");
  });
});
