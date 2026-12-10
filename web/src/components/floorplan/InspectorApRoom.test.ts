// @vitest-environment jsdom
import { createElement } from "react";
import type { ComponentProps } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render } from "@testing-library/react";
import Inspector from "./Inspector";
import type { FloorPlan, FloorPlacement, FloorRoom } from "../../types";

afterEach(cleanup);

describe("Inspector AP room assignment (#1138)", () => {
  it("shows current room assignment and invokes onSetApRoom when reassigned", () => {
    const rooms: FloorRoom[] = [
      { id: "r1", name: "Living room", x: 0, y: 0, w: 5, h: 4 },
      { id: "r2", name: "Study", x: 5, y: 0, w: 4, h: 4 },
    ];
    const ap: FloorPlacement = {
      device_id: "ap-1",
      x: 5,
      y: 2,
      room_id: "r1",
    };
    const plan: FloorPlan = {
      rooms,
      placements: [ap],
      doors: [],
      walls: [],
    };
    const onSetApRoom = vi.fn();
    const props: ComponentProps<typeof Inspector> = {
      card: { current: null },
      plan,
      floorRooms: rooms,
      firstFloor: "ground",
      sel: { kind: "ap", id: "ap-1" },
      tool: "select",
      unit: "m",
      nameOf: () => "Main AP",
      patchRoom: vi.fn(),
      onSetWall: vi.fn(),
      deleteRoom: vi.fn(),
      patchDoor: vi.fn(),
      deleteDoor: vi.fn(),
      patchWall: vi.fn(),
      deleteWall: vi.fn(),
      removeAp: vi.fn(),
      onSetApRoom,
      onTemplate: vi.fn(),
      pic: {
        has: false,
        calibrating: false,
        uploading: false,
        err: "",
        opacity: 0.5,
        onOpacity: vi.fn(),
        onCalibrate: vi.fn(),
        onUpload: vi.fn(),
        onRemove: vi.fn(),
      } as unknown as ComponentProps<typeof Inspector>["pic"],
    };

    const { getByLabelText, container } = render(createElement(Inspector, props));

    expect(container.textContent).toContain("Placed inside Living room");
    const select = getByLabelText("Room containing this access point") as HTMLSelectElement;
    expect(select.value).toBe("r1");

    fireEvent.change(select, { target: { value: "r2" } });
    expect(onSetApRoom).toHaveBeenCalledWith("ap-1", "r2");
  });
});
