import { DataTable } from "./ui";
import type { ConfigChange } from "../types";

const changeText: Record<string, string> = { added: "Add", changed: "Change", removed: "Remove" };

// The per-device configuration diff shared by the VLAN plan and path test.
export default function ConfigDiff({ changes }: { changes: ConfigChange[] }) {
  return (
    <DataTable
      columns={[
        { key: "path", label: "SETTING", render: (c) => <code>{c.path}</code> },
        { key: "kind", label: "CHANGE", render: (c) => changeText[c.kind] ?? c.kind },
        {
          key: "old",
          label: "BEFORE",
          render: (c) =>
            c.redacted ? (
              <span className="muted">hidden</span>
            ) : c.old ? (
              <code>{c.old}</code>
            ) : (
              <span className="muted">—</span>
            ),
        },
        {
          key: "new",
          label: "AFTER",
          render: (c) =>
            c.redacted ? (
              <span className="muted">hidden</span>
            ) : c.new ? (
              <code>{c.new}</code>
            ) : (
              <span className="muted">—</span>
            ),
        },
      ]}
      rows={changes}
      rowKey={(c) => c.path + c.kind}
      empty="No changes on this device."
    />
  );
}
