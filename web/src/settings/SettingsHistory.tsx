import { History, Undo2 } from "lucide-react";
import type { ConfigChangeBatchRecord } from "../types";
import { Button, shortTime } from "../components/ui";
import {
  batchStatusText,
  batchStatusTone,
  changeLabel,
  sectionTitle,
  changedOptions,
  changeValues,
  uniqueChanges,
} from "./settingsHelpers";

// A smart-queue night run makes one batch per pause, candidate and restore. Collapse the
// consecutive "Smart queue test" batches into one row so the history does not fill with
// Off/On rows.
export function groupHistory(history: ConfigChangeBatchRecord[]): {
  record: ConfigChangeBatchRecord;
  count: number;
}[] {
  const out: { record: ConfigChangeBatchRecord; count: number }[] = [];
  for (const change of history) {
    const last = out[out.length - 1];
    if (change.label === "Smart queue test" && last?.record.label === "Smart queue test") {
      last.count += 1;
      continue;
    }
    out.push({ record: change, count: 1 });
  }
  return out;
}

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
  const rows = groupHistory(history).slice(0, 10);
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
            {rows.map(({ record: change, count }) => (
              <tr key={change.id}>
                <td>
                  {change.label === "Smart queue test" ? (
                    <div className="settings-history-item">
                      <b>Smart queue test</b>
                      <span className="config-value">
                        {count > 1 ? `${count} steps` : "one step"}
                      </span>
                    </div>
                  ) : (
                    uniqueChanges(change.changes).map((c, idx) => {
                      const values = changeValues(c);
                      return (
                        <div
                          className="settings-history-item"
                          key={`${c.setting}-${c.section ?? idx}`}
                        >
                          <b>{c.op ? sectionTitle(c, true) : changeLabel(c)}</b>
                          {c.op ? (
                            <span className="config-value">{changedOptions(c).join("; ")}</span>
                          ) : values ? (
                            <>
                              <span className="config-value">{values.old}</span> →{" "}
                              <span className="config-value">{values.next}</span>
                            </>
                          ) : null}
                        </div>
                      );
                    })
                  )}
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
