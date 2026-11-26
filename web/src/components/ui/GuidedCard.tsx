import { useState } from "react";
import type { ReactNode } from "react";
import { ListChecks } from "lucide-react";
import { Button } from "./kit";

export type GuidedItem = {
  id: string;
  title: string;
  body: ReactNode;
  primary?: { label: string; onClick: () => void; variant?: "primary" | "secondary" };
  secondary?: { label: string; onClick: () => void; ariaExpanded?: boolean };
  extra?: ReactNode;
  art?: ReactNode;
};

// One item at a time, with pager dots, a main action, an optional second action and "Later".
// Later moves to the next item; it never dismisses for good (docs/ui-redesign.md 2.2).
// Home adds an eyebrow label, the item art, a "Next:" line and a "See all" footer action;
// callers that pass neither keep the plain card.
export function GuidedCard({
  items,
  label,
  next,
  seeAll,
  warm = false,
  tone,
  ariaLabel = "Needs you",
  dots = "bottom",
}: {
  items: GuidedItem[];
  label?: (index: number, total: number) => ReactNode;
  next?: (
    item: GuidedItem,
    index: number,
    total: number,
  ) => { title: string; label: string; onClick: () => void } | null;
  seeAll?: { label: string; onClick: () => void };
  warm?: boolean;
  tone?: "default" | "warm" | "muted";
  ariaLabel?: string;
  dots?: "bottom" | "top";
}) {
  const [at, setAt] = useState(0),
    n = items.length,
    i = n === 0 ? 0 : Math.min(at, n - 1),
    item = items[i];
  if (!item) return null;
  const resolvedTone = tone ?? (warm ? "warm" : "default");
  const nextData = next?.(item, i, n) ?? null;
  const pager =
    n > 1 ? (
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
    ) : null;
  return (
    <section
      className={
        "ui-guided" +
        (resolvedTone === "warm"
          ? " ui-guided-warm"
          : resolvedTone === "muted"
            ? " ui-guided-muted"
            : "")
      }
      aria-label={ariaLabel}
    >
      {(label || (dots === "top" && pager)) && (
        <div className="ui-guided-top">
          {label && (
            <span className="ui-guided-label">
              <i aria-hidden />
              {label(i, n)}
            </span>
          )}
          {dots === "top" && pager}
        </div>
      )}
      <div className="ui-guided-row">
        <div className="ui-guided-slide m-enter" key={item.id}>
          <h3>{item.title}</h3>
          <div className="ui-guided-body">{item.body}</div>
          {(item.primary || item.secondary || n > 1) && (
            <div className="ui-guided-actions">
              {item.primary && (
                <Button variant={item.primary.variant ?? "primary"} onClick={item.primary.onClick}>
                  {item.primary.label}
                </Button>
              )}
              {item.secondary && (
                <Button ariaExpanded={item.secondary.ariaExpanded} onClick={item.secondary.onClick}>
                  {item.secondary.label}
                </Button>
              )}
              {n > 1 && (
                <Button variant="ghost" onClick={() => setAt((i + 1) % n)}>
                  Later
                </Button>
              )}
            </div>
          )}
          {item.extra}
        </div>
        {item.art && <div className="ui-guided-art">{item.art}</div>}
      </div>
      {dots === "bottom" && pager}
      {(nextData || seeAll) && (
        <div className="ui-guided-foot">
          {nextData && (
            <span className="ui-guided-next">
              <ListChecks size={14} aria-hidden />
              Next: <b>{nextData.title}</b>
              <Button variant="link" linkTone="primary" onClick={nextData.onClick}>
                {nextData.label}
              </Button>
            </span>
          )}
          {seeAll && (
            <Button variant="link" linkTone="primary" onClick={seeAll.onClick}>
              {seeAll.label}
            </Button>
          )}
        </div>
      )}
    </section>
  );
}
