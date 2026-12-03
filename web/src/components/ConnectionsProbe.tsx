import { Activity, AlertTriangle } from "lucide-react";
import type { ConnectionLink, NetworkLink, PortProbeResponse } from "../types";
import { Button, Callout, Card, DataTable, StatusPill, timeAgo } from "./ui";

export function CheckConnectionsButton({
  probing,
  disabled,
  onClick,
}: {
  probing: boolean;
  disabled: boolean;
  onClick: () => void;
}) {
  return (
    <Button
      variant="primary"
      icon={<Activity size={14} />}
      busy={probing}
      disabled={disabled || probing}
      onClick={onClick}
    >
      {probing ? "Checking connections…" : "Check connections"}
    </Button>
  );
}

// Expert-only probe limit note, error callout, and per-device result lines for C3p
// (docs/dev/design/connections.md section 8, N3). A probe result never writes or displays
// "You set this".
export function ProbeResultsPanel({
  error,
  result,
}: {
  error: string;
  result: PortProbeResponse | null;
}) {
  return (
    <div className="topo-probe">
      <p className="muted">
        Runs at most once every 5 minutes. Sends one test frame per device; no client is
        disconnected.
      </p>
      {error && (
        <Callout tone="warn" icon={<AlertTriangle size={15} />}>
          {error}
        </Callout>
      )}
      {result && (
        <>
          <div className="topo-probe-head">
            <b>
              Probed {result.probed} of {result.devices.length}{" "}
              {result.devices.length === 1 ? "device" : "devices"} · {result.links_updated}{" "}
              {result.links_updated === 1 ? "link" : "links"} updated
            </b>
            <span className="muted">Checked {timeAgo(result.ran_at)}</span>
          </div>
          {result.devices.length > 0 && (
            <ul className="topo-probe-list">
              {result.devices.map((d) => (
                <li className="topo-probe-row" key={d.device_id}>
                  <span className="topo-probe-name">{d.name}</span>
                  <span className="topo-probe-status">
                    {d.probed ? (
                      <>
                        <StatusPill tone="ok">Probed</StatusPill>
                        <span>
                          Seen on {d.seen_on} {d.seen_on === 1 ? "device" : "devices"}
                        </span>
                      </>
                    ) : (
                      <>
                        <StatusPill tone="warn">Not probed</StatusPill>
                        <span>{d.reason || "Could not send a probe"}</span>
                      </>
                    )}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </div>
  );
}

// Expert-only table of connections whose saved link disagrees with discovery evidence (N3).
// Shown only when at least one conflict exists; clicking Fix selects the node on the map and
// opens ConnectionFixForm.
export function ConnectionConflictsCard({
  conflicts,
  seenByDeviceId,
  nodeName,
  onFix,
}: {
  conflicts: ConnectionLink[];
  seenByDeviceId: Map<string, NetworkLink>;
  nodeName: (
    kind: ConnectionLink["child_kind"] | ConnectionLink["parent_kind"],
    id: string,
  ) => string | undefined;
  onFix: (link: ConnectionLink) => void;
}) {
  if (conflicts.length === 0) return null;
  return (
    <Card
      icon={<AlertTriangle size={18} />}
      title="Connection conflicts"
      tone="amber"
      subtitle={`${conflicts.length} ${conflicts.length === 1 ? "link disagrees" : "links disagree"} with what discovery saw. Fix ${conflicts.length === 1 ? "it" : "one"} on the map above.`}
    >
      <DataTable
        ariaLabel="Connection conflicts"
        columns={[
          {
            key: "device",
            label: "DEVICE",
            render: (l) => (
              <b className="topo-conflict-nowrap">
                {nodeName(l.child_kind, l.child_id) ?? "Unknown"}
              </b>
            ),
          },
          {
            key: "recorded",
            label: "RECORDED",
            render: (l) => {
              const parent = nodeName(l.parent_kind, l.parent_id) ?? "Unknown";
              if (l.child_port || l.parent_port) {
                return (
                  <span className="topo-conflict-nowrap">
                    {parent} · <code>{l.child_port || "?"}</code> →{" "}
                    <code>{l.parent_port || "?"}</code>
                  </span>
                );
              }
              return (
                <span className="topo-conflict-nowrap">
                  {parent} · {l.medium === "wifi_backhaul" ? "Wi-Fi backhaul" : "Wired cable"}
                </span>
              );
            },
          },
          {
            key: "seen",
            label: "LAST SEEN",
            render: (l) => {
              const seen = l.child_kind === "device" ? seenByDeviceId.get(l.child_id) : undefined;
              if (seen?.behind_device_name) {
                return (
                  <span className="topo-conflict-nowrap">
                    {seen.behind_device_name}
                    {seen.port && (
                      <>
                        {" "}
                        · port <code>{seen.port}</code>
                      </>
                    )}
                  </span>
                );
              }
              return (
                <span className="muted topo-conflict-nowrap">
                  Differs from recent poll or probe
                </span>
              );
            },
          },
          {
            key: "status",
            label: "STATUS",
            render: () => <StatusPill tone="warn">Conflict</StatusPill>,
          },
          {
            key: "action",
            label: "",
            render: (l) => (
              <Button size="sm" variant="secondary" onClick={() => onFix(l)}>
                Fix
              </Button>
            ),
          },
        ]}
        rows={conflicts}
        rowKey={(l) => `${l.child_kind}:${l.child_id}`}
        empty="No connection conflicts."
      />
    </Card>
  );
}
