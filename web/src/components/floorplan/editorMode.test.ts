import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { FloorPlan } from "../../types";
import EditorToolbar from "./EditorToolbar";
import Inspector from "./Inspector";
import RoomDetail from "./RoomDetail";
import {
  canDragPlanImage,
  isPanBlocked,
  selectEditorTool,
  setImageAdjustMode,
  startImageCropMode,
} from "./editorMode";
import type { Tool } from "./useDragEdit";

const emptyPlan: FloorPlan = { rooms: [], placements: [] };

function renderInspector(tool: Tool) {
  return renderToStaticMarkup(
    createElement(Inspector, {
      card: { current: null },
      plan: emptyPlan,
      floorRooms: [],
      sel: null,
      tool,
      unit: "m",
      nameOf: () => "",
      patchRoom: () => {},
      onSetWall: () => {},
      deleteRoom: () => {},
      patchDoor: () => {},
      deleteDoor: () => {},
      patchWall: () => {},
      deleteWall: () => {},
      removeAp: () => {},
      onTemplate: () => {},
      pic: {
        imgBusy: false,
        uploadImage: async () => {},
        cropping: false,
        applyCrop: () => {},
        setDraft: () => {},
        canEdit: true,
        startCrop: () => {},
        change: () => {},
        adjust: false,
        setAdjust: () => {},
        removeImage: async () => {},
      },
    }),
  );
}

describe("floorplan editor mode transitions", () => {
  it("exits image adjust and crop modes when switching tools", () => {
    for (const next of ["draw", "door", "wall", "select"] as const) {
      expect(selectEditorTool(next)).toEqual({ tool: next, adjust: false, draft: null });
    }
  });

  it("switches back to Select and clears crop draft when entering adjust mode", () => {
    const crop = { x: 0.1, y: 0.1, w: 0.8, h: 0.8 };
    expect(setImageAdjustMode({ tool: "draw", adjust: false, draft: crop }, true)).toEqual({
      tool: "select",
      adjust: true,
      draft: null,
    });
    expect(setImageAdjustMode({ tool: "select", adjust: true, draft: null }, false)).toEqual({
      tool: "select",
      adjust: false,
      draft: null,
    });
  });

  it("switches back to Select and exits adjust mode when starting crop", () => {
    const crop = { x: 0.1, y: 0.2, w: 0.7, h: 0.6 };
    const mode = startImageCropMode(crop);
    expect(mode).toEqual({ tool: "select", adjust: false, draft: crop });
    expect(mode.draft).not.toBe(crop);
  });

  it("blocks pan while drawing, placing doors, or drawing walls even when zoomed in", () => {
    for (const tool of ["draw", "door", "wall"] as const) {
      expect(
        isPanBlocked({
          adjust: false,
          cropping: false,
          editing: true,
          tool,
          canEdit: true,
          hitEditable: false,
        }),
      ).toBe(true);
    }
    expect(
      isPanBlocked({
        adjust: false,
        cropping: false,
        editing: true,
        tool: "select",
        canEdit: true,
        hitEditable: false,
      }),
    ).toBe(false);
    expect(
      isPanBlocked({
        adjust: false,
        cropping: false,
        editing: false,
        tool: "draw",
        canEdit: false,
        hitEditable: false,
      }),
    ).toBe(false);
  });

  it("only allows dragging the plan image in Select + adjust mode outside crop", () => {
    expect(canDragPlanImage({ adjust: true, cropping: false, tool: "select" })).toBe(true);
    expect(canDragPlanImage({ adjust: true, cropping: false, tool: "draw" })).toBe(false);
    expect(canDragPlanImage({ adjust: true, cropping: true, tool: "select" })).toBe(false);
    expect(canDragPlanImage({ adjust: false, cropping: false, tool: "select" })).toBe(false);
  });
});

