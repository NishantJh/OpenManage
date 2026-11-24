import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";

export type ToastTone = "ok" | "info" | "bad";
// An action lets a small change carry its own undo (P10), e.g. "Saved. You set this. Undo".
export type ToastAction = { label: string; run: () => void | Promise<void> };
type Item = { id: number; text: string; tone: ToastTone; action?: ToastAction };
type Push = (text: string, tone?: ToastTone, action?: ToastAction) => void;

const ToastContext = createContext<Push>(() => {});
export const useToast = () => useContext(ToastContext);

// Short messages in the corner. Success and info clear on their own; errors stay until closed
// (same rule as useAutoClear). At most three show at once. A message with an action stays a
// little longer, so the undo is still there when the user looks up.
export function ToastProvider({ children, ttl = 5000 }: { children: ReactNode; ttl?: number }) {
  const [items, setItems] = useState<Item[]>([]),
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
      setItems((all) => [...all.slice(-2), { id, text, tone, action }]);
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
