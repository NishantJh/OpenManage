import { History, Undo2 } from "lucide-react";
import type { ConfigChangeBatchRecord } from "../types";
import { Button, shortTime } from "../components/ui";
import {
  batchStatusText,
  batchStatusTone,
  changeLabel,
  changeValues,
  uniqueChanges,
} from "./settingsHelpers";

export default function SettingsHistory({
  history,
  busy,
  onUndo,
}: {
  history: ConfigChangeBatchRecord[];
  busy: boolean;
  onUndo: (id: number) => void;
}) {
  if (history.length === 0) return null;
  return (
    <div className="table-card settings-batch-history">
      <div className="table-meta">
        <span>
          <History size={15} /> Recent changes
        </span>
        <span>Newest first</span>
      </div>
      <div className="table-scroll">
        <table>
          <thead>
            <tr>
              <th>CHANGES</th>
              <th>RESULT</th>
              <th>WHEN</th>
            </tr>
          </thead>
          <tbody>
            {history.slice(0, 10).map((change) => (
              <tr key={change.id}>
                <td>
                  {uniqueChanges(change.changes).map((c, idx) => {
                    const values = changeValues(c);
                    return (
                      <div
                        className="settings-history-item"
                        key={`${c.setting}-${c.section ?? idx}`}
                      >
                        <b>{changeLabel(c)}</b>
                        {c.op ? (
                          <span className="config-value">
                            {c.op === "add_section"
                              ? `Added ${c.created_section ?? c.section_type ?? "section"}`
                              : c.op === "delete_section"
                                ? `Removed ${c.section}`
                                : `Reordered ${c.section_type ?? "sections"}`}
                          </span>
                        ) : values ? (
                          <>
                            <span className="config-value">{values.old}</span> →{" "}
                            <span className="config-value">{values.next}</span>
                          </>
                        ) : null}
                      </div>
                    );
                  })}
                </td>
                <td>
                  <span className={"status " + batchStatusTone[change.status]}>
                    <i />
                    {batchStatusText[change.status]}
                  </span>
                  {change.undo_of && <small>Undo of #{change.undo_of}</small>}
                  {change.detail && <small>{change.detail}</small>}
                  {change.can_undo && (
                    <div className="tools">
                      <Button
                        size="sm"
                        variant="secondary"
                        type="button"
                        disabled={busy}
                        onClick={() => onUndo(change.id)}
                        title="Put the old values back. Preview first."
                      >
                        <Undo2 size={14} /> Undo
                      </Button>
                    </div>
                  )}
                </td>
                <td className="last-seen">{shortTime(change.finished_at ?? change.created_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
