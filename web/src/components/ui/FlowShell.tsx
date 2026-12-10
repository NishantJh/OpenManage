import { useId, useState } from "react";
import type { FormEvent, ReactNode } from "react";
import { Check, Router, ShieldCheck, X } from "lucide-react";
import { Button } from "./kit";
import { useDialog } from "./dialog";

// Guided flow (docs/ui-redesign.md 4.2 "Guided flows"), styled like the v3 `setup-*` mockup.
// A flow with two or more steps is full screen (unless `short`): left a gradient panel (brand, device art in a
// glass tile, title, checklist of steps), right "Question N of M", a progress bar and the step
// itself, passed as children with its own buttons. A one-step flow, or `embedded`, keeps the
// short form: a modal card with a pale rail. Phone: the left panel shrinks to a header. Esc and the close button ask before
// leaving when `dirty`, so typed answers are never dropped by accident. `embedded` draws the same
// two panels inside a page (no overlay, no close). The right panel keeps the `.modal` class so the
// existing form styles and lab selectors still apply.
export type FlowShellProps = {
  title: ReactNode;
  eyebrow?: ReactNode;
  subtitle?: ReactNode;
  short?: boolean; // keep the modal card even with several steps (e.g. restore)
  footer?: ReactNode; // full-screen only: reassurance line at the bottom
  art?: ReactNode;
  steps?: string[];
  step?: number; // 1-based current step
  dirty?: boolean;
  onClose?: () => void;
  stopLabel?: string; // label of the top-right leave button (default "Stop")
  stopHint?: string; // its tooltip, e.g. what leaving does
  onSubmit?: (e: FormEvent<HTMLFormElement>) => void;
  className?: string;
  embedded?: boolean;
  children: ReactNode;
};

export function FlowShell({
  title,
  eyebrow,
  subtitle,
  footer,
  short = false,
  art,
  steps = [],
  step = 1,
  dirty = false,
  onClose,
  stopLabel = "Stop",
  stopHint,
  onSubmit,
  className = "",
  embedded = false,
  children,
}: FlowShellProps) {
  const titleId = useId(),
    [leaving, setLeaving] = useState(false);
  function requestClose() {
    if (!onClose) return;
    if (leaving) {
      // A second Escape (or close) dismisses the prompt and stays in the flow.
      setLeaving(false);
      return;
    }
    if (dirty) setLeaving(true);
    else onClose();
  }
  const ref = useDialog<HTMLElement>(requestClose, !embedded);
  const full = !embedded && !short && steps.length > 1;
  const rail = (
    <aside className="ui-flow-rail" aria-label="Steps" tabIndex={0}>
      {full && (
        <div className="ui-flow-brand">
          <span className="ui-flow-brand-icon">
            <Router size={20} />
          </span>
          <b>OpenManage</b>
        </div>
      )}
      {art && <div className="ui-flow-art">{art}</div>}
      {full && (
        <div className="ui-flow-ident">
          <h2 id={titleId}>{title}</h2>
          {subtitle && <p>{subtitle}</p>}
        </div>
      )}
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
      {full && (
        <div className="ui-flow-top">
          <div className="ui-flow-top-row">
            <span className="ui-flow-count">
              Step {Math.min(step, steps.length)} of {steps.length}
            </span>
            {onClose && (
              <button
                type="button"
                className="ui-flow-stop"
                title={stopHint}
                onClick={requestClose}
              >
                <X size={15} aria-hidden /> {stopLabel}
              </button>
            )}
          </div>
          <div
            className="ui-flow-bar"
            role="progressbar"
            aria-label="Progress"
            aria-valuemin={0}
            aria-valuemax={steps.length}
            aria-valuenow={Math.min(step, steps.length)}
          >
            <i style={{ width: (Math.min(step, steps.length) / steps.length) * 100 + "%" }} />
          </div>
        </div>
      )}
      {!full && (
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
      )}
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
      {full && footer && (
        <p className="ui-flow-foot">
          <ShieldCheck size={16} aria-hidden /> {footer}
        </p>
      )}
    </section>
  );
  const body = (
    <>
      {rail}
      {main}
    </>
  );
  const common = {
    className: "ui-flow" + (embedded ? " ui-flow-embedded" : "") + (full ? " ui-flow-full" : ""),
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
  return embedded ? (
    shell
  ) : (
    <div className={"ui-flow-overlay" + (full ? " ui-flow-overlay-full" : "")}>{shell}</div>
  );
}
