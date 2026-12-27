import { useCallback, useEffect, useState } from "react";
import { GitCompareArrows } from "lucide-react";
import { apiJSON } from "../api";
import { useNetworkState } from "../networkState";
import { STATE_REFRESHED_EVENT } from "../stateRefresh";
import { usePlain } from "../useUIPrefs";
import type { ConfigCheckProblem, DeviceChange, Role } from "../types";
import { Button, Callout, Card, EmptyState, ListRow, StatusPill, timeAgo } from "./ui";

// plainSummary hides a UCI path from Simple mode. A secret SQM change becomes one plain
// sentence; other secret changes stay generic. Expert keeps the server's summary.
export function plainSummary(summary: string): string {
  if (/sqm\.[a-z0-9_@[\]-]+/i.test(summary)) return "Smart queue settings changed";
  if (summary.includes("(value not shown)")) return "A setting changed";
  return summary;
}

// groupRows collapses the per-key and per-radio copies of one change set. Rows from one read
// share the device and time; the plain view groups by the plain sentence.
export function groupRows(changes: DeviceChange[], plain: boolean): DeviceChange[] {
  const seen = new Set<string>();
  return changes.filter((c) => {
    const key = c.device_id + "|" + c.at + "|" + (plain ? plainSummary(c.summary) : c.summary);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

// What changed on the devices, newest first, in plain words (docs/device-data.md S8). A change
// made outside OpenManage stays marked New until someone chooses Keep it, which only marks it
// as seen: nothing is written to the device.
export default function ChangesCard({
  deviceId,
  role,
  limit = 20,
}: {
  deviceId?: string;
  role: Role;
  limit?: number;
}) {
  const plain = usePlain();
  const { version } = useNetworkState();
  const [changes, setChanges] = useState<DeviceChange[] | null>(null);
  const [problems, setProblems] = useState<ConfigCheckProblem[]>([]);
  const [error, setError] = useState("");
  const [busyId, setBusyId] = useState("");

  const load = useCallback(async () => {
    try {
      const q = "?limit=" + limit + (deviceId ? "&device_id=" + encodeURIComponent(deviceId) : "");
      const body = await apiJSON<{
        changes: DeviceChange[];
        check_problems?: ConfigCheckProblem[];
      }>("/api/device-changes" + q, "GET", undefined, "Could not load the list of changes.");
      setChanges(body.changes);
      setProblems(body.check_problems ?? []);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load the list of changes.");
    }
  }, [deviceId, limit]);

  useEffect(() => {
    void load();
  }, [load, version]);
  useEffect(() => {
    const on = () => void load();
    window.addEventListener(STATE_REFRESHED_EVENT, on);
    return () => window.removeEventListener(STATE_REFRESHED_EVENT, on);
  }, [load]);

  async function keep(id: string) {
    setBusyId(id);
    setError("");
    try {
      await apiJSON("/api/devices/" + id + "/changes/keep", "POST", undefined, "Could not keep");
      window.dispatchEvent(new Event(STATE_REFRESHED_EVENT));
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not keep the changes.");
    } finally {
      setBusyId("");
    }
  }

  const rows = groupRows(changes ?? [], plain);
  const firstNew = new Set<string>();
  const keepRow = new Set<number>();
  for (const c of rows) {
    if (c.outside && !c.reviewed && !firstNew.has(c.device_id)) {
      firstNew.add(c.device_id);
      keepRow.add(c.id);
    }
  }
  const canKeep = role === "admin";
  return (
    <Card
      icon={<GitCompareArrows size={16} />}
      tone="amber"
      title="What changed"
      focusId="changes"
      subtitle="Settings changes OpenManage has seen on your devices."
    >
      {error && (
        <Callout tone="warn" title={error}>
          <div className="ui-inline-actions">
            <Button size="sm" onClick={() => load()}>
              Retry
            </Button>
          </div>
        </Callout>
      )}
      {problems.map((p) => (
        <Callout
          key={p.device_id}
          tone="warn"
          title={"OpenManage cannot check " + p.device_name + " for outside changes"}
        >
          {p.detail} First failed {timeAgo(p.at)}.
        </Callout>
      ))}
      {changes && rows.length === 0 && (
        <EmptyState title="No changes seen yet." tone="slate" picture="activity" />
      )}
      {rows.length > 0 && (
        <div className="ui-scroll-list" tabIndex={0} role="region" aria-label="Recent changes">
          {rows.map((c) => (
            <ListRow
              key={c.id}
              title={
                <span className="ui-cluster">
                  {c.outside && !c.reviewed && <StatusPill tone="warn">New</StatusPill>}
                  <span>{plain ? plainSummary(c.summary) : c.summary}</span>
                </span>
              }
              subtitle={
                (deviceId ? "" : c.device_name + " · ") +
                (c.outside ? "Changed outside OpenManage" : "Made in OpenManage") +
                " · " +
                timeAgo(c.at)
              }
              action={
                keepRow.has(c.id) && canKeep ? (
                  <Button
                    size="sm"
                    variant="primary"
                    busy={busyId === c.device_id}
                    onClick={() => keep(c.device_id)}
                  >
                    Keep it
                  </Button>
                ) : undefined
              }
            />
          ))}
        </div>
      )}
    </Card>
  );
}
