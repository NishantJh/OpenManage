import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";

export type ToastTone = "ok" | "info" | "bad";
type Item = { id: number; text: string; tone: ToastTone };

const ToastContext = createContext<(text: string, tone?: ToastTone) => void>(() => {});
export const useToast = () => useContext(ToastContext);

// Short messages in the corner. Success and info clear on their own; errors stay until closed
// (same rule as useAutoClear). At most three show at once.
export function ToastProvider({ children, ttl = 5000 }: { children: ReactNode; ttl?: number }) {
  const [items, setItems] = useState<Item[]>([]),
    next = useRef(1),
    timers = useRef(new Map<number, number>());
  const close = useCallback((id: number) => {
    window.clearTimeout(timers.current.get(id));
    timers.current.delete(id);
    setItems((all) => all.filter((t) => t.id !== id));
  }, []);
  const push = useCallback(
    (text: string, tone: ToastTone = "info") => {
      const id = next.current++;
      setItems((all) => [...all.slice(-2), { id, text, tone }]);
      if (tone !== "bad")
        timers.current.set(
          id,
          window.setTimeout(() => close(id), ttl),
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
            <button type="button" aria-label="Dismiss" onClick={() => close(t.id)}>
              ×
            </button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}
