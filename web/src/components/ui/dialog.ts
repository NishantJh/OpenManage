import { useEffect, useRef } from "react";

// focusAfterClose picks where focus goes when a dialog closes: back to the trigger when it is
// still in the document, otherwise a stable app landmark. A trigger can be gone when a keyboard
// shortcut opened the dialog from an element that has since been removed.
export function focusAfterClose(
  previous: HTMLElement | null,
  fallback: HTMLElement | null,
): HTMLElement | null {
  if (previous?.isConnected) return previous;
  return fallback;
}

const dialogStack: HTMLElement[] = [];

// An autoFocus field takes focus before the dialog's effect runs, so by then the trigger is no
// longer the active element. Remember what focus left when it moved into a dialog.
let focusBeforeDialog: HTMLElement | null = null;
if (typeof document !== "undefined")
  document.addEventListener("focusin", (e) => {
    const from = e.relatedTarget as HTMLElement | null;
    const into = (e.target as HTMLElement | null)?.closest?.('[role="dialog"]');
    if (into && !(from && into.contains(from))) focusBeforeDialog = from;
  });

// Dialog behaviour for the `.modal` markup: Escape closes, focus moves into the dialog on open
// and returns to the trigger on close, and Tab is trapped inside. Attach the returned ref to the
// modal element (give it role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}).
// Pass enabled=false when rendering inline (e.g. embedded FlowShell) so focus is not stolen or trapped.
export function useDialog<T extends HTMLElement = HTMLDivElement>(
  onClose: () => void,
  enabled = true,
) {
  const ref = useRef<T>(null);
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  });
  useEffect(() => {
    if (!enabled) return;
    const el = ref.current;
    if (!el) return;
    dialogStack.push(el);
    const focused = document.activeElement as HTMLElement | null;
    const active = focused && el.contains(focused) ? focusBeforeDialog : focused;
    const previous =
      active && active !== document.body && active !== document.documentElement ? active : null;
    const focusable = () =>
      Array.from(
        el.querySelectorAll<HTMLElement>(
          'a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])',
        ),
      ).filter((node) => node.offsetParent !== null || node === document.activeElement);
    const first = focusable()[0];
    (first ?? el).focus();
    function onKey(e: KeyboardEvent) {
      if (dialogStack[dialogStack.length - 1] !== el) return;
      if (e.key === "Escape") {
        e.preventDefault();
        onCloseRef.current();
        return;
      }
      if (e.key !== "Tab") return;
      const items = focusable();
      if (items.length === 0) return;
      const firstEl = items[0],
        lastEl = items[items.length - 1];
      if (e.shiftKey && document.activeElement === firstEl) {
        e.preventDefault();
        lastEl.focus();
      } else if (!e.shiftKey && document.activeElement === lastEl) {
        e.preventDefault();
        firstEl.focus();
      }
    }
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      const idx = dialogStack.lastIndexOf(el);
      if (idx !== -1) dialogStack.splice(idx, 1);
      const fallback =
        document.querySelector<HTMLElement>("#main-content") ??
        document.querySelector<HTMLElement>(".global-search-btn");
      focusAfterClose(previous, fallback)?.focus();
    };
  }, [enabled]);
  return ref;
}
