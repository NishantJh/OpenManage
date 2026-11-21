import { useState } from "react";
import { Check } from "lucide-react";
import { Button } from "./kit";
import { plainError } from "../../plainError";

// One check inside a FlowShell step: runs the caller's async check, shows it
// running, then passes or gives the plain reason and "Check again"
// (docs/ui-redesign.md 4.2, UX8). Presentation only: no step logic, no device call.
export type CheckState =
  { phase: "idle" } | { phase: "running" } | { phase: "ok" } | { phase: "failed"; reason: string };

export async function runCheck(check: () => Promise<void>): Promise<CheckState> {
  try {
    await check();
    return { phase: "ok" };
  } catch (e) {
    const reason = e instanceof Error ? e.message : "";
    return {
      phase: "failed",
      reason: plainError(reason) || "The check did not finish. Try again.",
    };
  }
}

export function CheckButtonView({
  state,
  label,
  onCheck,
}: {
  state: CheckState;
  label: string;
  onCheck: () => void;
}) {
  return (
    <div className="ui-check-button">
      <Button
        variant="primary"
        busy={state.phase === "running"}
        icon={state.phase === "ok" ? <Check size={15} /> : undefined}
        onClick={onCheck}
      >
        {state.phase === "idle" ? label : state.phase === "running" ? "Checking" : "Check again"}
      </Button>
      {state.phase === "ok" && (
        <p className="ui-check-ok" role="status">
          Check passed.
        </p>
      )}
      {state.phase === "failed" && (
        <p className="ui-check-reason" role="status">
          {state.reason}
        </p>
      )}
    </div>
  );
}

export function CheckButton({
  onCheck,
  label = "Check",
}: {
  onCheck: () => Promise<void>;
  label?: string;
}) {
  const [state, setState] = useState<CheckState>({ phase: "idle" });
  async function run() {
    if (state.phase === "running") return;
    setState({ phase: "running" });
    setState(await runCheck(onCheck));
  }
  return <CheckButtonView state={state} label={label} onCheck={() => void run()} />;
}
