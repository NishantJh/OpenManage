import { useCallback, useEffect, useState } from "react";
import {
  Download,
  GitCompareArrows,
  History,
  RefreshCw,
  Router,
  ShieldCheck,
  Users,
  Wifi,
} from "lucide-react";
import { apiJSON } from "../api";
import { useNetworkState } from "../networkState";
import { STATE_REFRESHED_EVENT } from "../stateRefresh";
import type { AuditEvent, ConfigCheckProblem, Device, DeviceChange, Role } from "../types";
import { activityCategoryLabel, activityKind, activityText, isFeedNoise } from "../activity";
import SetupUndo, { setupUndoOffered, type UndoableRun } from "./SetupUndo";
import type { ActivityKind } from "../activity";
import {
  ActivityFeed,
  Button,
  Callout,
  Card,
  Chips,
  EmptyState,
  StatusPill,
  timeAgo,
  dayLabel,
} from "./ui";

const kinds: ActivityKind[] = [
  "all",
  "devices",
  "backups",
  "firmware",
  "wifi",
  "people",
  "changed",
];

export const activityKindIcon = {
  backups: <ShieldCheck size={15} />,
  firmware: <Download size={15} />,
  wifi: <Wifi size={15} />,
  people: <Users size={15} />,
  devices: <Router size={15} />,
  changed: <GitCompareArrows size={15} />,
};

export type FeedEntry =
  | { kind: "audit"; created_at: string; event: AuditEvent }
  | { kind: "outside"; created_at: string; change: DeviceChange };

export const parseActivityFilter = (search: string): ActivityKind => {
  const v = new URLSearchParams(search).get("filter") as ActivityKind | null;
  return v && kinds.includes(v) ? v : "all";
};

export const matchesActivity = (action: string, kind: ActivityKind) =>
  kind === "all" ? true : kind === "changed" ? false : activityKind(action) === kind;

export const matchesFeedEntry = (entry: FeedEntry, kind: ActivityKind): boolean => {
  if (kind === "all") return true;
  if (entry.kind === "outside") return kind === "changed";
  return matchesActivity(entry.event.action, kind);
};

export function mergeActivityFeed(audit: AuditEvent[], changes: DeviceChange[]): FeedEntry[] {
  const entries: FeedEntry[] = [
    ...audit
      .filter((e) => !isFeedNoise(e.action))
      .map((event): FeedEntry => ({ kind: "audit", created_at: event.created_at, event })),
    ...changes
      .filter((c) => c.outside)
      .map((change): FeedEntry => ({ kind: "outside", created_at: change.at, change })),
  ];
  entries.sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at));
  return entries;
}

