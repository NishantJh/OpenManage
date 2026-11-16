import { ArrowUpRight, CheckCircle2, Info, TriangleAlert } from "lucide-react";
import { navigate } from "../../nav";
import { resolvePath } from "../../attentionTarget";
import type { TriageRun } from "../../types";
import { Button, Callout, Stepper } from "../ui";

const stepState = (status: string): "done" | "current" | "next" =>
  status === "ok" ? "done" : status === "running" ? "current" : "next";

// Shows the run one step at a time, then one verdict and one action.
export default function RunbookResult({ run }: { run: TriageRun }) {
  const active = run.steps.find((step) => step.status === "running");
  const lastDetail = [...run.steps].reverse().find((step) => step.detail);
  const verdict = run.verdict;
  const failed = verdict ? verdict.severity !== "note" : false;
  return (
    <div className="runbook-flow">
      <Stepper
        steps={run.steps.map((step) => ({ label: step.label, state: stepState(step.status) }))}
      />
      {(active?.detail || (!verdict && lastDetail?.detail)) && (
        <p className="runbook-step">{active?.detail || lastDetail?.detail}</p>
      )}
      {!verdict && <p className="runbook-step">Checking. This takes a few seconds.</p>}
      {verdict && (
        <>
          <Callout
            tone={failed ? "warn" : "info"}
            icon={failed ? <TriangleAlert size={14} /> : <CheckCircle2 size={14} />}
          >
            <b>{run.title}</b>
            <p>{verdict.text}</p>
          </Callout>
          {verdict.action?.kind === "navigate" && (
            <div className="tools">
              <Button
                variant={failed ? "primary" : "secondary"}
                icon={<ArrowUpRight size={14} />}
                onClick={() => navigate(resolvePath(verdict.action!.path))}
              >
                {verdict.action.label || "Next step"}
              </Button>
            </div>
          )}
        </>
      )}
      {run.status === "failed" && !verdict && (
        <Callout tone="error" icon={<Info size={14} />}>
          The check did not finish. Try it again.
        </Callout>
      )}
    </div>
  );
}
