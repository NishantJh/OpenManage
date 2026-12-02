import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { FloorPlan as Plan } from "../../types";

export type SaveStatus = "idle" | "saving" | "saved" | "error";
const DELAY = 800,
  KEEP = 50;

// The plan being edited: every change is saved by itself 800 ms after the last one, and Undo/Redo
// step through the last 50 changes (also across saves). `ver` counts edits so a save that finishes
// after a newer edit never overwrites it.
export function usePlan(canEdit: boolean, onSaved: () => void) {
  const [plan, setPlanState] = useState<Plan>({ rooms: [], placements: [] }),
    [dirty, setDirty] = useState(false),
    [status, setStatus] = useState<SaveStatus>("idle"),
    [error, setError] = useState("");
  const [depth, setDepth] = useState({ past: 0, future: 0 });
  const savedCb = useRef(onSaved),
    cur = useRef(plan),
    ver = useRef(0),
    past = useRef<Plan[]>([]),
    future = useRef<Plan[]>([]),
    timer = useRef<number>(0),
    inflight = useRef<Promise<boolean> | null>(null),
    stored = useRef(0),
    batch = useRef<"off" | "open" | "pushed">("off");
  savedCb.current = onSaved;
  const show = () => setDepth({ past: past.current.length, future: future.current.length });
  const put = (next: Plan, edited = true) => {
    cur.current = next;
    setPlanState(next);
    if (edited) {
      ver.current++;
      setDirty(true);
    }
  };
  // One drag is one undo step: between begin() and end() only the first change records the old plan.
  const change = (next: Plan) => {
    if (batch.current !== "pushed") {
      past.current = [...past.current.slice(-(KEEP - 1)), cur.current];
      future.current = [];
      if (batch.current === "open") batch.current = "pushed";
    }
    put(next);
    show();
  };
  const begin = () => {
      batch.current = "open";
    },
    end = () => {
      batch.current = "off";
    };
  const undo = () => {
    const p = past.current.pop();
    if (!p) return;
    future.current.push(cur.current);
    put(p);
    show();
  };
  const redo = () => {
    const f = future.current.pop();
    if (!f) return;
    past.current.push(cur.current);
    put(f);
    show();
  };
  // Load or server-merge: not an undo step.
  const set = (next: Plan | ((p: Plan) => Plan), edited = false) =>
    put(typeof next === "function" ? next(cur.current) : next, edited);

  const save = useCallback((): Promise<boolean> => {
    window.clearTimeout(timer.current);
    if (inflight.current) return inflight.current.then(() => save());
    if (stored.current === ver.current) return Promise.resolve(true);
    const p = cur.current,
      v = ver.current;
    setStatus("saving");
    setError("");
    const run = (async () => {
      try {
        const saved = await apiJSON<Plan>(
          "/api/floor-plan",
          "PUT",
          {
            ...(p.floors ? { floors: p.floors } : {}),
            rooms: p.rooms,
            placements: p.placements,
            ...(p.doors?.length ? { doors: p.doors } : {}),
            ...(p.walls?.length ? { walls: p.walls } : {}),
            ...(p.loss_overrides && Object.keys(p.loss_overrides).length
              ? { loss_overrides: p.loss_overrides }
              : {}),
            ...(p.default_wall && p.default_wall !== "drywall"
              ? { default_wall: p.default_wall }
              : {}),
            image: p.image
              ? { x: p.image.x, y: p.image.y, width_m: p.image.width_m, crop: p.image.crop }
              : undefined,
          },
          "Could not save the floor plan",
        );
        stored.current = v;
        if (v === ver.current) {
          cur.current = saved;
          setPlanState(saved);
          setDirty(false);
        }
        setStatus("saved");
        savedCb.current();
        return true;
      } catch (e) {
        setError(e instanceof Error ? e.message : "Could not save the floor plan");
        setStatus("error");
        return false;
      } finally {
        inflight.current = null;
      }
    })();
    inflight.current = run;
    return run;
  }, []);
  useEffect(() => {
    if (!dirty || !canEdit || status === "error") return;
    timer.current = window.setTimeout(() => void save(), DELAY);
    return () => window.clearTimeout(timer.current);
  }, [dirty, plan, canEdit, status, save]);
  // Waits for a pending save and stores anything newer; true when everything is stored.
  const flush = async () => {
    if (inflight.current) await inflight.current;
    return save();
  };
  useEffect(() => {
    if (!dirty && status !== "saving" && status !== "error") return;
    const on = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", on);
    return () => window.removeEventListener("beforeunload", on);
  }, [dirty, status]);
  return {
    plan,
    status,
    error,
    dirty,
    change,
    begin,
    end,
    set,
    undo,
    redo,
    canUndo: depth.past > 0,
    canRedo: depth.future > 0,
    retry: () => {
      setStatus("idle");
      return save();
    },
    flush,
    save,
  };
}