export default function AuditLog({
  audit,
  devices = [],
  role = "readonly",
  auditLoading,
  auditError,
  onRefresh,
}: {
  audit: AuditEvent[];
  devices?: Device[];
  role?: Role;
  auditLoading: boolean;
  auditError: string;
  onRefresh: () => void;
}) {
  const { version } = useNetworkState();
  const [kind, setKindState] = useState<ActivityKind>(() =>
    parseActivityFilter(window.location.search),
  );
  const [changes, setChanges] = useState<DeviceChange[]>([]);
  const [problems, setProblems] = useState<ConfigCheckProblem[]>([]);
  const [changesError, setChangesError] = useState("");
  const [busyKeepId, setBusyKeepId] = useState("");
  // Setup runs of devices with a recent setup event, so the feed can offer Undo on the one it can still undo.
  // The Undo dialog lives here, not in the row: the row disappears as soon as the run is undone.
  const [undoTarget, setUndoTarget] = useState<{
    deviceId: string;
    name: string;
    run: UndoableRun;
  } | null>(null);
  const [setupRuns, setSetupRuns] = useState<Record<string, UndoableRun[]>>({});
  const setupDevices = Array.from(
    new Set(
      audit
        .filter((e) => /^device\.setup\.(done|partial|failed)$/.test(e.action) && e.resource_id)
        .map((e) => e.resource_id),
    ),
  )
    .slice(0, 5)
    .join(",");
  const loadSetupRuns = useCallback(async () => {
    if (role !== "admin" || !setupDevices) return;
    const next: Record<string, UndoableRun[]> = {};
    await Promise.all(
      setupDevices.split(",").map(async (id) => {
        try {
          next[id] = await apiJSON<UndoableRun[]>(
            "/api/devices/" + encodeURIComponent(id) + "/setup-runs",
            "GET",
            undefined,
            "Could not read the setup",
          );
        } catch {
          /* no Undo offered for this device */
        }
      }),
    );
    setSetupRuns(next);
  }, [role, setupDevices]);
  useEffect(() => {
    void loadSetupRuns();
  }, [loadSetupRuns, version]);

  const loadChanges = useCallback(async () => {
    try {
      const body = await apiJSON<{
        changes: DeviceChange[];
        check_problems?: ConfigCheckProblem[];
      }>("/api/device-changes?limit=50", "GET", undefined, "Could not load outside changes.");
      setChanges(body.changes);
      setProblems(body.check_problems ?? []);
      setChangesError("");
    } catch (e) {
      setChangesError(e instanceof Error ? e.message : "Could not load outside changes.");
    }
  }, []);

  useEffect(() => {
    void loadChanges();
  }, [loadChanges, version]);
  useEffect(() => {
    const on = () => void loadChanges();
    window.addEventListener(STATE_REFRESHED_EVENT, on);
    return () => window.removeEventListener(STATE_REFRESHED_EVENT, on);
  }, [loadChanges]);

  async function keep(deviceId: string) {
    setBusyKeepId(deviceId);
    setChangesError("");
    try {
      await apiJSON(
        "/api/devices/" + deviceId + "/changes/keep",
        "POST",
        undefined,
        "Could not keep the changes.",
      );
      window.dispatchEvent(new Event(STATE_REFRESHED_EVENT));
      await loadChanges();
    } catch (e) {
      setChangesError(e instanceof Error ? e.message : "Could not keep the changes.");
    } finally {
      setBusyKeepId("");
    }
  }

  const setKind = (next: ActivityKind) => {
    setKindState(next);
    const u = new URL(window.location.href);
    if (next === "all") u.searchParams.delete("filter");
    else u.searchParams.set("filter", next);
    window.history.replaceState(null, "", u.pathname + u.search + u.hash);
  };

  const names = Object.fromEntries(devices.map((d) => [d.id, d.name]));
  function setupUndoAction(ev: AuditEvent) {
    if (!/^device\.setup\.(done|partial|failed)$/.test(ev.action)) return undefined;
    const run = setupRuns[ev.resource_id]?.find((r) => r.id === Number(ev.details?.run_id));
    if (!run || !setupUndoOffered(run)) return undefined;
    return (
      <Button
        size="sm"
        variant="secondary"
        onClick={() =>
          setUndoTarget({
            deviceId: ev.resource_id,
            name: names[ev.resource_id] ?? "this device",
            run,
          })
        }
      >
        Undo setup
      </Button>
    );
  }
  const allEntries = mergeActivityFeed(audit, changes);
  const visible = allEntries.filter((e) => matchesFeedEntry(e, kind));
  const counts = Object.fromEntries(
    kinds.map((k) => [k, allEntries.filter((e) => matchesFeedEntry(e, k)).length]),
  ) as Record<ActivityKind, number>;

  const firstNewDevice = new Set<string>();
  const keepChangeId = new Set<number>();
  for (const c of changes) {
    if (c.outside && !c.reviewed && !firstNewDevice.has(c.device_id)) {
      firstNewDevice.add(c.device_id);
      keepChangeId.add(c.id);
    }
  }

  const groups: { day: string; entries: FeedEntry[] }[] = [];
  for (const e of visible) {
    const day = dayLabel(e.created_at);
    const last = groups[groups.length - 1];
    if (last && last.day === day) last.entries.push(e);
    else groups.push({ day, entries: [e] });
  }
  const canKeep = role === "admin";
  const handleRefresh = () => {
    onRefresh();
    void loadChanges();
  };

  return (
    <>
      <Card
        icon={<History size={16} aria-hidden="true" />}
        tone="slate"
        title="All activity"
        subtitle="Every recorded action and outside change, newest first."
        action={
          <Button
            size="sm"
            icon={<RefreshCw size={14} />}
            busy={auditLoading}
            onClick={handleRefresh}
          >
            Refresh
          </Button>
        }
      >
        <div className="ui-device-filters">
          <Chips
            items={kinds.map((k) => ({
              key: k,
              label: k === "all" ? "All" : activityCategoryLabel(k),
              count: counts[k],
            }))}
            value={kind}
            onChange={setKind}
          />
        </div>
        {changesError && (
          <Callout tone="warn" title={changesError}>
            <div className="ui-inline-actions">
              <Button size="sm" onClick={() => void loadChanges()}>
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
        {auditLoading ? (
          <p className="muted">Loading activity.</p>
        ) : auditError ? (
          <Callout tone="error">{auditError}</Callout>
        ) : visible.length === 0 ? (
          <EmptyState
            picture="activity"
            tone="slate"
            title="Nothing here yet."
            action={<Button onClick={handleRefresh}>Refresh</Button>}
          />
        ) : (
          <div className="ui-feed-groups">
            {groups.map((g) => (
              <section key={g.day}>
                <h3 className="ui-feed-day">{g.day}</h3>
                <ActivityFeed
                  items={g.entries.map((entry) =>
                    entry.kind === "audit"
                      ? {
                          id: "a-" + entry.event.id,
                          icon: activityKindIcon[activityKind(entry.event.action)],
                          text: activityText(entry.event, names),
                          time: timeAgo(entry.event.created_at),
                          tone: activityKind(entry.event.action),
                          action: setupUndoAction(entry.event),
                        }
                      : {
                          id: "c-" + entry.change.id,
                          icon: activityKindIcon.changed,
                          text: (
                            <span className="ui-cluster">
                              {!entry.change.reviewed && <StatusPill tone="warn">New</StatusPill>}
                              <span>
                                <b>{entry.change.device_name}</b>: {entry.change.summary}
                              </span>
                            </span>
                          ),
                          time: "Changed outside OpenManage · " + timeAgo(entry.change.at),
                          tone: "changed",
                          action:
                            canKeep && keepChangeId.has(entry.change.id) ? (
                              <Button
                                size="sm"
                                variant="secondary"
                                busy={busyKeepId === entry.change.device_id}
                                onClick={() => void keep(entry.change.device_id)}
                              >
                                Keep it
                              </Button>
                            ) : undefined,
                        },
                  )}
                />
              </section>
            ))}
          </div>
        )}
      </Card>
      {undoTarget && (
        <SetupUndo
          startOpen
          deviceId={undoTarget.deviceId}
          deviceName={undoTarget.name}
          run={undoTarget.run}
          onFinished={() => void loadSetupRuns()}
          onDismiss={() => setUndoTarget(null)}
        />
      )}
    </>
  );
}
