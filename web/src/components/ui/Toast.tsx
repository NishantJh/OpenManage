import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";

export type ToastTone = "ok" | "info" | "bad";
// An action lets a small change carry its own undo (P10), e.g. "Saved. You set this. Undo".
export type ToastAction = { label: string; run: () => void | Promise<void> };
export type ToastItem = { id: number; text: string; tone: ToastTone; action?: ToastAction };
type Push = (text: string, tone?: ToastTone, action?: ToastAction) => void;

// Keeps at most 3 toasts. A new toast with an action (e.g. Undo) replaces any older toast
// that also carries an action so Undo buttons never stack.
export function nextToastItems(all: ToastItem[], nextItem: ToastItem): ToastItem[] {
  const base = nextItem.action ? all.filter((t) => !t.action) : all;
  return [...base.slice(-2), nextItem];
}

const ToastContext = createContext<Push>(() => {});
export const useToast = () => useContext(ToastContext);

// Short messages in the corner. Success and info clear on their own; errors stay until closed
// (same rule as useAutoClear). At most three show at once. A message with an action stays a
// little longer, so the undo is still there when the user looks up.
export function ToastProvider({ children, ttl = 5000 }: { children: ReactNode; ttl?: number }) {
  const [items, setItems] = useState<ToastItem[]>([]),
    next = useRef(1),
    timers = useRef(new Map<number, number>());
  const close = useCallback((id: number) => {
    window.clearTimeout(timers.current.get(id));
    timers.current.delete(id);
    setItems((all) => all.filter((t) => t.id !== id));
  }, []);
  const push = useCallback<Push>(
    (text, tone = "info", action) => {
      const id = next.current++;
      setItems((all) => {
        if (action) {
          for (const old of all) {
            if (old.action) {
              window.clearTimeout(timers.current.get(old.id));
              timers.current.delete(old.id);
            }
          }
        }
        return nextToastItems(all, { id, text, tone, action });
      });
      if (tone !== "bad")
        timers.current.set(
          id,
          window.setTimeout(() => close(id), action ? Math.max(ttl, 8000) : ttl),
        );
    },
    [close, ttl],
  );
  useEffect(() => {
    const map = timers.current;
    return () => map.forEach((t) => window.clearTimeout(t));
  }, []);
  return (
    <ToastContext.Provider value={push}>
      {children}
      <div className="ui-toasts" role="status" aria-live="polite">
        {items.map((t) => (
          <div key={t.id} className={`ui-toast ui-toast-${t.tone}`}>
            <span>{t.text}</span>
            {t.action && (
              <button
                type="button"
                className="ui-toast-action"
                onClick={() => {
                  close(t.id);
                  void t.action?.run();
                }}
              >
                {t.action.label}
              </button>
            )}
            <button type="button" aria-label="Dismiss" onClick={() => close(t.id)}>
              ×
            </button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}
