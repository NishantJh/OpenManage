import { useEffect, useState } from "react";
import { AlertTriangle, Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../../api";
import { navigate } from "../../nav";
import {
  Button,
  Callout,
  DataTable,
  EmptyState,
  ListRow,
  PHONE_QUERY,
  Segmented,
  Skeleton,
  StatusPill,
  useMediaQuery,
} from "../ui";

type UsageDay = {
  day: string;
  down_bytes: number;
  up_bytes: number;
};

type ClientUsageDailyResponse = {
  client_id: string;
  days: number;
  enabled: boolean;
  nlbw_available: boolean;
  source: "nlbwmon" | "wifi" | "none";
  today_down_bytes: number;
  today_up_bytes: number;
  total_down_bytes: number;
  total_up_bytes: number;
  peak_hour: string | null;
  peak_bytes: number;
  daily: UsageDay[];
};

const usageCache = new Map<string, { at: number; data: ClientUsageDailyResponse }>();
const USAGE_CACHE_TTL_MS = 60_000;

function fmtBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1024;
  let u = 0;
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024;
    u++;
  }
  return `${v >= 10 ? v.toFixed(0) : v.toFixed(1)} ${units[u]}`;
}

export default function DataTab({
  clientId,
  simple,
  onClose,
}: {
  clientId: string;
  simple: boolean;
  onClose: () => void;
}) {
  const phone = useMediaQuery(PHONE_QUERY);
  const [days, setDays] = useState<"7" | "30">("7");
  const [data, setData] = useState<ClientUsageDailyResponse | null>(() => {
    const hit = usageCache.get(`${clientId}:7`);
    return hit && Date.now() - hit.at < USAGE_CACHE_TTL_MS ? hit.data : null;
  });
  const [loading, setLoading] = useState(!data);
  const [error, setError] = useState("");
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    const key = `${clientId}:${days}`;
    const hit = usageCache.get(key);
    if (reloadTick === 0 && hit && Date.now() - hit.at < USAGE_CACHE_TTL_MS) {
      setData(hit.data);
      setLoading(false);
      setError("");
      return;
    }
    let alive = true;
    setLoading(true);
    setError("");
    apiJSON<ClientUsageDailyResponse>(
      `/api/wifi-clients/${encodeURIComponent(clientId)}/usage?days=${days}`,
      "GET",
      undefined,
      "Could not load usage history",
    )
      .then((res) => {
        if (!alive) return;
        usageCache.set(key, { at: Date.now(), data: res });
        setData(res);
      })
      .catch((e) => {
        if (alive) setError(e instanceof Error ? e.message : "Could not load usage history");
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [clientId, days, reloadTick]);

  return (
    <div className="ui-stack">
      <div className="ui-cluster">
        <Segmented
          label="Usage window"
          value={days}
          onChange={setDays}
          options={[
            { value: "7", label: "7 days" },
            { value: "30", label: "30 days" },
          ]}
        />
      </div>
      {error && (
        <Callout tone="error" icon={<AlertTriangle size={15} />}>
          <span>{error}</span>
          <Button size="sm" variant="secondary" onClick={() => setReloadTick((n) => n + 1)}>
            <RefreshCw size={14} /> Retry
          </Button>
        </Callout>
      )}
      {loading && !error && <Skeleton rows={3} label="Loading data usage" />}
      {!loading && !error && data && (
        <>
          {!data.nlbw_available && data.source !== "nlbwmon" && (
            <Callout tone="info" icon={<Info size={15} />}>
              <span>
                Per-device internet totals need nlbwmon on your router. Open Usage to set it up.
              </span>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  onClose();
                  navigate("/usage");
                }}
              >
                Open Usage
              </Button>
            </Callout>
          )}
          <div className="ui-cluster">
            <StatusPill tone="info">
              Today: {fmtBytes(data.today_down_bytes + data.today_up_bytes)}
            </StatusPill>
            <StatusPill tone="ok">
              {days} days: {fmtBytes(data.total_down_bytes + data.total_up_bytes)}
            </StatusPill>
            {data.peak_hour && (
              <span className="muted">
                Peak hour:{" "}
                {new Date(data.peak_hour).toLocaleString([], {
                  month: "short",
                  day: "numeric",
                  hour: "2-digit",
                })}{" "}
                ({fmtBytes(data.peak_bytes)})
              </span>
            )}
          </div>
          {data.daily.length === 0 ? (
            <EmptyState tone="slate" title={`No data usage recorded in the last ${days} days.`} />
          ) : phone ? (
            <div className="ui-stack">
              {[...data.daily].reverse().map((r) => (
                <ListRow
                  key={r.day}
                  title={r.day}
                  subtitle={
                    simple
                      ? `Down ${fmtBytes(r.down_bytes)} · Up ${fmtBytes(r.up_bytes)}`
                      : `Down ${fmtBytes(r.down_bytes)} · Up ${fmtBytes(r.up_bytes)} · Total ${fmtBytes(r.down_bytes + r.up_bytes)}`
                  }
                />
              ))}
            </div>
          ) : (
            <DataTable
              rows={[...data.daily].reverse()}
              rowKey={(r) => r.day}
              empty="No usage recorded."
              columns={[
                { key: "day", label: "Day", render: (r) => r.day },
                { key: "down", label: "Download", render: (r) => fmtBytes(r.down_bytes) },
                { key: "up", label: "Upload", render: (r) => fmtBytes(r.up_bytes) },
                ...(!simple
                  ? [
                      {
                        key: "total",
                        label: "Total",
                        render: (r: UsageDay) => fmtBytes(r.down_bytes + r.up_bytes),
                      },
                    ]
                  : []),
              ]}
            />
          )}
        </>
      )}
    </div>
  );
}
