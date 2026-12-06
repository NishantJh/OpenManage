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

// Dialog behaviour for the `.modal` markup: Escape closes, focus moves into the dialog on open
// and returns to the trigger on close, and Tab is trapped inside. Attach the returned ref to the
// modal element (give it role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}).
export function useDialog<T extends HTMLElement = HTMLDivElement>(onClose: () => void) {
  const ref = useRef<T>(null);
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  });
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const previous = document.activeElement as HTMLElement | null;
    const focusable = () =>
      Array.from(
        el.querySelectorAll<HTMLElement>(
          'a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])',
        ),
      ).filter((node) => node.offsetParent !== null || node === document.activeElement);
    const first = focusable()[0];
    (first ?? el).focus();
    function onKey(e: KeyboardEvent) {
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
      const fallback = document.querySelector<HTMLElement>("#main-content, .global-search-btn");
      focusAfterClose(previous, fallback)?.focus();
    };
  }, []);
  return ref;
}
