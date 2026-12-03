import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { FloorRoom, WifiClient } from "../../types";
import RoomPresence from "../RoomPresence";
import DeviceRow from "./DeviceRow";
import PlacementDetail from "./PlacementDetail";

const baseClient: WifiClient = {
  id: "c1",
  label: "Work laptop",
  name: "Work laptop",
  mac_hint: "…:01:ab",
  mac: "a4:83:e7:12:01:ab",
  hidden: false,
  device_id: "d5",
  interface: "phy0-ap0",
  signal_dbm: -58,
  connected: true,
  connected_since: "2026-12-03T10:00:00Z",
  last_seen: "2026-12-03T10:00:00Z",
  estimated_device_id: "d5",
  placement_confidence: "associated-only",
  signals: [{ device_name: "Basement workshop access point", smoothed_dbm: -58, connected: true }],
};

describe("PlacementDetail and floor-plan row titles", () => {
  it("wraps placement summary text inside a span and adds title on truncated AP spans", () => {
    const html = renderToStaticMarkup(createElement(PlacementDetail, { c: baseClient }));
    expect(html).toContain(
      "<summary><span>Only Basement workshop access point hears this device right now. Other access points must report it for better placement.</span></summary>",
    );
    expect(html).toContain(
      '<span title="Basement workshop access point">Basement workshop access point</span>',
    );
  });

  it("sets a title on the truncated DeviceRow subtitle line", () => {
    const rooms: FloorRoom[] = [{ id: "r1", name: "Living room", x: 0, y: 0, w: 4, h: 4 }];
    const html = renderToStaticMarkup(
      createElement(DeviceRow, {
        c: { ...baseClient, room_id: "r1" },
        rooms,
        canEdit: false,
        apName: "Basement workshop access point",
        namedRoom: undefined,
        patchClient: async () => {},
      }),
    );
    expect(html).toContain(
      '<small title="Basement workshop access point · Living room · a4:83:e7:12:01:ab">Basement workshop access point · Living room · a4:83:e7:12:01:ab</small>',
    );
  });

  it("renders RoomPresence title and subtitle in separate rows inside ui-card-title", () => {
    const html = renderToStaticMarkup(createElement(RoomPresence));
    expect(html).toContain(
      '<div class="ui-card-title"><h2>Time in rooms</h2><p>How long each tracked device stayed in each room over the selected period, from its room calibration and the access points that heard it. Read-only.</p></div>',
    );
  });
});
