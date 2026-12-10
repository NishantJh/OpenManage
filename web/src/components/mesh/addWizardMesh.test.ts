import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { Device, FloorPlan } from "../../types";
import AddApWizard from "../AddApWizard";
import AddWizardMeshStep from "./AddWizardMeshStep";
import {
  availablePartnerAPs,
  buildMeshPlanRequest,
  findPendingMeshMember,
  formatGroupSummary,
  hasWpadBlocker,
  isMeshStepVisible,
  plainStepSentence,
  resumeCommitFromPending,
  roomNamesFromFloorPlan,
  splitPlanWarnings,
  stepsForBackhaul,
  type MeshGroupCommitResponse,
  type MeshGroupList,
  type MeshGroupPlan,
} from "./meshGroupTypes";

const newAp: Device = {
  id: "d-new",
  name: "Hallway AP",
  address: "192.168.1.24",
  model: "TP-Link Archer AX23",
  firmware: "OpenWrt 24.10.4",
  status: "online",
  last_seen_at: "2026-12-01T12:00:00Z",
  enrollable: false,
  config_drift: false,
  role: "access_point",
  dhcp_host: false,
  has_key: true,
  wifi_absent: false,
};

const existingAp1: Device = {
  ...newAp,
  id: "d2",
  name: "Living room AP",
  address: "192.168.1.2",
};

const existingAp2: Device = {
  ...newAp,
  id: "d3",
  name: "Upstairs AP",
  address: "192.168.1.3",
};

const routerDev: Device = {
  ...newAp,
  id: "d1",
  name: "Main router",
  address: "192.168.1.1",
  role: "router",
};

const sampleFloorPlan: FloorPlan = {
  rooms: [
    { id: "r1", name: "Living room", x: 0, y: 0, w: 6, h: 5 },
    { id: "r2", name: "Bedroom", x: 6, y: 0, w: 5, h: 5 },
  ],
  placements: [
    { device_id: "d2", x: 2, y: 2 },
    { device_id: "d3", x: 8, y: 3 },
  ],
};

const sampleList: MeshGroupList = {
  groups: [
    {
      id: "stored:1",
      name: "Home Wi-Fi",
      derived: false,
      link_health: { state: "ok" },
      members: [
        {
          device_id: "d2",
          device_name: "Living room AP",
          backhaul: "wired",
          status: "ready",
          link_health: { state: "ok" },
        },
      ],
    },
  ],
  can_start_new: true,
  default_name: "Home Wi-Fi",
};

const noop = () => {};

