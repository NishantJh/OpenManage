import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import DeviceCards from "./devices/DeviceCards";
import DevicesTable from "./devices/DevicesTable";
import FasterRoutingCard from "./FasterRoutingCard";
import GuestWifiPage from "./GuestWifiPage";
import HomeApOnlyCard from "./HomeApOnlyCard";
import Ipam, { apOnlyCopyListText, apOnlyReservationCandidates } from "./Ipam";
import NetworkPathTest from "./NetworkPathTest";
import NetworkPlan from "./NetworkPlan";
import RouterRequiredCard, { otherApOnlyReasons } from "./RouterRequiredCard";
import Usage from "./Usage";
import { AP_ONLY_REASON_ITEMS, AP_WORKS_SUMMARY } from "../networkMode";
import { NetworkStateContext, type NetworkStateValue } from "../networkState";
import { setActions } from "../permissions";
import type { Device, IpamView, NetworkState } from "../types";
import { UIPrefsProvider, type UIPrefsController } from "../useUIPrefs";

const apDevice: Device = {
  id: "d2",
  name: "Living room AP",
  address: "192.168.1.2",
  model: "TP-Link Archer AX23",
  firmware: "OpenWrt 24.10.4",
  status: "online",
  last_seen_at: "2026-11-26T00:00:00Z",
  enrollable: false,
  config_drift: false,
  role: "access_point",
  dhcp_host: false,
  has_key: true,
  wifi_absent: false,
};

const routerDevice: Device = {
  ...apDevice,
  id: "d1",
  name: "Main router",
  address: "192.168.1.1",
  model: "GL.iNet GL-MT6000",
  role: "router",
  dhcp_host: true,
};

function netValue(state: NetworkState): NetworkStateValue {
  return {
    state,
    loading: false,
    error: "",
    refresh: async () => {},
    version: 1,
  };
}

function prefsValue(simple: boolean): UIPrefsController {
  return {
    prefs: {
      simple_mode: simple,
      pins: [],
      home_order: [],
      home_hidden: [],
      table_cols: {},
    },
    simple,
    setSimple: async () => {},
    busy: false,
    error: "",
    togglePin: async () => {},
    isPinned: () => false,
    toggleHomeHidden: async () => {},
    setHomeOrder: async () => {},
    setTableCols: async () => {},
  };
}

const routerNetState: NetworkState = {
  generated_at: "2026-11-26T00:00:00Z",
  state_version: 1,
  read_at: "2026-11-26T00:00:00Z",
  read_source: "refresh",
  network_mode: "router",
  router_kind: "unknown",
  devices: [routerDevice, apDevice],
  clients: [],
  user_facts: [],
};

const apOnlyNetState: NetworkState = {
  generated_at: "2026-11-26T00:00:00Z",
  state_version: 2,
  read_at: "2026-11-26T00:00:00Z",
  read_source: "refresh",
  network_mode: "ap_only",
  router_kind: "other",
  devices: [apDevice],
  clients: [],
  user_facts: [],
};

function withProviders(
  state: NetworkState,
  simple: boolean,
  child: ReturnType<typeof createElement>,
) {
  return createElement(
    NetworkStateContext.Provider,
    { value: netValue(state) },
    createElement(UIPrefsProvider, { value: prefsValue(simple), children: child }),
  );
}

