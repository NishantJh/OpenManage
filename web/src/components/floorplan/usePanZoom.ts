import { useEffect, useRef, useState } from "react";
import type { PointerEvent, RefObject } from "react";
import { DUR, animateCamera, easeInOut } from "./motion";

export const MAX_ZOOM = 8;
const TAP = 3; // pixels a pointer must move before it counts as a pan
type S = { k: number; cx: number; cy: number }; // zoom (1 = whole plan) and view centre as fractions of the plan
export type Bounds = { x: number; y: number; w: number; h: number };

// Pan and zoom of the plan, kept as the SVG viewBox. (x0,y0,W,H) is the whole plan. Zoom is by wheel, pinch or buttons;
// pan is by dragging empty space. `blocked` lets the caller keep its own drags (rooms, handles) for itself.
// `flyTo` animates the camera to a room; any user pan or zoom cancels it.
export function usePanZoom(
  svg: RefObject<SVGSVGElement | null>,
  x0: number,
  y0: number,
  W: number,
  H: number,
  blocked: (t: EventTarget | null) => boolean,
) {
  const [s, setS] = useState<S>({ k: 1, cx: 0.5, cy: 0.5 });
  const sRef = useRef(s),
    ptrs = useRef(new Map<number, { x: number; y: number }>()),
    pinch = useRef(0),
    start = useRef({ x: 0, y: 0 }),
    moved = useRef(false);
  const stopFly = useRef<null | (() => void)>(null);
  sRef.current = s;
  const clampC = (v: number, half: number) => Math.min(Math.max(v, half), 1 - half);
  const vw = W / s.k,
    vh = H / s.k;
  const vx = x0 + Math.min(Math.max(s.cx * W - vw / 2, 0), W - vw),
    vy = y0 + Math.min(Math.max(s.cy * H - vh / 2, 0), H - vh);
  const stop = () => {
    stopFly.current?.();
    stopFly.current = null;
  };
  useEffect(
    () => () => {
      stopFly.current?.();
      stopFly.current = null;
    },
    [],
  );
  // Zoom by `f` around the view point (fx,fy) (fractions of the view), then shift the view by (dx,dy) view fractions.
  const apply = (f: number, fx: number, fy: number, dx = 0, dy = 0) => {
    stop();
    setS((p) => {
      const k = Math.min(MAX_ZOOM, Math.max(1, p.k * f)),
        w0 = W / p.k,
        h0 = H / p.k;
      const ox = Math.min(Math.max(p.cx * W - w0 / 2, 0), W - w0),
        oy = Math.min(Math.max(p.cy * H - h0 / 2, 0), H - h0);
      const w1 = W / k,
        h1 = H / k,
        ax = ox + fx * w0,
        ay = oy + fy * h0;
      const nx = Math.min(Math.max(ax - fx * w1 - dx * w0, 0), W - w1),
        ny = Math.min(Math.max(ay - fy * h1 - dy * h0, 0), H - h1);
      return { k, cx: (nx + w1 / 2) / W, cy: (ny + h1 / 2) / H };
    });
  };
  // Camera home and room zoom share one animated path, so a new action starts from where the camera is.
  const flyToState = (to: S) => {
    stop();
    const from = sRef.current,
      ms = DUR.camera;
    let finished = false;
    const cancel = animateCamera(ms, easeInOut, (p) => {
      setS({
        k: from.k + (to.k - from.k) * p,
        cx: from.cx + (to.cx - from.cx) * p,
        cy: from.cy + (to.cy - from.cy) * p,
      });
      if (p === 1) {
        finished = true;
        stopFly.current = null;
      }
    });
    stopFly.current = finished ? null : cancel;
  };
  const home = () => flyToState({ k: 1, cx: 0.5, cy: 0.5 });
  const flyTo = (b: Bounds) => {
    const pad = 1.3,
      w0 = Math.min(W, Math.max(b.w * pad, (b.h * pad * W) / H));
    if (w0 >= W) {
      home();
      return;
    }
    const k = Math.min(MAX_ZOOM, W / w0),
      w = W / k,
      h = H / k,
      halfW = w / 2 / W,
      halfH = h / 2 / H;
    flyToState({
      k,
      cx: clampC((b.x + b.w / 2) / W, halfW),
      cy: clampC((b.y + b.h / 2) / H, halfH),
    });
  };
  const fit = home;
  useEffect(() => {
    const el = svg.current;
    if (!el) return;
    const wheel = (e: WheelEvent) => {
      const f = Math.exp(-e.deltaY * (e.deltaMode === 1 ? 16 : 1) * 0.0015);
      if (sRef.current.k === 1 && f < 1) return; // zoomed all the way out: let the page scroll
      e.preventDefault();
      const r = el.getBoundingClientRect();
      apply(f, (e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height);
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  });
  const down = (e: PointerEvent<SVGSVGElement>) => {
    if (e.button !== 1 && blocked(e.target)) return; // the middle button pans even over a room
    stop();
    ptrs.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    start.current = { x: e.clientX, y: e.clientY };
    moved.current = false;
    pinch.current = 0;
  };
  // Returns true when the move was a pan or pinch, so the caller skips its own drag handling.
  const move = (e: PointerEvent<SVGSVGElement>) => {
    const p = ptrs.current.get(e.pointerId);
    if (!p) return false;
    const r = e.currentTarget.getBoundingClientRect(),
      n = { x: e.clientX, y: e.clientY };
    ptrs.current.set(e.pointerId, n);
    if (ptrs.current.size >= 2) {
      const [a, b] = [...ptrs.current.values()],
        d = Math.hypot(a.x - b.x, a.y - b.y),
        mx = (a.x + b.x) / 2,
        my = (a.y + b.y) / 2;
      if (pinch.current > 0 && d > 0)
        apply(
          d / pinch.current,
          (mx - r.left) / r.width,
          (my - r.top) / r.height,
          (n.x - p.x) / 2 / r.width,
          (n.y - p.y) / 2 / r.height,
        );
      pinch.current = d;
      moved.current = true;
      return true;
    }
    if (sRef.current.k === 1) return false;
    if (!moved.current) {
      if (Math.hypot(n.x - start.current.x, n.y - start.current.y) < TAP) return false;
      moved.current = true;
      e.currentTarget.setPointerCapture(e.pointerId);
    }
    apply(1, 0.5, 0.5, (n.x - p.x) / r.width, (n.y - p.y) / r.height);
    return true;
  };
  const up = (e: PointerEvent<SVGSVGElement>) => {
    ptrs.current.delete(e.pointerId);
    pinch.current = 0;
    moved.current = false;
  };
  return {
    k: s.k,
    vx,
    vy,
    vw,
    vh,
    fit,
    flyTo,
    home,
    zoomIn: () => apply(1.5, 0.5, 0.5),
    zoomOut: () => apply(1 / 1.5, 0.5, 0.5),
    down,
    move,
    up,
  };
}
export type PanZoom = ReturnType<typeof usePanZoom>;
