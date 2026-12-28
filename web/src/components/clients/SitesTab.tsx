import TrackingOff from "../TrackingOff";
import { useEffect, useState } from "react";
import { AlertTriangle, Info, RefreshCw, Trash2 } from "lucide-react";
import { apiJSON } from "../../api";
import {
  Button,
  Callout,
  DataTable,
  EmptyState,
  Segmented,
  Skeleton,
  Toggle,
  useConfirm,
} from "../ui";

type SiteRow = {
  site: string;
  kind?: "name" | "owner" | "unnamed";
  up_bytes: number;
  down_bytes: number;
};

type ClientSitesResponse = {
  client_id: string;
  days: number;
  enabled: boolean;
  excluded: boolean;
  sites: SiteRow[];
};

function fmtBytes(n: number): string {
  // Zero means the router did not count this connection, not that nothing was sent.
  if (n === 0) return "–";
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

export default function SitesTab({
  clientId,
  isAdmin = false,
}: {
  clientId: string;
  isAdmin?: boolean;
}) {
  const [days, setDays] = useState<"1" | "7">("1");
  const [data, setData] = useState<ClientSitesResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);
  const { confirm, dialog } = useConfirm();

  useEffect(() => {
    let alive = true;
    setLoading(true);
    setError("");
    apiJSON<ClientSitesResponse>(
      `/api/wifi-clients/${encodeURIComponent(clientId)}/sites?days=${days}`,
      "GET",
      undefined,
      "Could not load sites visited",
    )
      .then((res) => {
        if (alive) setData(res);
      })
      .catch((e) => {
        if (alive) setError(e instanceof Error ? e.message : "Could not load sites visited");
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [clientId, days, reloadTick]);

  async function toggleExclude(next: boolean) {
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        `/api/wifi-clients/${encodeURIComponent(clientId)}/sites/exclude`,
        "PUT",
        { excluded: next },
        "Could not update preference",
      );
      setReloadTick((n) => n + 1);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not update preference");
    } finally {
      setBusy(false);
    }
  }

  async function clearAll() {
    const ok = await confirm({
      title: "Clear site history?",
      body: "This removes all stored site summaries for every device. Nothing on your router is changed.",
      confirmLabel: "Clear history",
      danger: true,
    });
    if (!ok) return;
    setBusy(true);
    setError("");
    try {
      await apiJSON("/api/usage/sites", "DELETE", undefined, "Could not clear site history");
      setReloadTick((n) => n + 1);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not clear site history");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="ui-stack">
      {error && (
        <Callout tone="error" icon={<AlertTriangle size={15} />}>
          <span>{error}</span>
          <Button size="sm" variant="secondary" onClick={() => setReloadTick((n) => n + 1)}>
            <RefreshCw size={14} /> Retry
          </Button>
        </Callout>
      )}
      {loading && !error && <Skeleton rows={3} label="Loading sites visited" />}
      {!loading && !error && data && !data.enabled && (
        <TrackingOff kind="sites" onOn={() => setReloadTick((n) => n + 1)} />
      )}
      {!loading && !error && data && data.enabled && (
        <>
          <div className="ui-cluster">
            <Segmented
              label="Sites window"
              value={days}
              onChange={setDays}
              options={[
                { value: "1", label: "Since yesterday" },
                { value: "7", label: "7 days" },
              ]}
            />
            {isAdmin && (
              <Button
                size="sm"
                variant="ghost"
                disabled={busy}
                icon={<Trash2 size={14} />}
                onClick={() => clearAll()}
              >
                Clear history
              </Button>
            )}
          </div>
          {isAdmin && (
            <Toggle
              label="Don't record sites for this device"
              checked={data.excluded}
              disabled={busy}
              onChange={(v) => toggleExclude(v)}
            />
          )}
          {data.excluded ? (
            <Callout tone="info" icon={<Info size={15} />}>
              Site history is turned off for this device.
            </Callout>
          ) : data.sites.length === 0 ? (
            <EmptyState
              tone="slate"
              title="No sites recorded yet. The list fills every 5 minutes while the device is online."
            />
          ) : (
            <>
              <p className="muted">
                Names come from your DNS server or router log. &quot;server&quot; rows show only who
                owns the address. Stored locally for 14 days only.
              </p>
              <DataTable
                rows={data.sites}
                rowKey={(r) => r.site}
                empty="No sites recorded."
                columns={[
                  {
                    key: "site",
                    label: "Site",
                    render: (r) =>
                      r.kind === "owner" || r.kind === "unnamed" ? (
                        <span className="muted">{r.site}</span>
                      ) : (
                        <code>{r.site}</code>
                      ),
                  },
                  {
                    key: "down",
                    label: "Download",
                    render: (r) => <span className="num">{fmtBytes(r.down_bytes)}</span>,
                  },
                  {
                    key: "up",
                    label: "Upload",
                    render: (r) => <span className="num">{fmtBytes(r.up_bytes)}</span>,
                  },
                  {
                    key: "total",
                    label: "Total",
                    render: (r) => (
                      <span className="num">{fmtBytes(r.down_bytes + r.up_bytes)}</span>
                    ),
                  },
                ]}
              />
            </>
          )}
        </>
      )}
      {dialog}
    </div>
  );
}
