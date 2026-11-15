import type { FloorRoom } from "../../types";
import { MAX_SIZE, MIN_SIZE, roomKey } from "./geometry";

// Starting layouts for the setup wizard. Sizes are width x height in metres.
export type Template = { id: string; label: string; rooms: [string, number, number][] };
const B2: Template["rooms"] = [
  ["Living room", 5, 4],
  ["Kitchen", 3, 3],
  ["Bedroom 1", 4, 3.5],
  ["Bedroom 2", 3.5, 3],
  ["Bathroom", 2.5, 2],
];
export const TEMPLATES: Template[] = [
  {
    id: "studio",
    label: "Studio",
    rooms: [
      ["Living area", 6, 5],
      ["Kitchen", 3, 3],
      ["Bathroom", 2.5, 2],
    ],
  },
  {
    id: "b1",
    label: "1 bedroom",
    rooms: [
      ["Living room", 5, 4],
      ["Kitchen", 3, 3],
      ["Bedroom", 4, 3.5],
      ["Bathroom", 2.5, 2],
    ],
  },
  { id: "b2", label: "2 bedrooms", rooms: B2 },
  { id: "b3", label: "3 bedrooms", rooms: [...B2, ["Bedroom 3", 3.5, 3], ["Bathroom 2", 2.5, 2]] },
  {
    id: "office",
    label: "Office floor",
    rooms: [
      ["Open office", 10, 6],
      ["Meeting room", 4, 3],
      ["Kitchen", 3, 3],
    ],
  },
];
export const templateArea = (t: Template) => t.rooms.reduce((a, [, w, h]) => a + w * h, 0);

// Rooms laid out in rows from left to right with no gaps and no overlaps, every size multiplied by `k`.
export function layoutRooms(t: Template, k = 1): FloorRoom[] {
  const maxW = 10 * k,
    out: FloorRoom[] = [];
  let x = 0,
    y = 0,
    rowH = 0;
  t.rooms.forEach(([name, w0, h0], i) => {
    const w = Math.min(MAX_SIZE, Math.max(MIN_SIZE, w0 * k)),
      h = Math.min(MAX_SIZE, Math.max(MIN_SIZE, h0 * k));
    if (x > 0 && x + w > maxW) {
      x = 0;
      y += rowH;
      rowH = 0;
    }
    out.push({ id: "r" + (i + 1), name, x, y, w, h });
    x += w;
    rowH = Math.max(rowH, h);
  });
  return out;
}

// A device named after a room ("Living room AP") belongs in it; the longest matching room name wins.
export function suggestRoom(deviceName: string, rooms: FloorRoom[]): FloorRoom | undefined {
  const n = roomKey(deviceName);
  return rooms
    .filter((r) => roomKey(r.name).length >= 3 && n.includes(roomKey(r.name)))
    .sort((a, b) => roomKey(b.name).length - roomKey(a.name).length)[0];
}
