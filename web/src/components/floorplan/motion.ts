// Shared map motion. JS owns the camera (600 ms); CSS fades and slides use the matching tokens in
// theme.css. The easing curves are the same family, not sampled from the CSS string.
export const DUR = { micro: 150, std: 300, camera: 600 };

export const easeOut = (t: number) => 1 - Math.pow(1 - t, 3);
export const easeInOut = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);

export function prefersReducedMotion() {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

// Calls onFrame with an eased value from `from` to `to`; returns a cancel function.
export function animateValue(
  from: number,
  to: number,
  ms: number,
  ease: (t: number) => number,
  onFrame: (v: number) => void,
) {
  if (ms <= 0 || from === to || prefersReducedMotion()) {
    onFrame(to);
    return () => {};
  }
  let raf = 0,
    start = 0;
  const tick = (now: number) => {
    start ||= now;
    const p = Math.min(1, (now - start) / ms);
    onFrame(p === 1 ? to : from + (to - from) * ease(p));
    if (p < 1) raf = requestAnimationFrame(tick);
  };
  raf = requestAnimationFrame(tick);
  return () => cancelAnimationFrame(raf);
}

// One rAF loop for the camera, which has to move four viewBox numbers together.
export function animateCamera(
  ms: number,
  ease: (t: number) => number,
  onFrame: (p: number) => void,
) {
  if (ms <= 0 || prefersReducedMotion()) {
    onFrame(1);
    return () => {};
  }
  let raf = 0,
    start = 0;
  const tick = (now: number) => {
    start ||= now;
    const p = Math.min(1, (now - start) / ms);
    onFrame(ease(p));
    if (p < 1) raf = requestAnimationFrame(tick);
  };
  raf = requestAnimationFrame(tick);
  return () => cancelAnimationFrame(raf);
}
