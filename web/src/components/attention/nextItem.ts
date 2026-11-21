// The muted "Next: ..." line under a guided card item (docs/ui-redesign.md 4.1).
// It names the item after the current one and is absent on the last one.
export function nextItemLabel(items: { title: string }[], index: number): string | undefined {
  const next = items[index + 1];
  return next ? `Next: ${next.title}` : undefined;
}
