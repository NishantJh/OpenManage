import { useId } from "react";
import type { ReactNode } from "react";

// One setting: label, help, technical name (Expert), control, and state marks.
// `render` gets the ids: `controlId` is for the control itself, the others point at label and help.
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
  state?: "changed" | "edited" | "outside" | "locked";
  error?: string;
  render: (ids: { labelId: string; controlId: string; describedBy: string }) => ReactNode;
}) {
  const base = useId(),
    labelId = `${base}-l`,
    controlId = `${base}-c`,
    helpId = `${base}-h`,
    errId = `${base}-e`,
    hasHelp = Boolean(help || (showTechnical && technical)),
    describedBy = [hasHelp ? helpId : "", error ? errId : ""].filter(Boolean).join(" ");
  return (
    <div className={`ui-fieldrow${error ? " ui-fieldrow-error" : ""}`}>
      <div className="ui-fieldrow-text">
        <span id={labelId} className="ui-fieldrow-label">
          {label}
          {state === "changed" && (
            <span className="ui-fieldrow-mark ui-fieldrow-changed">Changed</span>
          )}
          {state === "edited" && (
            <span className="ui-fieldrow-mark ui-fieldrow-edited">Edited</span>
          )}
          {state === "outside" && (
            <span className="ui-fieldrow-mark ui-fieldrow-outside">Changed outside</span>
          )}
          {state === "locked" && <span className="ui-fieldrow-mark">Locked</span>}
        </span>
        {hasHelp && (
          <span id={helpId} className="ui-fieldrow-help">
            {help}
            {showTechnical && technical && <code className="ui-fieldrow-tech">{technical}</code>}
          </span>
        )}
        {error && (
          <span id={errId} className="ui-fieldrow-err" role="alert">
            {error}
          </span>
        )}
      </div>
      <div className="ui-fieldrow-control">{render({ labelId, controlId, describedBy })}</div>
    </div>
  );
}
