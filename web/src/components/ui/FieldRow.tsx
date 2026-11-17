import { useId } from "react";
import type { ReactNode } from "react";

// One setting: label, help, technical name (Expert), control, and state marks.
// `render` gets the ids so the control can point at its label and help.
export function FieldRow({
  label,
  help,
  technical,
  showTechnical = false,
  state,
  error,
  render,
}: {
  label: string;
  help?: string;
  technical?: string;
  showTechnical?: boolean;
  state?: "changed" | "locked";
  error?: string;
  render: (ids: { labelId: string; describedBy: string }) => ReactNode;
}) {
  const base = useId(),
    labelId = `${base}-l`,
    helpId = `${base}-h`,
    errId = `${base}-e`,
    describedBy = [help ? helpId : "", error ? errId : ""].filter(Boolean).join(" ");
  return (
    <div className={`ui-fieldrow${error ? " ui-fieldrow-error" : ""}`}>
      <div className="ui-fieldrow-text">
        <span id={labelId} className="ui-fieldrow-label">
          {label}
          {state === "changed" && (
            <span className="ui-fieldrow-mark ui-fieldrow-changed">Changed</span>
          )}
          {state === "locked" && <span className="ui-fieldrow-mark">Locked</span>}
        </span>
        {help && (
          <span id={helpId} className="ui-fieldrow-help">
            {help}
          </span>
        )}
        {showTechnical && technical && <code className="ui-fieldrow-tech">{technical}</code>}
        {error && (
          <span id={errId} className="ui-fieldrow-err" role="alert">
            {error}
          </span>
        )}
      </div>
      <div className="ui-fieldrow-control">{render({ labelId, describedBy })}</div>
    </div>
  );
}