describe("EditorToolbar and Inspector active tool cues", () => {
  it("marks the active tool button with active class and aria-pressed", () => {
    const html = renderToStaticMarkup(
      createElement(EditorToolbar, {
        tool: "draw",
        setTool: () => {},
        canUndo: false,
        canRedo: false,
        undo: () => {},
        redo: () => {},
        unit: "m",
        setUnit: () => {},
        status: "saved",
        dirty: false,
        retry: () => {},
        done: () => {},
        unplaced: [],
        placeDevice: () => {},
        addLRoom: () => {},
        showPicture: () => {},
      }),
    );
    expect(html).toContain('class="ui-btn ui-btn-secondary active"');
    expect(html).toContain('aria-pressed="true"');
  });

  it("updates the Plan note in Inspector for each active tool", () => {
    expect(renderInspector("draw")).toContain("Drag on the map to draw a room.");
    expect(renderInspector("door")).toContain("Click a room wall to place a door.");
    expect(renderInspector("wall")).toContain("Drag on the map to draw a wall.");
    expect(renderInspector("select")).toContain(
      "Pick Draw room and drag on the map, or click a room to change it.",
    );
  });

  it("shows Drawn walls list with Delete button when sel is null and floorWalls exist", () => {
    const html = renderToStaticMarkup(
      createElement(Inspector, {
        card: { current: null },
        plan: emptyPlan,
        floorRooms: [],
        floorWalls: [{ id: "w1", x1: 0, y1: 0, x2: 3, y2: 0, material: "brick" }],
        sel: null,
        tool: "select",
        unit: "m",
        nameOf: () => "",
        patchRoom: () => {},
        onSetWall: () => {},
        deleteRoom: () => {},
        patchDoor: () => {},
        deleteDoor: () => {},
        patchWall: () => {},
        deleteWall: () => {},
        onSelectWall: () => {},
        removeAp: () => {},
        onTemplate: () => {},
        pic: {
          imgBusy: false,
          uploadImage: async () => {},
          cropping: false,
          applyCrop: () => {},
          setDraft: () => {},
          canEdit: true,
          startCrop: () => {},
          change: () => {},
          adjust: false,
          setAdjust: () => {},
          removeImage: async () => {},
        },
      }),
    );
    expect(html).toContain("Drawn walls");
    expect(html).toContain("Brick · 3 m");
    expect(html).toContain("Delete");
  });

  it("shows Router (no Wi-Fi) in Inspector and RoomDetail for wifi_absent devices", () => {
    const planWithRouter: FloorPlan = {
      rooms: [{ id: "r1", name: "Hall", x: 0, y: 0, w: 4, h: 4 }],
      placements: [{ device_id: "router-1", x: 2, y: 2 }],
    };
    const inspectorHtml = renderToStaticMarkup(
      createElement(Inspector, {
        card: { current: null },
        plan: planWithRouter,
        floorRooms: planWithRouter.rooms,
        sel: { kind: "ap", id: "router-1" },
        tool: "select",
        unit: "m",
        nameOf: () => "Main router",
        wifiAbsent: (id) => id === "router-1",
        patchRoom: () => {},
        onSetWall: () => {},
        deleteRoom: () => {},
        patchDoor: () => {},
        deleteDoor: () => {},
        patchWall: () => {},
        deleteWall: () => {},
        removeAp: () => {},
        onTemplate: () => {},
        pic: {
          imgBusy: false,
          uploadImage: async () => {},
          cropping: false,
          applyCrop: () => {},
          setDraft: () => {},
          canEdit: true,
          startCrop: () => {},
          change: () => {},
          adjust: false,
          setAdjust: () => {},
          removeImage: async () => {},
        },
      }),
    );
    expect(inspectorHtml).toContain("Router (no Wi-Fi)");
    expect(inspectorHtml).toContain("Wired router — does not broadcast Wi-Fi.");
    expect(inspectorHtml).not.toContain("<h3>Access point</h3>");

    const detailHtml = renderToStaticMarkup(
      createElement(RoomDetail, {
        room: planWithRouter.rooms[0],
        unit: "m",
        aps: [{ id: "router-1", name: "Main router", wifiAbsent: true }],
        devices: [],
        canEdit: true,
        onCalibrate: () => {},
        onEditWalls: () => {},
      }),
    );
    expect(detailHtml).toContain("Main router (no Wi-Fi)");
    expect(detailHtml).toContain("lucide-router");
    expect(detailHtml).not.toContain("lucide-wifi");
  });
});
