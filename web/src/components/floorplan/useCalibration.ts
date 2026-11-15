import { useCallback, useEffect, useState } from "react";
import { apiFetch } from "../../api";
import type { CalibrationRoom, FloorRoom } from "../../types";

// R6 room calibration state: how many samples each room has. Calibrating changes nothing on any router.
export function useCalibration(rooms: FloorRoom[], canEdit: boolean) {
  const [list, setList] = useState<CalibrationRoom[]>([]);
  // `loaded` lets callers wait for the first answer before deciding which room needs calibrating;
  // an empty list otherwise looks like "every room is uncalibrated".
  const [loaded, setLoaded] = useState(false);
  const load = useCallback(async () => {
    try {
      const r = await apiFetch("/api/wifi/calibration");
      if (r.ok) setList((await r.json()) as CalibrationRoom[]);
    } catch {
      /* shown as not calibrated */
    } finally {
      setLoaded(true);
    }
  }, []);
  useEffect(() => {
    if (canEdit) void load();
  }, [rooms.length, canEdit, load]);
  const byId = new Map(list.map((c) => [c.room_id, c])),
    done = rooms.filter((r) => byId.get(r.id)?.ready);
  const reset = async (id: string) => {
    const r = await apiFetch("/api/wifi/calibration?room_id=" + encodeURIComponent(id), "DELETE");
    if (!r.ok) throw Error("Could not reset the room.");
    await load();
  };
  return {
    byId,
    loaded,
    load,
    reset,
    readyIds: new Set(done.map((r) => r.id)),
    readyCount: done.length,
    next: rooms.find((r) => !byId.get(r.id)?.ready),
  };
}
export type Calibration = ReturnType<typeof useCalibration>;
