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
    <div className={`ui-field${error ? " ui-field-error" : ""}`}>
      <div className="ui-field-text">
        <span id={labelId} className="ui-field-label">
          {label}
          {state === "changed" && <span className="ui-field-mark ui-field-changed">Changed</span>}
          {state === "locked" && <span className="ui-field-mark">Locked</span>}
        </span>
        {help && (
          <span id={helpId} className="ui-field-help">
            {help}
          </span>
        )}
        {showTechnical && technical && <code className="ui-field-tech">{technical}</code>}
        {error && (
          <span id={errId} className="ui-field-err" role="alert">
            {error}
          </span>
        )}
      </div>
      <div className="ui-field-control">{render({ labelId, describedBy })}</div>
    </div>
  );
}
