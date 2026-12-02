import { describe, expect, it } from "vitest";
import type { Device } from "../../types";
import {
  canRunApSpeed,
  linkLabel,
  mbps,
  speedPeers,
  verdictText,
  verdictTone,
} from "./apSpeedHelpers";

const dev = (id: string, over: Partial<Device> = {}): Device => ({
  id,
  name: id,
  address: "192.168.1.2",
  model: "",
  firmware: "",
  status: "online",
  last_seen_at: "",
  enrollable: false,
  config_drift: false,
  role: "access_point",
  dhcp_host: false,
  has_key: true,
  wifi_absent: false,
  ...over,
});

describe("ap speed helpers", () => {
  it("lists only other enrolled online devices", () => {
    const a = dev("a");
    const list = [a, dev("b"), dev("c", { status: "offline" }), dev("d", { has_key: false })];
    expect(speedPeers(a, list).map((d) => d.id)).toEqual(["b"]);
    expect(canRunApSpeed("admin", a, list)).toBe(true);
    expect(canRunApSpeed("readonly", a, list)).toBe(false);
    expect(canRunApSpeed("admin", a, [a])).toBe(false);
  });
  it("words", () => {
    expect(linkLabel("wired")).toBe("Cable");
    expect(verdictTone("great")).toBe("ok");
    expect(verdictTone("slow: a cable should do better")).toBe("bad");
    expect(verdictText("slow: a cable should do better, check the cable")).toBe(
      "Slow. A cable should do better, check the cable.",
    );
    expect(mbps(941.2)).toBe("941");
    expect(mbps(12.34)).toBe("12.3");
  });
});
