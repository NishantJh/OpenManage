import { useState } from "react";
import type { ReactNode } from "react";
import { Button } from "./kit";

export type GuidedItem = {
  id: string;
  title: string;
  body: ReactNode;
  art?: ReactNode;
  next?: string;
  primary: { label: string; onClick: () => void };
  secondary?: { label: string; onClick: () => void };
};

// One item at a time, with pager dots, a main action, an optional second action and "Later".
// Later moves to the next item; it never dismisses for good (docs/ui-redesign.md 2.2).
export function GuidedCard({ items }: { items: GuidedItem[] }) {
  const [at, setAt] = useState(0),
    n = items.length,
    i = n === 0 ? 0 : Math.min(at, n - 1),
    item = items[i];
  if (!item) return null;
  return (
    <section className="ui-guided" aria-label="Needs you">
      <div className="ui-guided-slide m-enter" key={item.id}>
        <div className={item.art ? "ui-guided-head" : undefined}>
          {item.art && <span className="ui-guided-art">{item.art}</span>}
          <h3>{item.title}</h3>
        </div>
        <div className="ui-guided-body">{item.body}</div>
        {item.next && (
          <p className="ui-guided-next" title={item.next}>
            {item.next}
          </p>
        )}
        <div className="ui-guided-actions">
          <Button variant="primary" onClick={item.primary.onClick}>
            {item.primary.label}
          </Button>
          {item.secondary && (
            <Button onClick={item.secondary.onClick}>{item.secondary.label}</Button>
          )}
          {n > 1 && (
            <Button variant="ghost" onClick={() => setAt((i + 1) % n)}>
              Later
            </Button>
          )}
        </div>
      </div>
      {n > 1 && (
        <div className="ui-guided-dots" role="group" aria-label={`Item ${i + 1} of ${n}`}>
          {items.map((it, k) => (
            <button
              key={it.id}
              type="button"
              className={k === i ? "on" : ""}
              aria-label={`Show item ${k + 1}: ${it.title}`}
              aria-current={k === i ? "true" : undefined}
              onClick={() => setAt(k)}
            />
          ))}
        </div>
      )}
    </section>
  );
}
