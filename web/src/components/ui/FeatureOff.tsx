import type { ReactNode } from "react";
import { Power } from "lucide-react";
import { Button } from "./kit";

// The one card for a feature that is off: what it does, what it needs, and how to turn it
// on right there (docs/dev/ui.md "Features that are off"). Presentation only.
export function FeatureOff({
  title,
  does,
  needs,
  turnOn,
  children,
}: {
  title: string;
  does: ReactNode;
  needs?: ReactNode;
  /** The switch. Leave out when only a server change can turn it on (pass the steps as
   *  children) or when this person may not (say who can in `needs`). */
  turnOn?: { label?: string; busy?: boolean; onClick: () => void } | false;
  children?: ReactNode;
}) {
  return (
    <div className="ui-feature-off" role="group" aria-label={title}>
      <b>{title}</b>
      <p>{does}</p>
      {needs && <p className="ui-feature-off-needs">{needs}</p>}
      {children}
      {turnOn && (
        <div>
          <Button
            variant="primary"
            busy={turnOn.busy}
            disabled={turnOn.busy}
            onClick={turnOn.onClick}
            icon={<Power size={15} aria-hidden="true" />}
          >
            {turnOn.busy ? "Turning on…" : (turnOn.label ?? "Turn on")}
          </Button>
        </div>
      )}
    </div>
  );
}
