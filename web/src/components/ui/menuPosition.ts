export type MenuAlign = "start" | "end";
export type MenuSide = "bottom" | "top";
export type MenuRect = { left: number; right: number; top: number; bottom: number };
export type MenuSize = { width: number; height: number };
export type MenuPlacement = { align: MenuAlign; side: MenuSide; shiftX: number };

export function intersectBounds(a: MenuRect, b: MenuRect): MenuRect {
  return {
    left: Math.max(a.left, b.left),
    top: Math.max(a.top, b.top),
    right: Math.min(a.right, b.right),
    bottom: Math.min(a.bottom, b.bottom),
  };
}

// Measures trigger and panel dimensions against the clipping/viewport bounds and flips alignment
// or side when the preferred edge would clip, clamping horizontally if needed on narrow screens.
export function chooseMenuPlacement({
  trigger,
  panel,
  bounds,
  preferredAlign = "end",
  gap = 6,
}: {
  trigger: MenuRect;
  panel: MenuSize;
  bounds: MenuRect;
  preferredAlign?: MenuAlign;
  gap?: number;
}): MenuPlacement {
  const startLeft = trigger.left;
  const startRight = trigger.left + panel.width;
  const endLeft = trigger.right - panel.width;
  const endRight = trigger.right;

  const overflow = (left: number, right: number) =>
    Math.max(0, bounds.left - left) + Math.max(0, right - bounds.right);

  const startOver = overflow(startLeft, startRight);
  const endOver = overflow(endLeft, endRight);

  let align: MenuAlign = preferredAlign;
  if (preferredAlign === "start" && startOver > 0 && endOver < startOver) {
    align = "end";
  } else if (preferredAlign === "end" && endOver > 0 && startOver < endOver) {
    align = "start";
  }

  const chosenLeft = align === "start" ? startLeft : endLeft;
  const chosenRight = align === "start" ? startRight : endRight;
  let shiftX = 0;
  if (chosenLeft < bounds.left) {
    shiftX = Math.min(bounds.left - chosenLeft, Math.max(0, bounds.right - chosenRight));
  } else if (chosenRight > bounds.right) {
    shiftX = -Math.min(chosenRight - bounds.right, Math.max(0, chosenLeft - bounds.left));
  }

  const bottomFits = trigger.bottom + gap + panel.height <= bounds.bottom;
  const topFits = trigger.top - gap - panel.height >= bounds.top;
  const spaceBelow = bounds.bottom - (trigger.bottom + gap);
  const spaceAbove = trigger.top - gap - bounds.top;
  const side: MenuSide = !bottomFits && (topFits || spaceAbove > spaceBelow) ? "top" : "bottom";

  return { align, side, shiftX: Math.round(shiftX) };
}
