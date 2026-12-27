import { CheckCircle2, Undo2, XCircle } from "lucide-react";
import type { OptimizeItem, OptimizeRun } from "../../types";
import { Button, Callout, StatusPill } from "../ui";

const tone: Record<string, "ok" | "bad" | "warn" | "mute" | "info"> = {
  applied: "ok",
  undone: "ok",
  failed: "bad",
  skipped: "mute",
  applying: "info",
  planned: "mute",
};
const label: Record<string, string> = {
  applied: "Applied",
  undone: "Undone",
  failed: "Failed",
  skipped: "Skipped",
  applying: "Applying",
  planned: "Not started",
};

function closure(run: OptimizeRun): string {
  switch (run.status) {
    case "applied":
      return "Done. Check again tomorrow.";
    case "partially_applied":
      return "Stopped before every change finished. Earlier changes stay in place and can be undone below.";
    case "failed":
      return "Nothing was changed by this run, or the first change did not finish. Check the access points before trying again.";
    case "undone":
      return "Every applied change was undone.";
    case "undoing":
      return "Undoing the applied changes, one access point at a time.";
    default:
      return "";
  }
}

export default function OptimizeResult({
  run,
  onUndo,
  onClose,
  undoBusy,
  closeLabel = "Start over",
}: {
  run: OptimizeRun;
  onUndo?: () => void;
  onClose?: () => void;
  undoBusy?: boolean;
  closeLabel?: string;
}) {
  const failed = run.items.some((i) => i.status === "failed");
  return (
    <div className="advisor-results optimize-result">
      <h4>
        {run.status === "undone"
          ? "Undone"
          : run.status === "partially_applied"
            ? "Partly applied"
            : failed
              ? "Stopped"
              : "Result"}
      </h4>
      <Callout
        tone={failed ? "warn" : "ok"}
        icon={failed ? <XCircle size={14} /> : <CheckCircle2 size={14} />}
      >
        {closure(run)}
      </Callout>
      <ul>
        {run.items
          .filter((i) => i.detail !== "Not selected.")
          .map((i: OptimizeItem) => (
            <li key={i.id} className={i.status}>
              <b>{i.title}</b>
              {i.device_name || i.ssid ? <small>{i.device_name || i.ssid}</small> : null}
              <StatusPill tone={tone[i.status] ?? "mute"}>{label[i.status] ?? i.status}</StatusPill>
              {i.detail && <span className="optimize-item-detail">{i.detail}</span>}
            </li>
          ))}
      </ul>
      {run.detail && <small>{run.detail}</small>}
      <div className="tools">
        {onUndo && run.items.some((i) => i.status === "applied") && (
          <Button
            busy={undoBusy}
            variant="secondary"
            icon={<Undo2 size={14} />}
            onClick={onUndo}
            disabled={undoBusy}
          >
            {undoBusy ? "Undoing…" : "Undo all changes"}
          </Button>
        )}
        {onClose && (
          <Button variant="ghost" onClick={onClose}>
            {closeLabel}
          </Button>
        )}
      </div>
    </div>
  );
}
