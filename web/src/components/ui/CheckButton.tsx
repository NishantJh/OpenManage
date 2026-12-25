import { useEffect, useRef, useState } from "react";
import { Check, TriangleAlert } from "lucide-react";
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
    const reason = (e instanceof Error ? e.message : typeof e === "string" ? e : "").trim();
    return {
      phase: "failed",
      reason: plainError(reason) || "The check did not finish. Try again.",
    };
  }
}

export function CheckButtonView({
  state,
  label,
  variant = "secondary",
  onCheck,
}: {
  state: CheckState;
  label: string;
  variant?: "primary" | "secondary";
  onCheck: () => void;
}) {
  return (
    <div className="ui-check-button">
      <Button variant={variant} busy={state.phase === "running"} onClick={onCheck}>
        {state.phase === "idle" ? label : state.phase === "running" ? "Checking…" : "Check again"}
      </Button>
      {state.phase === "ok" && (
        <p className="ui-check-ok" role="status">
          <Check size={14} aria-hidden="true" /> Check passed.
        </p>
      )}
      {state.phase === "failed" && (
        <p className="ui-check-reason" role="alert">
          <TriangleAlert size={14} aria-hidden="true" /> {state.reason}
        </p>
      )}
    </div>
  );
}

export function CheckButton({
  onCheck,
  label = "Check",
  variant = "secondary",
}: {
  onCheck: () => Promise<void>;
  label?: string;
  variant?: "primary" | "secondary";
}) {
  const [state, setState] = useState<CheckState>({ phase: "idle" });
  const mounted = useRef(true);
  const running = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  async function run() {
    if (running.current) return;
    running.current = true;
    setState({ phase: "running" });
    const next = await runCheck(onCheck);
    running.current = false;
    if (mounted.current) setState(next);
  }
  return (
    <CheckButtonView state={state} label={label} variant={variant} onCheck={() => void run()} />
  );
}
