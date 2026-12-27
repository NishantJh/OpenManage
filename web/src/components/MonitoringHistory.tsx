import TrackingOff, { useTracking } from "./TrackingOff";
import { Activity, CircleCheck, Clock, Router } from "lucide-react";
import type { MonitoringCheck } from "../types";
import { Card, DataTable, EmptyState, KpiTile, RefreshButton, StatusPill, timeAgo } from "./ui";

const statusText: Record<MonitoringCheck["status"], string> = {
  online: "Online",
  degraded: "Degraded",
  offline: "Offline",
  error: "Error",
};
const tone: Record<MonitoringCheck["status"], "ok" | "warn" | "bad"> = {
  online: "ok",
  degraded: "warn",
  offline: "bad",
  error: "bad",
};

export default function MonitoringHistory({
  monitorHistory,
  onRefresh,
}: {
  monitorHistory: MonitoringCheck[];
  onRefresh: () => void;
}) {
  const [checking, recheck] = useTracking("checks");
  const checks = monitorHistory.length;
  const passed = monitorHistory.filter((c) => c.status === "online").length;
  const uptime = checks ? Math.round((passed / checks) * 100) : 0;
  const devices = new Set(monitorHistory.map((c) => c.device_id)).size;
  const last = monitorHistory[0];
  const off = checking === false && (
    <TrackingOff
      kind="checks"
      onOn={() => {
        recheck();
        onRefresh();
      }}
    />
  );
  // Off with nothing recorded: the card keeps its heading, without an empty table.
  if (off && !checks)
    return (
      <div className="ui-page-stack">
        <Card
          icon={<Activity size={16} />}
          tone="blue"
          title="Monitoring history"
          subtitle="Every check OpenManage ran, newest first."
        >
          {off}
        </Card>
      </div>
    );
  return (
    <div className="ui-page-stack">
      {off}
      <div className="ui-home-kpis">
        <KpiTile
          compact
          label="Passed"
          value={checks ? uptime + "%" : "-"}
          icon={<CircleCheck size={16} />}
          tone="green"
          footer={
            <span>
              {passed} of {checks} checks passed
            </span>
          }
        />
        <KpiTile
          compact
          label="Checks recorded"
          value={checks}
          icon={<Activity size={16} />}
          tone="blue"
          footer={<span>in history</span>}
        />
        <KpiTile
          compact
          label="Devices watched"
          value={devices}
          icon={<Router size={16} />}
          tone="indigo"
          footer={<span>{devices ? "Per-device history below" : "No checks yet"}</span>}
        />
        <KpiTile
          compact
          label="Last check"
          value={last ? timeAgo(last.finished_at) : "-"}
          icon={<Clock size={16} />}
          tone="violet"
          footer={<span>{last ? last.device_name : "Waiting for the first check"}</span>}
        />
      </div>
      <Card
        icon={<Activity size={16} />}
        tone="blue"
        title="Monitoring history"
        subtitle="Every check OpenManage ran, newest first."
        action={<RefreshButton onRefresh={onRefresh} />}
      >
        <DataTable
          rows={monitorHistory}
          rowKey={(c) => c.id}
          empty={
            checks ? undefined : (
              <EmptyState picture="activity" tone="blue" title="No checks recorded yet." />
            )
          }
          columns={[
            {
              key: "device",
              label: "Device",
              className: "ui-table-name",
              render: (c) => <b>{c.device_name}</b>,
            },
            {
              key: "result",
              label: "Result",
              render: (c) => <StatusPill tone={tone[c.status]}>{statusText[c.status]}</StatusPill>,
            },
            { key: "detail", label: "Detail", render: (c) => c.reason || "-" },
            { key: "finished", label: "Finished", render: (c) => timeAgo(c.finished_at) },
            {
              key: "duration",
              label: "Duration",
              className: "num",
              render: (c) => c.duration_ms + " ms",
            },
          ]}
        />
      </Card>
    </div>
  );
}
