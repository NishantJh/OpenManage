import { describe, expect, it } from "vitest";
import { validateIGMPPreview } from "./igmpSnoopingHelpers";
import type { IGMPSnoopingStatus } from "../types";

const routerStatus: IGMPSnoopingStatus = {
  device_id: "d1",
  device_name: "Router",
  role: "router",
  bridges: [
    {
      section: "br_lan_dev",
      name: "br-lan",
      igmp_snooping: false,
      multicast_querier: false,
      is_management: true,
    },
  ],
  has_querier: false,
  mdns_clients: [],
  recommended: false,
  prefer_m2u_note: "Prefer multicast to unicast on Wi-Fi first.",
  known_issues: ["Requires a querier"],
};

describe("igmpSnoopingHelpers", () => {
  it("refuses AP without querier unless querier override set", () => {
    const res = validateIGMPPreview({
      section: "br_lan_dev",
      enabled: true,
      multicastQuerier: false,
      acknowledgeMDNS: false,
      status: { ...routerStatus, role: "access_point", has_querier: false },
    });
    expect(res.ok).toBe(false);
  });

  it("requires mDNS ack when mDNS devices are present in the store", () => {
    const blocked = validateIGMPPreview({
      section: "br_lan_dev",
      enabled: true,
      multicastQuerier: true,
      acknowledgeMDNS: false,
      status: { ...routerStatus, mdns_clients: ["Apple TV"] },
    });
    expect(blocked.ok).toBe(false);

    const allowed = validateIGMPPreview({
      section: "br_lan_dev",
      enabled: true,
      multicastQuerier: true,
      acknowledgeMDNS: true,
      status: { ...routerStatus, mdns_clients: ["Apple TV"] },
    });
    expect(allowed).toEqual({
      ok: true,
      payload: {
        section: "br_lan_dev",
        enabled: true,
        multicast_querier: true,
        acknowledge_mdns: true,
      },
    });
  });

  it("allows disabling cleanly without ack", () => {
    expect(
      validateIGMPPreview({
        section: "br_lan_dev",
        enabled: false,
        multicastQuerier: false,
        acknowledgeMDNS: false,
        status: { ...routerStatus, mdns_clients: ["Apple TV"] },
      }),
    ).toEqual({ ok: true, payload: { section: "br_lan_dev", enabled: false } });
  });
});
