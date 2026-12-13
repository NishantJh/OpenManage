import { useEffect, useState } from "react";
import { AlertTriangle, Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../../api";
import { Button, Callout, DataTable, EmptyState, Skeleton, StatusPill, timeAgo } from "../ui";

type RoamItem = {
  from_device_id?: string;
  from_device_name?: string;
  to_device_id?: string;
  to_device_name?: string;
  signal_dbm: number | null;
  bounce: boolean;
  at: string;
};

type APTime = {
  device_id: string;
  device_name: string;
  seconds: number;
};

type ClientRoamsResponse = {
  client_id: string;
  window_days: number;
  excluded: boolean;
  roam_count: number;
  roams_per_day: number;
  ping_pong_count: number;
  drops: number;
  time_on_ap: APTime[];
  roams: RoamItem[];
};

const roamsCache = new Map<string, { at: number; data: ClientRoamsResponse }>();
const ROAMS_CACHE_TTL_MS = 60_000;

function formatDwell(seconds: number): string {
  if (seconds < 60) return "< 1 min";
  const mins = Math.round(seconds / 60);
  if (mins < 60) return `${mins} min`;
  const hrs = Math.floor(mins / 60);
  const rem = mins % 60;
  return rem > 0 ? `${hrs} h ${rem} m` : `${hrs} h`;
}

export default function RoamsTab({ clientId, simple }: { clientId: string; simple: boolean }) {
  const [data, setData] = useState<ClientRoamsResponse | null>(() => {
    const hit = roamsCache.get(clientId);
    return hit && Date.now() - hit.at < ROAMS_CACHE_TTL_MS ? hit.data : null;
  });
  const [loading, setLoading] = useState(!data);
  const [error, setError] = useState("");
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    const hit = roamsCache.get(clientId);
    if (reloadTick === 0 && hit && Date.now() - hit.at < ROAMS_CACHE_TTL_MS) {
      setData(hit.data);
      setLoading(false);
      setError("");
      return;
    }
    let alive = true;
    setLoading(true);
    setError("");
    apiJSON<ClientRoamsResponse>(
      `/api/wifi-clients/${encodeURIComponent(clientId)}/roams`,
      "GET",
      undefined,
      "Could not load roam history",
    )
      .then((res) => {
        if (!alive) return;
        roamsCache.set(clientId, { at: Date.now(), data: res });
        setData(res);
      })
      .catch((e) => {
        if (alive) setError(e instanceof Error ? e.message : "Could not load roam history");
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [clientId, reloadTick]);

  if (error) {
    return (
      <Callout tone="error" icon={<AlertTriangle size={15} />}>
        <span>{error}</span>
        <Button size="sm" variant="secondary" onClick={() => setReloadTick((n) => n + 1)}>
          <RefreshCw size={14} /> Retry
        </Button>
      </Callout>
    );
  }
  if (loading || !data) return <Skeleton rows={3} label="Loading roam history" />;

  return (
    <div className="ui-stack">
      {data.excluded && (
        <Callout tone="info" icon={<Info size={15} />}>
          This device is excluded from roaming suggestions.
        </Callout>
      )}
      <div className="ui-cluster">
        <StatusPill tone={data.ping_pong_count > 0 ? "warn" : "ok"}>
          {data.roams_per_day} roams/day
        </StatusPill>
        {data.ping_pong_count > 0 && (
          <StatusPill tone="warn">{data.ping_pong_count} bounces</StatusPill>
        )}
        <span className="muted">Last {data.window_days} days</span>
      </div>
      {data.time_on_ap.length > 0 && (
        <DataTable
          rows={data.time_on_ap}
          rowKey={(r) => r.device_id}
          empty="No access point time recorded."
          columns={[
            { key: "ap", label: "Access point", render: (r) => r.device_name },
            { key: "time", label: "Time connected", render: (r) => formatDwell(r.seconds) },
          ]}
        />
      )}
      {data.roams.length === 0 ? (
        <EmptyState
          tone="slate"
          title={`No roams recorded in the last ${data.window_days} days.`}
        />
      ) : (
        <DataTable
          rows={data.roams}
          rowKey={(r) => `${r.at}:${r.from_device_id ?? ""}:${r.to_device_id ?? ""}`}
          empty="No roams recorded."
          columns={[
            {
              key: "move",
              label: "Move",
              render: (r) =>
                `${r.from_device_name || "Unknown"} → ${r.to_device_name || "Unknown"}`,
            },
            ...(!simple
              ? [
                  {
                    key: "sig",
                    label: "Signal",
                    render: (r: RoamItem) => (r.signal_dbm != null ? `${r.signal_dbm} dBm` : "—"),
                  },
                ]
              : []),
            {
              key: "flag",
              label: "Note",
              render: (r) => (r.bounce ? <StatusPill tone="warn">Bounce</StatusPill> : "—"),
            },
            { key: "at", label: "When", render: (r) => timeAgo(r.at) },
          ]}
        />
      )}
    </div>
  );
}
