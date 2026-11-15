import { useState } from "react";
import { Button, Callout, Select } from "./ui";
import type { IpamConflict } from "../types";
import type { ReservationDraft } from "./IpamReservations";
import { fixText, optionDraft, optionLabel } from "./ipamFix";

const leave = "";

// One guided card for one address problem: plain-words cause, the recommended choice already
// picked, then the normal reservation preview. Nothing is written here; the reservation form
// still needs Preview, the client-impact tickbox where it applies, and Apply.
export default function IpamConflictFix({
  conflict,
  onDraft,
  onClose,
}: {
  conflict: IpamConflict;
  onDraft: (d: ReservationDraft) => void;
  onClose: () => void;
}) {
  const fix = conflict.fix,
    text = fixText(conflict);
  const [pick, setPick] = useState(fix?.recommended ?? leave);
  if (!fix || !text) return null;
  const opt = fix.options.find((o) => o.key === pick);
  const rec = (key: string) => (key === fix.recommended ? " (recommended)" : "");
  const nothing =
    text.nothing ??
    (fix.options.length === 0
      ? "OpenManage cannot settle this one safely for you. Use Add reservation on the Reservations tab if you want to pin an address by hand."
      : "");
  return (
    <Callout tone="info" className="ipam-fix" title={text.title}>
      <p>{text.cause}</p>
      {nothing && (
        <p>
          <strong>{nothing}</strong>
        </p>
      )}
      {fix.options.length > 0 && (
        <>
          <Select
            label="What do you want to do?"
            value={pick}
            onChange={setPick}
            options={[
              ...fix.options.map((o) => ({
                value: o.key,
                label: optionLabel(o, fix.cause) + rec(o.key),
              })),
              { value: leave, label: "Leave it as it is" + rec(leave) },
            ]}
          />
          <p className="muted">
            {opt
              ? "Next you see a preview. Nothing changes until you press Apply, and nobody is disconnected."
              : "Nothing is changed."}
          </p>
        </>
      )}
      <div className="tools">
        {opt && (
          <Button variant="primary" onClick={() => onDraft(optionDraft(opt))}>
            Preview this fix
          </Button>
        )}
        <Button variant="secondary" onClick={onClose}>
          {opt ? "Not now" : "Got it"}
        </Button>
      </div>
    </Callout>
  );
}
