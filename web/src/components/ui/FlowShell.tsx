import { useId, useState } from "react";
import type { FormEvent, ReactNode } from "react";
import { Check } from "lucide-react";
import { Button } from "./kit";
import { useDialog } from "./dialog";

// Full-screen guided flow (docs/ui-redesign.md 4.2 "Guided flows"). Left panel: device art and
// a checklist of done and coming steps. Right panel: the step itself, passed as children with its
// own buttons. Phone: the left panel shrinks to a header. Esc and the close button ask before
// leaving when `dirty`, so typed answers are never dropped by accident. `embedded` draws the same
// two panels inside a page (no overlay, no close). The right panel keeps the `.modal` class so the
// existing form styles and lab selectors still apply.
export type FlowShellProps = {
  title: ReactNode;
  eyebrow?: ReactNode;
  subtitle?: ReactNode;
  art?: ReactNode;
  steps?: string[];
  step?: number; // 1-based current step
  dirty?: boolean;
  onClose?: () => void;
  onSubmit?: (e: FormEvent<HTMLFormElement>) => void;
  className?: string;
  embedded?: boolean;
  children: ReactNode;
};

export function FlowShell({
  title,
  eyebrow,
  subtitle,
  art,
  steps = [],
  step = 1,
  dirty = false,
  onClose,
  onSubmit,
  className = "",
  embedded = false,
  children,
}: FlowShellProps) {
  const titleId = useId(),
    [leaving, setLeaving] = useState(false);
  function requestClose() {
    if (!onClose) return;
    if (dirty) setLeaving(true);
    else onClose();
  }
  const ref = useDialog<HTMLElement>(embedded ? () => {} : requestClose);
  const rail = (
    <aside className="ui-flow-rail" aria-label="Steps">
      {art && <div className="ui-flow-art">{art}</div>}
      {steps.length > 0 && (
        <ol className="ui-flow-steps">
          {steps.map((label, i) => {
            const state = i + 1 < step ? "done" : i + 1 === step ? "current" : "todo";
            return (
              <li
                key={label}
                className={"ui-flow-step " + state}
                aria-current={state === "current" ? "step" : undefined}
              >
                <span className="ui-flow-dot">
                  {state === "done" ? <Check size={12} /> : i + 1}
                </span>
                <span>{label}</span>
              </li>
            );
          })}
        </ol>
      )}
    </aside>
  );
  const main = (
    <section className={"ui-flow-main modal " + className}>
      <div className="modal-head">
        <div>
          {eyebrow && <div className="eyebrow">{eyebrow}</div>}
          <h2 id={titleId}>{title}</h2>
          {subtitle && <p>{subtitle}</p>}
        </div>
        {!embedded && onClose && (
          <button type="button" className="close" aria-label="Close" onClick={requestClose}>
            ×
          </button>
        )}
      </div>
      {leaving && (
        <div className="ui-flow-leave" role="alertdialog" aria-label="Leave this flow?">
          <span>Leave this? What you typed so far is lost.</span>
          <Button variant="secondary" onClick={() => setLeaving(false)}>
            Stay
          </Button>
          <Button variant="danger" onClick={onClose}>
            Leave
          </Button>
        </div>
      )}
      {children}
    </section>
  );
  const body = (
    <>
      {rail}
      {main}
    </>
  );
  const common = {
    className: "ui-flow" + (embedded ? " ui-flow-embedded" : ""),
    ...(embedded
      ? {}
      : {
          role: "dialog",
          "aria-modal": true,
          "aria-labelledby": titleId,
          tabIndex: -1,
        }),
  };
  const shell = onSubmit ? (
    <form ref={ref as React.Ref<HTMLFormElement>} {...common} onSubmit={onSubmit}>
      {body}
    </form>
  ) : (
    <div ref={ref as React.Ref<HTMLDivElement>} {...common}>
      {body}
    </div>
  );
  return embedded ? shell : <div className="ui-flow-overlay">{shell}</div>;
}