describe("RouterRequiredCard and HomeApOnlyCard (AO1)", () => {
  it("renders Simple Why toggle cleanly and hides Expert list in Simple mode", () => {
    const html = renderToStaticMarkup(
      createElement(RouterRequiredCard, {
        action: "preview_vlan_apply",
        role: "admin",
        simple: true,
      }),
    );
    expect(html).toContain("Needs an OpenWrt router");
    expect(html).toContain("Separated networks (VLANs)");
    expect(html).toContain("Add an OpenWrt router");
    expect(html).toContain("Why?");
    expect(html).not.toContain("ap-only-reason-list");
  });

  it("renders Expert reason list without repeating the card's own reason", () => {
    const html = renderToStaticMarkup(
      createElement(RouterRequiredCard, {
        action: "preview_vlan_apply",
        role: "admin",
        simple: false,
      }),
    );
    expect(html).toContain("ap-only-reason-list");
    expect(html).toContain("Faster routing (hardware offload)");
    const others = otherApOnlyReasons(
      "preview_vlan_apply",
      "A VLAN needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
    );
    expect(others.some((o) => o.id === "vlan")).toBe(false);
    expect(others.length).toBe(AP_ONLY_REASON_ITEMS.length - 1);
  });

  it("hides Add an OpenWrt router for readonly users", () => {
    const html = renderToStaticMarkup(
      createElement(RouterRequiredCard, {
        action: "preview_vlan_apply",
        role: "readonly",
        simple: true,
      }),
    );
    expect(html).not.toMatch(/class="[^"]*ui-btn[^"]*"[^>]*>Add an OpenWrt router</);
    expect(html).toContain(">Why?<");
  });

  it("renders HomeApOnlyCard with Check my router for admins and hides Check button for operators", () => {
    const adminHtml = renderToStaticMarkup(
      createElement(HomeApOnlyCard, {
        role: "admin",
        simple: false,
        routerKind: "other",
        devices: [apDevice],
        onAddRouter: () => {},
        initialDismissed: false,
      }),
    );
    expect(adminHtml).toContain("Your main router is not managed by OpenManage");
    expect(adminHtml).toContain("Router not managed");
    expect(adminHtml).not.toContain(">AP-only<");
    expect(adminHtml).toContain(AP_WORKS_SUMMARY);
    expect(adminHtml).toContain("Add an OpenWrt router");
    expect(adminHtml).toContain("Check my router");
    expect(adminHtml).toContain("Features needing an OpenWrt router");

    const openwrtHtml = renderToStaticMarkup(
      createElement(HomeApOnlyCard, {
        role: "admin",
        simple: true,
        routerKind: "openwrt",
        devices: [apDevice],
        onAddRouter: () => {},
        initialDismissed: false,
      }),
    );
    expect(openwrtHtml).toContain("OpenWrt detected");

    const dismissedHtml = renderToStaticMarkup(
      createElement(HomeApOnlyCard, {
        role: "admin",
        simple: true,
        routerKind: "other",
        devices: [apDevice],
        onAddRouter: () => {},
        initialDismissed: true,
      }),
    );
    expect(dismissedHtml).toBe("");

    const opHtml = renderToStaticMarkup(
      createElement(HomeApOnlyCard, {
        role: "operator",
        simple: true,
        routerKind: "unknown",
        devices: [apDevice],
        onAddRouter: () => {},
        initialDismissed: false,
      }),
    );
    expect(opHtml).toContain("Add an OpenWrt router");
    expect(opHtml).not.toContain("Check my router");

    const roHtml = renderToStaticMarkup(
      createElement(HomeApOnlyCard, {
        role: "readonly",
        simple: true,
        routerKind: "other",
        devices: [apDevice],
        onAddRouter: () => {},
        initialDismissed: false,
      }),
    );
    expect(roHtml).not.toContain("Add an OpenWrt router");
    expect(roHtml).not.toContain("Check my router");
  });
});

describe("Devices unmanaged router card and dark parity", () => {
  it("shows non-interactive Main router, not managed card with no LEDs only in ap_only mode", () => {
    const apOnlyCards = renderToStaticMarkup(
      createElement(DeviceCards, {
        devices: [apDevice],
        visible: [apDevice],
        ready: new Set<string>(),
        clients: [],
        loading: false,
        filterActive: false,
        onOpen: () => {},
        onAdd: () => {},
        onAddRouter: () => {},
        onShowAll: () => {},
        apOnly: true,
        routerKind: "other",
      }),
    );
    expect(apOnlyCards).toContain("Main router, not managed");
    expect(apOnlyCards).toContain("ui-art-unmanaged");
    expect(apOnlyCards).toContain("is-unmanaged");
    expect(apOnlyCards).toContain("Add an OpenWrt router");

    const roCards = renderToStaticMarkup(
      createElement(DeviceCards, {
        devices: [apDevice],
        visible: [apDevice],
        ready: new Set<string>(),
        clients: [],
        loading: false,
        filterActive: false,
        onOpen: () => {},
        onAdd: () => {},
        onShowAll: () => {},
        apOnly: true,
        routerKind: "other",
      }),
    );
    expect(roCards).toContain("Main router, not managed");
    expect(roCards).not.toContain("Add an OpenWrt router");

    const routerCards = renderToStaticMarkup(
      createElement(DeviceCards, {
        devices: [routerDevice, apDevice],
        visible: [routerDevice, apDevice],
        ready: new Set<string>(),
        clients: [],
        loading: false,
        filterActive: false,
        onOpen: () => {},
        onAdd: () => {},
        onShowAll: () => {},
        apOnly: false,
        routerKind: "unknown",
      }),
    );
    expect(routerCards).not.toContain("Main router, not managed");
    expect(routerCards).not.toContain("ui-art-unmanaged");
  });

  it("shows read-only unmanaged router notice in DevicesTable only in ap_only mode", () => {
    const apOnlyTable = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        false,
        createElement(DevicesTable, {
          devices: [apDevice],
          filtered: [apDevice],
          loading: false,
          query: "",
          chip: "all",
          updateReady: new Set<string>(),
          needs: new Set<string>(),
          onChip: () => {},
          onAdd: () => {},
          onAddRouter: () => {},
          onQuery: () => {},
          apOnly: true,
          routerKind: "other",
        }),
      ),
    );
    expect(apOnlyTable).toContain("Main router, not managed");
    expect(apOnlyTable).toContain("Add an OpenWrt router");

    const roTable = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        false,
        createElement(DevicesTable, {
          devices: [apDevice],
          filtered: [apDevice],
          loading: false,
          query: "",
          chip: "all",
          updateReady: new Set<string>(),
          needs: new Set<string>(),
          onChip: () => {},
          onAdd: () => {},
          onQuery: () => {},
          apOnly: true,
          routerKind: "other",
        }),
      ),
    );
    expect(roTable).toContain("Main router, not managed");
    expect(roTable).not.toContain("Add an OpenWrt router");

    const routerTable = renderToStaticMarkup(
      withProviders(
        routerNetState,
        false,
        createElement(DevicesTable, {
          devices: [routerDevice, apDevice],
          filtered: [routerDevice, apDevice],
          loading: false,
          query: "",
          chip: "all",
          updateReady: new Set<string>(),
          needs: new Set<string>(),
          onChip: () => {},
          onAdd: () => {},
          onQuery: () => {},
          apOnly: false,
        }),
      ),
    );
    expect(routerTable).not.toContain("Main router, not managed");
  });
});

