import { createElement, createRef } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import PlanCanvas from "./floorplan/PlanCanvas";
import { foreignRouterCanvasPos } from "./floorplan/geometry";
import type { PanZoom } from "./floorplan/usePanZoom";
import { NetworkPicture, pictureLayout } from "./NetworkPicture";
import NetworkTopologyGraph from "./NetworkTopologyGraph";
import { FOREIGN_ROUTER_ID, foreignRouterNode } from "../networkMode";
import { topologyRootParent } from "../topologyGraph";
import type { FloorPlan, NetworkDevice, NetworkSwitch } from "../types";

const apDev: NetworkDevice = {
  device_id: "d2",
  device_name: "Living room AP",
  address: "192.168.1.2",
  role: "access_point",
  status: "ready",
  release: "24.10.4",
  switch: "dsa",
  ports: [{ name: "lan1", kind: "ethernet", present: true, up: true, speed_mbps: 1000 }],
  vlans: [],
  networks: [],
  uplink_kind: "switch",
  uplink_name: "Garage switch",
  uplink_port: "port 4",
  uplink_local_port: "wan",
};

const sw1: NetworkSwitch = {
  id: "s1",
  name: "Garage switch",
  address: "192.168.1.20",
  port_count: 8,
  notes: "",
  created_at: "",
  updated_at: "",
};

describe("AO5 Home NetworkPicture foreign router", () => {
  it("keeps router-absent fallback pointing to internet when apOnly is false", () => {
    const out = pictureLayout(
      [{ id: "d2", name: "AP", role: "access_point", status: "online" }],
      {},
    );
    expect(out.nodes.some((n) => n.id === FOREIGN_ROUTER_ID)).toBe(false);
    expect(out.links[0]).toMatchObject({ from: "internet", to: "d2" });
  });

  it("inserts unmanaged foreign router node between internet and APs when apOnly is true", () => {
    const out = pictureLayout(
      [{ id: "d2", name: "Living room AP", role: "access_point", status: "online" }],
      { d2: 3 },
      { apOnly: true, routerKind: "other" },
    );
    const foreign = out.nodes.find((n) => n.id === FOREIGN_ROUTER_ID);
    expect(foreign).toMatchObject({
      role: "router",
      name: "Your router",
      unmanaged: true,
      sub: "Not managed",
    });
    expect(out.links).toContainEqual({
      from: "internet",
      to: FOREIGN_ROUTER_ID,
      down: false,
      unmanaged: true,
    });
    expect(out.links).toContainEqual({ from: FOREIGN_ROUTER_ID, to: "d2", down: false });

    const svg = renderToStaticMarkup(
      createElement(NetworkPicture, {
        devices: [{ id: "d2", name: "Living room AP", role: "access_point", status: "online" }],
        clientsBy: { d2: 3 },
        apOnly: true,
        routerKind: "other",
      }),
    );
    expect(svg).toContain("net-node router unmanaged");
    expect(svg).toContain("Your router");
    expect(svg).toContain("Not managed");
  });
});

describe("AO5 Connections NetworkTopologyGraph foreign router", () => {
  it("resolves topologyRootParent correctly across modes", () => {
    const info = foreignRouterNode({ network_mode: "ap_only", router_kind: "other" }, []);
    expect(topologyRootParent("d1", info)).toBe("d1");
    expect(topologyRootParent(undefined, info)).toBe(FOREIGN_ROUTER_ID);
    expect(topologyRootParent(undefined, null)).toBe("internet");
  });

  it("draws the unmanaged foreign router node in apOnly mode without actions", () => {
    const html = renderToStaticMarkup(
      createElement(NetworkTopologyGraph, {
        devices: [apDev],
        links: [],
        switches: [sw1],
        clients: [],
        usage: [],
        connectionLinks: [],
        hasLinkFeed: true,
        canEdit: true,
        apOnly: true,
        routerKind: "other",
        onLinksChanged: () => {},
      }),
    );
    expect(html).toContain("topo-node unmanaged");
    expect(html).toContain("Your router");
    expect(html).toContain("Not managed");
    expect(html).not.toContain("Change where this is plugged in");
    expect(html).not.toContain("Open device");
  });

  it("omits unmanaged foreign router node when apOnly is false (dark gate)", () => {
    const html = renderToStaticMarkup(
      createElement(NetworkTopologyGraph, {
        devices: [apDev],
        links: [],
        switches: [sw1],
        clients: [],
        usage: [],
        connectionLinks: [],
        hasLinkFeed: true,
        canEdit: true,
        apOnly: false,
        onLinksChanged: () => {},
      }),
    );
    expect(html).not.toContain("topo-node unmanaged");
  });
});

describe("AO5 Map PlanCanvas unmanaged foreign router node", () => {
  const plan: FloorPlan = {
    rooms: [{ id: "r1", name: "Living room", x: 0, y: 0, w: 6, h: 4 }],
    placements: [{ device_id: "d2", x: 3, y: 2 }],
  };
  const dummyPz: PanZoom = {
    vx: -1.4,
    vy: -1.4,
    vw: 10,
    vh: 8,
    k: 1,
    down: () => {},
    move: () => false,
    up: () => {},
    zoomIn: () => {},
    zoomOut: () => {},
    fit: () => {},
    flyTo: () => {},
    home: () => {},
  };

  it("places foreign router outside room interiors without mutating placements", () => {
    const pos = foreignRouterCanvasPos(plan.rooms, plan.placements);
    expect(pos.y).toBeGreaterThan(4);
    expect(plan.placements.some((p) => p.device_id === FOREIGN_ROUTER_ID)).toBe(false);
  });

  it("renders read-only foreign router group on PlanCanvas only when provided", () => {
    const baseProps = {
      svg: createRef<SVGSVGElement>(),
      plan,
      img: null,
      adjust: false,
      cropping: false,
      draft: null,
      pz: dummyPz,
      px: 0.01,
      P: (n: number) => n * 0.01,
      scaleLen: 1,
      unit: "m" as const,
      online: () => true,
      editing: false,
      tool: "select" as const,
      sel: null,
      select: () => {},
      guides: {},
      drawing: null,
      ed: { start: () => {}, down: () => {}, move: () => {}, up: () => {} },
      hoverRoom: "",
      setHoverRoom: () => {},
      hover: "",
      setHover: () => {},
      focusId: "",
      dots: [],
      wiredDot: undefined,
      nameOf: () => "Living room AP",
      renameRoom: () => {},
      calibrated: new Set<string>(),
      zoomRoom: "",
      zoom: () => {},
      coverage: null,
    };

    const hiddenSvg = renderToStaticMarkup(
      createElement(PlanCanvas, { ...baseProps, foreignRouter: null }),
    );
    expect(hiddenSvg).not.toContain("fp-foreign-router");

    const pos = foreignRouterCanvasPos(plan.rooms, plan.placements);
    const shownSvg = renderToStaticMarkup(
      createElement(PlanCanvas, {
        ...baseProps,
        foreignRouter: {
          id: FOREIGN_ROUTER_ID,
          name: "Your router (not managed)",
          detail: "Main router · Not managed by OpenManage.",
          ...pos,
        },
      }),
    );
    expect(shownSvg).toContain("fp-foreign-router");
    expect(shownSvg).toContain("Your router (not managed)");
    expect(shownSvg).toContain('pointer-events="none"');
  });
});
