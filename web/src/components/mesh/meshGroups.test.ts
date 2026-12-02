import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ConfirmDialog } from "../ui";
import MeshGroupsCard, { MeshGroupsCardView } from "./MeshGroupsCard";
import MeshPendingHomeCard, { MeshPendingHomeCardView } from "./MeshPendingHomeCard";
import {
  backhaulBadgeText,
  computeMemberHops,
  fetchMeshGroups,
  leaveMeshMember,
  linkHealthPill,
  pendingMeshMembers,
  removeMemberFromGroups,
  roomNamesFromFloorPlan,
} from "./meshGroupViewHelpers";
import type { MeshGroupList, MeshGroupMemberView } from "./meshGroupTypes";

const sampleList: MeshGroupList = {
  groups: [
    {
      id: "stored:1",
      name: "Home Wi-Fi",
      derived: false,
      link_health: { state: "weak", summary: "One link has weak signal" },
      members: [
        {
          device_id: "d2",
          device_name: "Living room AP",
          backhaul: "wired",
          status: "ready",
          link_health: { state: "ok", summary: "Healthy" },
        },
        {
          device_id: "d3",
          device_name: "Upstairs AP",
          backhaul: "wifi",
          parent_device_id: "d2",
          status: "ready",
          link_health: {
            state: "ok",
            summary: "The link is up and stable.",
            signal_dbm: -61,
            peers: 1,
          },
        },
        {
          device_id: "d4",
          device_name: "Garage AP",
          backhaul: "wifi",
          parent_device_id: "d3",
          status: "ready",
          link_health: {
            state: "weak",
            summary: "Weak signal; move closer or add a cable.",
            signal_dbm: -79,
            peers: 1,
          },
        },
      ],
    },
    {
      id: "derived:a1b2c3d4",
      name: "Guest Wing",
      derived: true,
      link_health: { state: "ok", summary: "All links healthy" },
      members: [
        {
          device_id: "d2",
          device_name: "Living room AP",
          backhaul: "wired",
          status: "ready",
          link_health: { state: "ok", summary: "Healthy" },
        },
        {
          device_id: "d5",
          device_name: "Hallway AP",
          backhaul: "wifi",
          parent_device_id: "d2",
          status: "pending",
          link_health: { state: "unknown", summary: "Not checked yet" },
        },
      ],
    },
  ],
  can_start_new: true,
  default_name: "Home Wi-Fi",
};