describe("Affected router pages in router vs ap_only modes", () => {
  it("NetworkPlan swaps router VLAN planner for RouterRequiredCard in ap_only while keeping LinkByWifiCard", () => {
    const apOnlyHtml = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        false,
        createElement(NetworkPlan, { role: "admin", simple: false, networkState: apOnlyNetState }),
      ),
    );
    expect(apOnlyHtml).toContain("Needs an OpenWrt router");
    expect(apOnlyHtml).toContain("Separated networks (VLANs)");
    expect(apOnlyHtml).toContain("Link by Wi-Fi");
    expect(apOnlyHtml).not.toContain("What to separate");

    const routerHtml = renderToStaticMarkup(
      withProviders(
        routerNetState,
        false,
        createElement(NetworkPlan, { role: "admin", simple: false, networkState: routerNetState }),
      ),
    );
    expect(routerHtml).toContain("What to separate");
    expect(routerHtml).not.toContain("Needs an OpenWrt router");
  });

  it("NetworkPathTest shows RouterRequiredCard in ap_only and path form in router mode", () => {
    const apOnlyHtml = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        false,
        createElement(NetworkPathTest, { role: "admin", simple: false }),
      ),
    );
    expect(apOnlyHtml).toContain("Tagged-path test");
    expect(apOnlyHtml).toContain("Add an OpenWrt router");
    expect(apOnlyHtml).not.toContain("Preview test");

    const routerHtml = renderToStaticMarkup(
      withProviders(
        routerNetState,
        false,
        createElement(NetworkPathTest, { role: "admin", simple: false }),
      ),
    );
    expect(routerHtml).toContain("Test a tagged path");
    expect(routerHtml).not.toContain("Needs an OpenWrt router");
  });

  it("GuestWifiPage keeps SharedGuestNetwork active and appends Separate guest network card only in ap_only", () => {
    const apOnlyHtml = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        true,
        createElement(GuestWifiPage, {
          devices: [apDevice],
          role: "admin",
          simple: true,
          networkState: apOnlyNetState,
        }),
      ),
    );
    expect(apOnlyHtml).toContain("Shared guest network");
    expect(apOnlyHtml).toContain("Guests share your home network");
    expect(apOnlyHtml).toContain("Separate guest network");

    const routerHtml = renderToStaticMarkup(
      withProviders(
        routerNetState,
        true,
        createElement(GuestWifiPage, {
          devices: [routerDevice, apDevice],
          role: "admin",
          simple: true,
          networkState: routerNetState,
        }),
      ),
    );
    expect(routerHtml).toContain("Create guest Wi-Fi");
    expect(routerHtml).toContain("Separate guest VLAN");
    expect(routerHtml).toContain("Shared guest Wi-Fi");
    expect(routerHtml).not.toContain("Needs an OpenWrt router");
  });

  it("FasterRoutingCard swaps offload toggles for RouterRequiredCard in ap_only mode", () => {
    const apOnlyHtml = renderToStaticMarkup(
      createElement(FasterRoutingCard, {
        device: apDevice,
        role: "admin",
        simple: false,
        networkState: apOnlyNetState,
      }),
    );
    expect(apOnlyHtml).toContain("Faster routing");
    expect(apOnlyHtml).toContain("Add an OpenWrt router");

    const routerHtml = renderToStaticMarkup(
      createElement(FasterRoutingCard, {
        device: routerDevice,
        role: "admin",
        simple: false,
        networkState: routerNetState,
      }),
    );
    expect(routerHtml).toContain("Checking offload hardware support");
    expect(routerHtml).not.toContain("Needs an OpenWrt router");
  });

  it("Usage hides AP-only notice in router mode and formats AP-only copy when loading/empty", () => {
    const routerHtml = renderToStaticMarkup(
      createElement(Usage, {
        role: "admin",
        devices: [routerDevice, apDevice],
        networkState: routerNetState,
      }),
    );
    expect(routerHtml).toContain("Nothing to show.");
    expect(routerHtml).not.toContain("Whole-home Internet (WAN) usage");

    const apOnlyHtml = renderToStaticMarkup(
      createElement(Usage, {
        role: "admin",
        devices: [apDevice],
        simple: false,
        networkState: apOnlyNetState,
      }),
    );
    expect(apOnlyHtml).toContain("Whole-home Internet (WAN) usage");
    expect(apOnlyHtml).toContain("Add an OpenWrt router");
    expect(apOnlyHtml).toContain("Faster routing (hardware offload)");
  });

  it("Ipam renders Reserved on my router + copy list in ap_only and router reservations in router mode", () => {
    setActions(["*"]);
    const baseView: IpamView = {
      network_mode: "ap_only",
      subnets: [
        {
          device_id: "d2",
          device_name: "Living room AP",
          interface: "lan",
          router_address: "192.168.1.1",
          cidr: "192.168.1.0/24",
        },
      ],
      addresses: [
        {
          ip: "192.168.1.50",
          hostname: "printer",
          mac_hint: "00:11:22:••:••:••",
          sources: ["neighbour"],
          seen_on: ["Living room AP"],
          last_seen: "2026-11-26T00:00:00Z",
          subnet: "192.168.1.0/24",
          in_pool: false,
          fixed_ip: false,
        },
        {
          ip: "192.168.1.99",
          hostname: "",
          mac_hint: "",
          sources: ["note"],
          seen_on: [],
          last_seen: null,
          subnet: "192.168.1.0/24",
          in_pool: false,
          fixed_ip: false,
        },
      ],
      routers: [],
      conflicts: [],
      notes: [],
      live_as_of: null,
      live_stale: false,
    };
    const candidates = apOnlyReservationCandidates(baseView.addresses);
    expect(candidates).toHaveLength(1);
    expect(apOnlyCopyListText(baseView.addresses)).toBe("192.168.1.50\tprinter\t00:11:22:••:••:••");

    const resHtml = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        false,
        createElement(Ipam, {
          role: "admin",
          simple: false,
          networkState: apOnlyNetState,
          initialView: baseView,
          initialTab: "reservations",
        }),
      ),
    );
    expect(resHtml).toContain("Reserved on my router");
    expect(resHtml).toContain("Copy list for your main router");
    expect(resHtml).toContain("192.168.1.50");

    const autoHtml = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        false,
        createElement(Ipam, {
          role: "admin",
          simple: false,
          networkState: apOnlyNetState,
          initialView: baseView,
          initialTab: "auto",
        }),
      ),
    );
    expect(autoHtml).toContain("Apply DHCP reservation");
    expect(autoHtml).toContain("Add an OpenWrt router");

    const routerView: IpamView = {
      ...baseView,
      network_mode: "router",
      routers: [
        {
          device_id: "d1",
          name: "Main router",
          snapshot_captured_at: "2026-11-26T00:00:00Z",
          polled_at: "2026-11-26T00:00:00Z",
          has_leases: true,
        },
      ],
    };
    const routerResHtml = renderToStaticMarkup(
      withProviders(
        routerNetState,
        false,
        createElement(Ipam, {
          role: "admin",
          simple: false,
          networkState: routerNetState,
          initialView: routerView,
          initialTab: "reservations",
        }),
      ),
    );
    expect(routerResHtml).toContain("Add reservation");
    expect(routerResHtml).not.toContain("Reserved on my router");
  });
});
