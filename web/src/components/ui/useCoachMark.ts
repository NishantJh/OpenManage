import { useCallback, useEffect, useState } from "react";

export const coachKey = (page: string) => "om_coach_" + page;

// A coach mark is shown once per browser and page, never in Expert mode, and never over an empty
// state or the welcome flow. The pure helper keeps that rule testable.
export function shouldShowCoach({
  stored,
  enabled,
}: {
  stored: string | null;
  enabled: boolean;
}): boolean {
  return enabled && !stored;
}

// True when two rectangles share pixels. The coach mark hides rather than cover a control
// the user is typing in (A6; the card is fixed above the phone bottom bar).
export function rectsOverlap(
  a: { left: number; right: number; top: number; bottom: number },
  b: { left: number; right: number; top: number; bottom: number },
): boolean {
  return a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
}

export function useCoachMark(page: string, enabled: boolean) {
  const [show, setShow] = useState(false);
  useEffect(() => {
    if (!enabled) {
      setShow(false);
      return;
    }
    let stored: string | null = null;
    try {
      stored = localStorage.getItem(coachKey(page));
    } catch {
      setShow(false);
      return;
    }
    setShow(shouldShowCoach({ stored, enabled }));
  }, [page, enabled]);
  const dismiss = useCallback(() => {
    try {
      localStorage.setItem(coachKey(page), "1");
    } catch {
      /* closed for this visit only */
    }
    setShow(false);
  }, [page]);
  useEffect(() => {
    if (!show) return;
    const on = (e: KeyboardEvent) => {
      if (e.key === "Escape") dismiss();
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  }, [show, dismiss]);
  return { show, dismiss };
}