const readyOnlyList: MeshGroupList = {
  groups: [sampleList.groups[0]],
  can_start_new: true,
  default_name: "Home Wi-Fi",
};

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("MJ3 mesh group view", () => {
  it("dark rule: renders nothing when gate is off (404 / null)", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(new Response(JSON.stringify({ error: "Not found" }), { status: 404 })),
    );
    expect(await fetchMeshGroups()).toBeNull();

    const wifiHtml = renderToStaticMarkup(
      createElement(MeshGroupsCard, { initialList: null, simple: true }),
    );
    const homeHtml = renderToStaticMarkup(
      createElement(MeshPendingHomeCard, { initialList: null }),
    );
    expect(wifiHtml).toBe("");
    expect(homeHtml).toBe("");
  });

  it("computes wired vs Wi-Fi hop counts with cycle guard", () => {
    const members = sampleList.groups[0].members;
    expect(backhaulBadgeText(members[0], members)).toBe("Cable");
    expect(backhaulBadgeText(members[1], members)).toBe("Wi-Fi · 1 hop");
    expect(backhaulBadgeText(members[2], members)).toBe("Wi-Fi · 2 hops");

    const cyclic: MeshGroupMemberView[] = [
      {
        device_id: "a",
        device_name: "AP A",
        backhaul: "wifi",
        parent_device_id: "b",
        status: "ready",
        link_health: {},
      },
      {
        device_id: "b",
        device_name: "AP B",
        backhaul: "wifi",
        parent_device_id: "a",
        status: "ready",
        link_health: {},
      },
      {
        device_id: "c",
        device_name: "AP C",
        backhaul: "wifi",
        parent_device_id: "c",
        status: "ready",
        link_health: {},
      },
    ];
    expect(computeMemberHops(cyclic[0], cyclic)).toBe(2);
    expect(computeMemberHops(cyclic[2], cyclic)).toBe(1);
  });

  it("renders group list, room names, backhaul badges, health pills, and hides raw terms in Simple", () => {
    const rooms = roomNamesFromFloorPlan({
      rooms: [
        { id: "r1", name: "Living room", x: 0, y: 0, w: 6, h: 6 },
        { id: "r2", name: "Garage", x: 6, y: 0, w: 6, h: 6 },
      ],
      placements: [
        { device_id: "d2", x: 2, y: 2 },
        { device_id: "d4", x: 8, y: 3 },
      ],
    });
    expect(rooms).toEqual({ d2: "Living room", d4: "Garage" });

    const html = renderToStaticMarkup(
      createElement(MeshGroupsCardView, {
        list: sampleList,
        roomNames: rooms,
        simple: true,
        onOpenDevice: () => {},
        onOpenRoaming: () => {},
        onRequestLeave: () => {},
      }),
    );

    expect(html).toContain("Home Wi-Fi");
    expect(html).toContain("Guest Wing");
    expect(html).toContain("Living room AP");
    expect(html).toContain("Living room");
    expect(html).toContain("Cable");
    expect(html).toContain("Wi-Fi · 1 hop");
    expect(html).toContain("Wi-Fi · 2 hops");
    expect(html).toContain("Healthy");
    expect(html).toContain("Weak signal");
    expect(html).toContain("Not checked yet");
    expect(html).toContain("Pending");
    expect(html).toContain("Link by Wi-Fi");
    expect(html).toContain("Roaming profile");
    expect(html).not.toContain("Leave this mesh");
    expect(html).not.toContain("Derived");
    expect(html).not.toContain("Saved");

    const beforeDetails = html.split("<details")[0];
    expect(beforeDetails).not.toMatch(/\b(802\.11s|SAE|dBm)\b/i);
    expect(html).toContain("802.11s");
    expect(html).toContain("-79 dBm");

    expect(linkHealthPill({ status: "down" }).label).toBe("Link down");
  });

  it("renders Home pending guided card for single and multiple pending members and hides when ready", () => {
    const singlePending = pendingMeshMembers(sampleList);
    expect(singlePending).toHaveLength(1);

    const singleHtml = renderToStaticMarkup(
      createElement(MeshPendingHomeCard, { initialList: sampleList }),
    );
    expect(singleHtml).toContain("Finish setting up Hallway AP");
    expect(singleHtml).toContain("Guest Wing");
    expect(singleHtml).toContain("Wi-Fi");
    expect(singleHtml).toContain("still needs its setup steps");
    expect(singleHtml).toContain("Open device setup");
    expect(singleHtml).toContain("Roaming profile");

    const multiPending = [
      ...singlePending,
      {
        group: sampleList.groups[0],
        member: {
          device_id: "d6",
          device_name: "Studio AP",
          backhaul: "wired" as const,
          status: "pending" as const,
          link_health: {},
        },
      },
    ];
    const multiHtml = renderToStaticMarkup(
      createElement(MeshPendingHomeCardView, {
        pending: multiPending,
        onOpenDevice: () => {},
        onOpenRoaming: () => {},
      }),
    );
    expect(multiHtml).toContain("Finish setting up 2 mesh devices");
    expect(multiHtml).toContain("Finish setting up Hallway AP");
    expect(multiHtml).toContain("Finish setting up Studio AP");
    expect(multiHtml).toContain("Cable");

    const readyHtml = renderToStaticMarkup(
      createElement(MeshPendingHomeCard, { initialList: readyOnlyList }),
    );
    expect(readyHtml).toBe("");
  });

  it("shows Leave this mesh in Expert mode, renders list-only confirm copy, removes on 204, handles 404/405", async () => {
    const expertHtml = renderToStaticMarkup(
      createElement(MeshGroupsCardView, {
        list: sampleList,
        simple: false,
        role: "admin",
        onOpenDevice: () => {},
        onOpenRoaming: () => {},
        onRequestLeave: () => {},
      }),
    );
    expect(expertHtml).toContain("Leave this mesh");
    expect(expertHtml).toContain("Saved");
    expect(expertHtml).toContain("Derived");
    expect(expertHtml).toContain("-61 dBm");

    const confirmHtml = renderToStaticMarkup(
      createElement(ConfirmDialog, {
        title: "Leave this mesh?",
        body: "Removes Upstairs AP from the mesh group list only. Nothing changes on the device.",
        confirmLabel: "Leave this mesh",
        onConfirm: () => {},
        onCancel: () => {},
      }),
    );
    expect(confirmHtml).toContain(
      "Removes Upstairs AP from the mesh group list only. Nothing changes on the device.",
    );

    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ error: "Not found" }), { status: 404 }))
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: "Method not allowed" }), { status: 405 }),
      );
    vi.stubGlobal("document", { cookie: "om_csrf=demo-token" });
    vi.stubGlobal("fetch", fetchMock);

    const okRes = await leaveMeshMember("stored:1", "d3");
    expect(okRes).toEqual({ ok: true });
    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      "/api/network/mesh-groups/stored%3A1/members/d3",
      expect.objectContaining({ method: "DELETE" }),
    );

    const afterRemove = removeMemberFromGroups(sampleList.groups, "stored:1", "d3");
    expect(afterRemove[0].members.map((m) => m.device_id)).toEqual(["d2", "d4"]);

    const res404 = await leaveMeshMember("stored:1", "d4");
    expect(res404).toEqual({
      ok: false,
      unavailable: true,
      error: "Removing a member is not available on this server yet.",
    });

    const res405 = await leaveMeshMember("stored:1", "d4");
    expect(res405).toEqual({
      ok: false,
      unavailable: true,
      error: "Removing a member is not available on this server yet.",
    });
  });
});
