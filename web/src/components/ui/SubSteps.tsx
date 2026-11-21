import { Check } from "lucide-react";

// Numbered steps inside one FlowShell step: done, current, still to do
// (docs/ui-redesign.md 4.2, UX8). Presentation only.
export type SubStepState = "done" | "current" | "todo";

export function SubSteps({ steps }: { steps: { label: string; state: SubStepState }[] }) {
  return (
    <ol className="ui-substeps">
      {steps.map((step, i) => (
        <li
          key={step.label}
          className={`ui-substep ${step.state}`}
          aria-current={step.state === "current" ? "step" : undefined}
        >
          <span className="ui-substep-dot" aria-hidden>
            {step.state === "done" ? <Check size={12} /> : i + 1}
          </span>
          <span>{step.label}</span>
        </li>
      ))}
    </ol>
  );
}
