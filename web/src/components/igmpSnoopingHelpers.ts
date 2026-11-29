import type { IGMPSnoopingStatus } from "../types";

export function validateIGMPPreview(params: {
  section: string;
  enabled: boolean;
  multicastQuerier: boolean;
  acknowledgeMDNS: boolean;
  status: IGMPSnoopingStatus;
}): { ok: true; payload: Record<string, unknown> } | { ok: false; error: string } {
  const { section, enabled, multicastQuerier, acknowledgeMDNS, status } = params;
  if (!section) {
    return { ok: false, error: "Choose a bridge first." };
  }
  if (!enabled) {
    return { ok: true, payload: { section, enabled: false } };
  }
  if (status.role !== "router" && !status.has_querier && !multicastQuerier) {
    return {
      ok: false,
      error: "No IGMP querier is active on the router. Turn on querier on the router first.",
    };
  }
  if (status.mdns_clients.length > 0 && !acknowledgeMDNS) {
    return {
      ok: false,
      error: "Tick the mDNS/AirPlay/Chromecast acknowledgement before turning on IGMP snooping.",
    };
  }
  return {
    ok: true,
    payload: {
      section,
      enabled: true,
      multicast_querier: multicastQuerier,
      acknowledge_mdns: acknowledgeMDNS,
    },
  };
}
