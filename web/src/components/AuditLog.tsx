import { useState } from "react";
import { History, RefreshCw } from "lucide-react";
import type { AuditEvent, Device } from "../types";
import { activityCategoryLabel, activityKind, activityText } from "../activity";
import type { ActivityKind } from "../activity";
import { ActivityFeed, Button, Card, Chips, EmptyState, timeAgo, dayLabel } from "./ui";

const kinds: ActivityKind[] = ["all", "devices", "backups", "firmware", "wifi", "people"];

export default function AuditLog({
  audit,
  devices = [],
  auditLoading,
  auditError,
  onRefresh,
}: {
  audit: AuditEvent[];
  devices?: Device[];
  auditLoading: boolean;
  auditError: string;
  onRefresh: () => void;
}) {
  const [kind, setKind] = useState<ActivityKind>("all");
  const names = Object.fromEntries(devices.map((d) => [d.id, d.name]));
  const visible = kind === "all" ? audit : audit.filter((e) => activityKind(e.action) === kind);
  const counts = Object.fromEntries(
    kinds.map((k) => [
      k,
      k === "all" ? audit.length : audit.filter((e) => activityKind(e.action) === k).length,
    ]),
  ) as Record<ActivityKind, number>;
  const groups: { day: string; events: AuditEvent[] }[] = [];
  for (const e of visible) {
    const day = dayLabel(e.created_at);
    const last = groups[groups.length - 1];
    if (last && last.day === day) last.events.push(e);
    else groups.push({ day, events: [e] });
  }
  return (
    <Card
      icon={<History size={16} />}
      tone="slate"
      title="All activity"
      subtitle="Every recorded action, newest first."
      action={
        <Button size="sm" icon={<RefreshCw size={14} />} busy={auditLoading} onClick={onRefresh}>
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
      {auditLoading ? (
        <p className="muted">Loading activity.</p>
      ) : auditError ? (
        <div className="error">{auditError}</div>
      ) : visible.length === 0 ? (
        <EmptyState
          picture="activity"
          tone="slate"
          title="Nothing here yet."
          action={<Button onClick={onRefresh}>Refresh</Button>}
        />
      ) : (
        <div className="ui-feed-groups">
          {groups.map((g) => (
            <section key={g.day}>
              <h3 className="ui-feed-day">{g.day}</h3>
              <ActivityFeed
                items={g.events.map((e) => ({
                  id: e.id,
                  avatar: e.username.slice(0, 2).toUpperCase(),
                  text: activityText(e, names),
                  time: timeAgo(e.created_at),
                  tone: activityKind(e.action),
                }))}
              />
            </section>
          ))}
        </div>
      )}
    </Card>
  );
}
