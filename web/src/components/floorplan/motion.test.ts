import { afterEach, describe, expect, it, vi } from "vitest";
import { animateValue, DUR, easeInOut, easeOut, prefersReducedMotion } from "./motion";

// The test environment is plain node (see web/vitest.config.ts): no window, no rAF. The browser
// pieces are stubbed and everything is restored after each test.
const stubWindow = (reduced: boolean) => {
  vi.stubGlobal("window", {
    matchMedia: vi.fn(() => ({ matches: reduced })),
  });
};

// requestAnimationFrame as a controllable queue: drive(now) runs the oldest pending frame.
function stubRaf() {
  const frames: { id: number; cb: FrameRequestCallback }[] = [];
  let next = 0;
  const raf = vi.fn((cb: FrameRequestCallback) => {
    const id = ++next;
    frames.push({ id, cb });
    return id;
  });
  const caf = vi.fn((id: number) => {
    const i = frames.findIndex((f) => f.id === id);
    if (i >= 0) frames.splice(i, 1);
  });
  const drive = (now: number) => {
    const f = frames.shift();
    if (f) f.cb(now);
  };
  vi.stubGlobal("requestAnimationFrame", raf);
  vi.stubGlobal("cancelAnimationFrame", caf);
  return { raf, caf, drive, head: () => (frames.length ? frames[0].id : 0) };
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("DUR", () => {
  it("keeps the three shared durations", () => {
    expect(DUR.micro).toBe(150);
    expect(DUR.std).toBe(300);
    expect(DUR.camera).toBe(600);
  });
});

describe("easings", () => {
  it("starts at 0 and ends at 1", () => {
    expect(easeOut(0)).toBe(0);
    expect(easeOut(1)).toBe(1);
    expect(easeInOut(0)).toBe(0);
    expect(easeInOut(1)).toBe(1);
  });
  it("is monotonic over 11 sample points", () => {
    for (const ease of [easeOut, easeInOut]) {
      let prev = ease(0);
      for (let i = 1; i <= 10; i++) {
        const v = ease(i / 10);
        expect(v, "easing at " + i / 10).toBeGreaterThanOrEqual(prev);
        prev = v;
      }
    }
  });
  it("easeInOut is symmetric at the midpoint", () => {
    expect(easeInOut(0.5)).toBe(0.5);
  });
});

describe("prefersReducedMotion", () => {
  it("follows window.matchMedia", () => {
    stubWindow(true);
    expect(prefersReducedMotion()).toBe(true);
    stubWindow(false);
    expect(prefersReducedMotion()).toBe(false);
  });
});

describe("animateValue", () => {
  it("with ms <= 0 it jumps to the target once", () => {
    stubWindow(false);
    const onFrame = vi.fn();
    const cancel = animateValue(0, 100, 0, easeOut, onFrame);
    expect(onFrame).toHaveBeenCalledTimes(1);
    expect(onFrame).toHaveBeenCalledWith(100);
    expect(() => cancel()).not.toThrow();
  });
  it("with from === to it jumps once", () => {
    stubWindow(false);
    const onFrame = vi.fn();
    animateValue(100, 100, 600, easeOut, onFrame);
    expect(onFrame).toHaveBeenCalledTimes(1);
    expect(onFrame).toHaveBeenCalledWith(100);
  });
  it("with reduced motion on it jumps once", () => {
    stubWindow(true);
    const onFrame = vi.fn();
    animateValue(0, 100, 600, easeOut, onFrame);
    expect(onFrame).toHaveBeenCalledTimes(1);
    expect(onFrame).toHaveBeenCalledWith(100);
  });

  it("eases over frames and ends exactly on the target", () => {
    stubWindow(false);
    const { raf, drive } = stubRaf();
    const seen: number[] = [];
    animateValue(0, 100, 600, easeOut, (v) => seen.push(v));

    // First frame starts the clock.
    expect(raf).toHaveBeenCalledTimes(1);
    drive(1000);
    expect(seen[0]).toBe(0); // easeOut(0) = 0, exactly the start value
    expect(raf).toHaveBeenCalledTimes(2);

    // A mid frame gives a value strictly between from and to.
    drive(1300);
    expect(seen[1]).toBeGreaterThan(0);
    expect(seen[1]).toBeLessThan(100);

    // The final frame gives exactly to and schedules no more frames.
    drive(1600);
    expect(seen[2]).toBe(100);
    expect(raf).toHaveBeenCalledTimes(3);
  });

  it("cancel stops further frames", () => {
    stubWindow(false);
    const { caf, drive, head } = stubRaf();
    const seen: number[] = [];
    const cancel = animateValue(0, 100, 600, easeOut, (v) => seen.push(v));
    drive(1000); // start the clock

    const pending = head();
    cancel();
    expect(caf).toHaveBeenCalledWith(pending);
    drive(1300); // the cancelled frame no longer runs
    expect(seen.length).toBe(1); // no further values
  });
});