describe("AddWizardMeshStep & AddApWizard (MJ2)", () => {
  it("1. gate off (404 / null list) leaves AddApWizard unchanged with zero mesh UI", () => {
    const htmlOff = renderToStaticMarkup(
      createElement(AddApWizard, {
        initialMeshGroups: null,
        onClose: noop,
        onAdded: noop,
        onAdvanced: noop,
      }),
    );
    expect(htmlOff).toContain("Step 1 of 3");
    expect(htmlOff).toContain("Find the device");
    expect(htmlOff).toContain("Confirm and sign in");
    expect(htmlOff).toContain("Where it is plugged in");
    expect(htmlOff).not.toContain("Join a mesh");

    const htmlOn = renderToStaticMarkup(
      createElement(AddApWizard, {
        initialMeshGroups: sampleList,
        onClose: noop,
        onAdded: noop,
        onAdvanced: noop,
      }),
    );
    expect(htmlOn).toContain("Step 1 of 4");
    expect(htmlOn).toContain("Join a mesh");

    const stepHtmlOff = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        initialList: null,
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(stepHtmlOff).toBe("");
  });

  it("2. hides the mesh card completely when there is no other AP, and routers skip it", () => {
    const noOtherApList: MeshGroupList = {
      groups: [],
      can_start_new: false,
      default_name: "Home Wi-Fi",
    };
    expect(isMeshStepVisible(noOtherApList)).toBe(false);

    const hiddenHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        initialList: noOtherApList,
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(hiddenHtml).toBe("");

    const routerWizardHtml = renderToStaticMarkup(
      createElement(AddApWizard, {
        defaultRole: "router",
        initialMeshGroups: sampleList,
        onClose: noop,
        onAdded: noop,
        onAdvanced: noop,
      }),
    );
    expect(routerWizardHtml).toContain("Step 1 of 2");
    expect(routerWizardHtml).not.toContain("Join a mesh");
  });

  it("3. join wired builds wired plan, hides raw terms behind Details, shows More choices in Expert, and renders Done", () => {
    const req = buildMeshPlanRequest({
      deviceId: newAp.id,
      selection: "stored:1",
      backhaul: "wired",
      partnerId: "",
      groupName: "",
      defaultName: "Home Wi-Fi",
    });
    expect(req).toEqual({
      device_id: "d-new",
      mode: "join",
      group_id: "stored:1",
      backhaul: "wired",
    });

    const wiredPlan: MeshGroupPlan = {
      device_id: newAp.id,
      mode: "join",
      group_id: "stored:1",
      group_name: "Home Wi-Fi",
      backhaul: "wired",
      steps: stepsForBackhaul("wired"),
      blockers: [],
      warnings: [],
      ready: true,
    };

    const simpleHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        simple: true,
        initialList: sampleList,
        initialPhase: "plan",
        initialSelection: "stored:1",
        initialBackhaul: "wired",
        initialPlan: wiredPlan,
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(simpleHtml).toContain("Review the mesh plan");
    expect(simpleHtml).toContain("Set up this access point");
    expect(simpleHtml).toContain("Turn on fast roaming");
    expect(simpleHtml).not.toContain("More choices");

    const beforeDetails = simpleHtml.split("<details")[0];
    expect(beforeDetails).not.toMatch(/\b(802\.11s|802\.11r|SAE|channel)\b/i);
    expect(simpleHtml).toContain("Details");
    expect(simpleHtml).not.toContain('disabled=""');

    const expertHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        simple: false,
        initialList: sampleList,
        initialPhase: "plan",
        initialSelection: "stored:1",
        initialBackhaul: "wired",
        initialPlan: wiredPlan,
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(expertHtml).toContain("More choices");
    expect(expertHtml).toContain("POST /api/devices/{id}/setup-plan");
    expect(expertHtml).toContain("POST /api/wifi/roaming-profile/preview");

    const commitRes: MeshGroupCommitResponse = {
      group_id: 1,
      group_name: "Home Wi-Fi",
      members: [
        {
          device_id: newAp.id,
          device_name: newAp.name,
          backhaul: "wired",
          status: "pending",
          link_health: {},
        },
      ],
      steps: wiredPlan.steps,
      pending: true,
    };
    const doneHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        initialList: sampleList,
        initialPhase: "done",
        initialBackhaul: "wired",
        initialCommit: commitRes,
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(doneHtml).toContain("Saved. Next: Set up this access point");
    expect(doneHtml).toContain("Start: Set up this access point");
  });

  it("4. join wifi shows cable-first default, speed warning, and Cable now, Wi-Fi later when cable is present", () => {
    const wifiNoCableHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        cablePresent: false,
        initialList: sampleList,
        initialPhase: "backhaul",
        initialSelection: "stored:1",
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(wifiNoCableHtml).toContain("How is it connected?");
    expect(wifiNoCableHtml).toContain("By cable (best)");
    expect(wifiNoCableHtml).toContain('checked="" value="wired"');
    expect(wifiNoCableHtml).toContain("By Wi-Fi");
    expect(wifiNoCableHtml).toContain("Use a cable if you can. Wi-Fi uses half the speed per hop.");

    const wifiCableHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        cablePresent: true,
        initialList: sampleList,
        initialPhase: "backhaul",
        initialSelection: "stored:1",
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(wifiCableHtml).toContain("Cable now, Wi-Fi later");
    expect(wifiCableHtml).toContain("The unplug step comes after the link is tested.");

    // Also verifies raw terms in wifi warnings stay inside Details while plain warnings show on the card
    const split = splitPlanWarnings([
      "This adds a second Wi-Fi hop; speed behind this access point is halved again. Use a cable if you can.",
      "A Wi-Fi mesh uses one shared 5 GHz channel; the current channel spread will be undone.",
    ]);
    expect(split.visible).toHaveLength(2);
    expect(split.visible.join(" ")).not.toMatch(/\bchannel\b/i);
    expect(split.technical).toHaveLength(1);
    expect(split.technical[0]).toContain("channel");
    expect(plainStepSentence(stepsForBackhaul("wifi")[2])).not.toMatch(
      /\b(802\.11s|sae|channel)\b/i,
    );
  });

  it("5. new group card lists existing APs (excluding new device) with room names and default group name", () => {
    const rooms = roomNamesFromFloorPlan(sampleFloorPlan);
    const partners = availablePartnerAPs(
      [routerDev, existingAp1, existingAp2, newAp],
      newAp.id,
      rooms,
    );
    expect(partners).toEqual([
      { id: "d2", name: "Living room AP", address: "192.168.1.2", roomName: "Living room" },
      { id: "d3", name: "Upstairs AP", address: "192.168.1.3", roomName: "Bedroom" },
    ]);

    const partnerHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        initialList: sampleList,
        initialPhase: "partner",
        initialSelection: "new",
        initialDevices: [routerDev, existingAp1, existingAp2, newAp],
        initialRoomNames: rooms,
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(partnerHtml).toContain("Pick the first device");
    expect(partnerHtml).toContain("Living room AP");
    expect(partnerHtml).toContain("Room: Living room");
    expect(partnerHtml).toContain("Upstairs AP");
    expect(partnerHtml).toContain("Room: Bedroom");
    expect(partnerHtml).not.toContain("Main router");
    expect(partnerHtml).not.toContain("Hallway AP");
    expect(partnerHtml).toContain('value="Home Wi-Fi"');
  });

  it("5b. partner list follows server node_ids, so a router with radios is offered", () => {
    const partners = availablePartnerAPs([routerDev, existingAp1, newAp], newAp.id, {}, [
      routerDev.id,
      existingAp1.id,
      newAp.id,
    ]);
    expect(partners.map((p) => p.id)).toEqual([routerDev.id, existingAp1.id]);
    expect(availablePartnerAPs([routerDev, newAp], newAp.id, {}, [newAp.id])).toEqual([]);
  });

  it("6. displays wpad mismatch blocker with automatic-update guidance and refuses commit when ready is false", () => {
    const blockedPlan: MeshGroupPlan = {
      device_id: newAp.id,
      mode: "join",
      group_id: "stored:1",
      group_name: "Home Wi-Fi",
      backhaul: "wifi",
      steps: stepsForBackhaul("wifi"),
      blockers: [
        "Every member needs the same full wpad-mesh package before a Wi-Fi link can be set up.",
      ],
      warnings: [
        "This adds a second Wi-Fi hop; speed behind this access point is halved again. Use a cable if you can.",
        "A Wi-Fi mesh uses one shared 5 GHz channel; the current channel spread will be undone.",
      ],
      ready: false,
    };
    expect(hasWpadBlocker(blockedPlan.blockers)).toBe(true);

    const blockedHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        simple: true,
        initialList: sampleList,
        initialPhase: "plan",
        initialSelection: "stored:1",
        initialBackhaul: "wifi",
        initialPlan: blockedPlan,
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(blockedHtml).toContain("Cannot save yet");
    expect(blockedHtml).toContain("wpad-mesh");
    expect(blockedHtml).toContain("updates the Wi-Fi software on the access point that differs");
    expect(blockedHtml).toContain('disabled=""');

    const beforeDetails = blockedHtml.split("<details")[0];
    expect(beforeDetails).not.toMatch(/\b(802\.11s|802\.11r|SAE|channel)\b/i);
  });

  it("7. resumes directly at the Done / hand-off card when server lists device_id as pending", () => {
    const pendingList: MeshGroupList = {
      groups: [
        {
          id: "stored:7",
          name: "Downstairs Studio And Guest Wing Mesh AP",
          derived: false,
          link_health: { state: "ok" },
          members: [
            {
              device_id: "d2",
              device_name: "Living room AP",
              backhaul: "wired",
              status: "ready",
              link_health: { state: "ok" },
            },
            {
              device_id: newAp.id,
              device_name: newAp.name,
              backhaul: "wifi",
              parent_device_id: "d2",
              status: "pending",
              link_health: {},
            },
          ],
        },
      ],
      can_start_new: true,
      default_name: "Home Wi-Fi",
    };

    expect(findPendingMeshMember(pendingList, newAp.id)?.group.id).toBe("stored:7");
    const resumed = resumeCommitFromPending(pendingList, newAp.id);
    expect(resumed?.group_id).toBe(7);
    expect(resumed?.steps.map((s) => s.step)).toEqual([
      "ap_setup",
      "roaming_profile",
      "link_by_wifi",
    ]);

    const resumeHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        initialList: pendingList,
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(resumeHtml).toContain("Saved. Next: Set up this access point");
    expect(resumeHtml).toContain("Downstairs Studio And Guest Wing Mesh AP");
    expect(resumeHtml).toContain("Link by Wi-Fi");

    // Also renders LinkByWifiCard handoff inside the wizard without rebuilding it
    const handoffHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        initialList: pendingList,
        initialPhase: "handoff",
        initialCommit: resumed,
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(handoffHtml).toContain("Back to mesh summary");
    expect(handoffHtml).toContain("Set up this access point");

    // Stress list with 8 long 40-char group names formats cleanly
    const stressGroup = pendingList.groups[0];
    expect(formatGroupSummary(stressGroup)).toBe("2 access points · Mixed");
    const joinStressHtml = renderToStaticMarkup(
      createElement(AddWizardMeshStep, {
        device: newAp,
        initialList: {
          groups: Array.from({ length: 8 }, (_, i) => ({
            ...stressGroup,
            id: `stored:${i + 1}`,
            name: `Group ${i + 1} Extended Long Mesh Name 40 Chars`,
          })),
          can_start_new: true,
          default_name: "Home Wi-Fi",
        },
        initialPhase: "join",
        onSkip: noop,
        onComplete: noop,
      }),
    );
    expect(joinStressHtml).toContain("Join Group 8 Extended Long Mesh Name 40 Chars");
    expect(joinStressHtml).toContain("Start a new mesh");
  });

  it("join card explains mesh is Wi-Fi and says a cabled AP needs none", () => {
    const base = {
      device: newAp,
      initialList: sampleList,
      initialPhase: "join" as const,
      onSkip: noop,
      onComplete: noop,
    };
    const cabled = renderToStaticMarkup(
      createElement(AddWizardMeshStep, { ...base, cablePresent: true }),
    );
    expect(cabled).toContain("over Wi-Fi");
    expect(cabled).toContain("This access point is cabled, so it does not need a mesh");
    const uncabled = renderToStaticMarkup(
      createElement(AddWizardMeshStep, { ...base, cablePresent: false }),
    );
    expect(uncabled).not.toContain("is cabled, so it does not need");
  });
});
