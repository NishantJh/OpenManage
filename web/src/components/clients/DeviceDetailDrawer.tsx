import { useEffect, useState } from "react";
import { AlertTriangle, Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../../api";
import { navigate } from "../../nav";
import { resolvePath } from "../../attentionTarget";
import type { ClientDiagnosis, DiagVerdict } from "../../types";
import {
  BottomSheet,
  Button,
  Callout,
  DataTable,
  Disclosure,
  Drawer,
  EmptyState,
  PHONE_QUERY,
  Segmented,
  Skeleton,
  StatusPill,
  fullTime,
  useMediaQuery,
} from "../ui";
import { useDiagnosis } from "./useDiagnosis";
import DataTab from "./DataTab";
import RoamsTab from "./RoamsTab";
import SitesTab from "./SitesTab";
import { buildSignalGeometry, summarizeSignal, type ClientSignalPoint } from "./signalSeries";

type DetailTab = "signal" | "roams" | "data" | "sites" | "diagnosis";
type SignalRange = "24h" | "7d";

const verdictTone: Record<string, "warn" | "info"> = { warning: "warn", note: "info" };
const verdictLabel: Record<string, string> = { warning: "Warning", note: "Note" };

const signalCache = new Map<string, { at: number; points: ClientSignalPoint[] }>();
const SIGNAL_CACHE_TTL_MS = 60_000;

function VerdictRow({ verdict }: { verdict: DiagVerdict }) {
  return (
    <li className="ui-stack">
      <div className="ui-cluster">
        <StatusPill tone={verdictTone[verdict.severity] ?? "info"}>
          {verdictLabel[verdict.severity] ?? "Note"}
        </StatusPill>
        <span>{verdict.text}</span>
      </div>
      {verdict.evidence.figures && verdict.evidence.figures.length > 0 && (
        <Disclosure title="Evidence" count={verdict.evidence.figures.length}>
          <ul className="ui-stack">
            {verdict.evidence.figures.map((f, i) => (
              <li key={i}>
                {f.label}:{" "}
                <b>
                  {f.value}
                  {f.unit ? " " + f.unit : ""}
                </b>
              </li>
            ))}
          </ul>
        </Disclosure>
      )}
    </li>
  );
}

function DiagnosisPanel({ d, onClose }: { d: ClientDiagnosis; onClose: () => void }) {
  const next = d.next;
  const facts = [
    {
      ap: d.device_name || "Unknown",
      room: d.room_name || "Unknown",
      signal: d.signal_dbm === undefined ? "Unknown" : `${d.signal_dbm} dBm`,
      connected: d.connected_since ? fullTime(d.connected_since) : "Unknown",
      roams: `${d.roams_24h} in 24 h · ${d.roams_7d} in 7 d`,
      drops: `${d.disconnects_24h}`,
      pingpong: `${d.ping_pong_24h}`,
      lease: d.lease_known ? "Yes" : "No",
    },
  ];
  return (
    <div className="ui-stack">
      {next ? (
        <Callout tone="info" icon={<Info size={15} />} title="Recommended next step">
          <span>{next.text}</span>
          {next.action && (
            <div className="ui-inline-actions">
              <Button
                size="sm"
                variant="primary"
                onClick={() => {
                  onClose();
                  navigate(resolvePath(next.action!.path));
                }}
              >
                {next.action.label}
              </Button>
            </div>
          )}
        </Callout>
      ) : (
        <Callout tone="ok" icon={<Info size={15} />}>
          No obvious Wi-Fi problem was found for this device.
        </Callout>
      )}
      {d.verdicts.length > 0 && (
        <ul className="ui-stack">
          {d.verdicts.map((v, i) => (
            <VerdictRow key={v.code + i} verdict={v} />
          ))}
        </ul>
      )}
      <DataTable
        rows={facts}
        rowKey={() => d.client_id}
        empty="No facts."
        columns={[
          { key: "ap", label: "Access point", render: (r) => r.ap },
          { key: "room", label: "Room", render: (r) => r.room },
          { key: "signal", label: "Signal", render: (r) => r.signal },
          { key: "roams", label: "Roams", render: (r) => r.roams },
          { key: "drops", label: "Drops (24 h)", render: (r) => r.drops },
        ]}
      />
    </div>
  );
}

function SignalTab({ clientId, simple }: { clientId: string; simple: boolean }) {
  const [range, setRange] = useState<SignalRange>("24h");
  const [points, setPoints] = useState<ClientSignalPoint[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    const key = `${clientId}:${range}`;
    const hit = signalCache.get(key);
    if (reloadTick === 0 && hit && Date.now() - hit.at < SIGNAL_CACHE_TTL_MS) {
      setPoints(hit.points);
      setLoading(false);
      setError("");
      return;
    }
    let alive = true;
    setLoading(true);
    setError("");
    apiJSON<{ points?: ClientSignalPoint[] }>(
      `/api/wifi-clients/${encodeURIComponent(clientId)}/signal?range=${range}`,
      "GET",
      undefined,
      "Could not load signal history",
    )
      .then((res) => {
        if (!alive) return;
        const pts = res?.points ?? [];
        signalCache.set(key, { at: Date.now(), points: pts });
        setPoints(pts);
      })
      .catch((e) => {
        if (alive) setError(e instanceof Error ? e.message : "Could not load signal history");
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [clientId, range, reloadTick]);

  const summary = summarizeSignal(points, range);
  const geom = buildSignalGeometry(points, 320, 96);
  const tone =
    summary.band === "good"
      ? "ok"
      : summary.band === "ok"
        ? "info"
        : summary.band === "weak"
          ? "warn"
          : "mute";

  return (
    <div className="ui-stack">
      <div className="ui-cluster">
        <Segmented
          label="Signal window"
          value={range}
          onChange={setRange}
          options={[
            { value: "24h", label: "24 hours" },
            { value: "7d", label: "7 days" },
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
      {loading && !error && <Skeleton rows={3} label="Loading signal history" />}
      {!loading && !error && summary.band === "none" && (
        <EmptyState tone="slate" title="No signal readings yet for this device." />
      )}
      {!loading && !error && summary.band !== "none" && (
        <>
          <div className="ui-cluster">
            <StatusPill tone={tone}>{summary.label}</StatusPill>
            <span>{summary.sentence}</span>
          </div>
          {!simple && (
            <>
              <svg
                viewBox="0 0 320 96"
                width="100%"
                height="96"
                role="img"
                aria-label={`Signal history over ${range}: latest ${summary.latestMedian} dBm`}
              >
                {geom.band && (
                  <polygon points={geom.band} fill="var(--primary-soft)" opacity="0.6" />
                )}
                {geom.line && (
                  <polyline
                    points={geom.line}
                    fill="none"
                    stroke="var(--primary)"
                    strokeWidth="2"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  />
                )}
              </svg>
              <DataTable
                rows={[
                  {
                    id: "stats",
                    median: `${summary.latestMedian} dBm`,
                    range: `${summary.minDbm} to ${summary.maxDbm} dBm`,
                    rate: summary.avgLinkRate != null ? `${summary.avgLinkRate} Mbit/s` : "Unknown",
                    retries: summary.avgRetryPct != null ? `${summary.avgRetryPct}%` : "Unknown",
                  },
                ]}
                rowKey={(r) => r.id}
                empty="No readings."
                columns={[
                  { key: "median", label: "Latest median", render: (r) => r.median },
                  { key: "range", label: "Min / max", render: (r) => r.range },
                  { key: "rate", label: "Link rate", render: (r) => r.rate },
                  { key: "retries", label: "Retries", render: (r) => r.retries },
                ]}
              />
            </>
          )}
        </>
      )}
    </div>
  );
}

export default function DeviceDetailDrawer({
  clientId,
  label,
  simple = false,
  isAdmin = false,
  initialTab = "signal",
  onClose,
}: {
  clientId: string;
  label: string;
  simple?: boolean;
  isAdmin?: boolean;
  initialTab?: DetailTab;
  onClose: () => void;
}) {
  const phone = useMediaQuery(PHONE_QUERY);
  const [tab, setTab] = useState<DetailTab>(initialTab);
  const { state, reload } = useDiagnosis(clientId, true);

  const body = (
    <div className="ui-page-stack">
      <Segmented
        label="Device detail sections"
        value={tab}
        onChange={setTab}
        options={[
          { value: "signal", label: "Signal" },
          { value: "roams", label: "Roams" },
          { value: "data", label: "Data" },
          { value: "sites", label: "Sites" },
          { value: "diagnosis", label: "Why & health" },
        ]}
      />
      {tab === "signal" && <SignalTab clientId={clientId} simple={simple} />}
      {tab === "roams" && <RoamsTab clientId={clientId} simple={simple} />}
      {tab === "data" && <DataTab clientId={clientId} simple={simple} onClose={onClose} />}
      {tab === "sites" && <SitesTab clientId={clientId} isAdmin={isAdmin} onClose={onClose} />}
      {tab === "diagnosis" && (
        <>
          {state.phase === "loading" && <Skeleton rows={4} label="Diagnosing this device" />}
          {state.phase === "error" && (
            <Callout tone="warn" icon={<AlertTriangle size={15} />}>
              <span>{state.message}</span>
              <div className="ui-inline-actions">
                <Button size="sm" onClick={() => void reload()}>
                  Retry
                </Button>
              </div>
            </Callout>
          )}
          {state.phase === "ready" && <DiagnosisPanel d={state.data} onClose={onClose} />}
        </>
      )}
    </div>
  );

  if (phone) {
    return (
      <BottomSheet title={label || "Device"} onClose={onClose}>
        {body}
      </BottomSheet>
    );
  }
  return (
    <Drawer title={label || "Device"} onClose={onClose}>
      {body}
    </Drawer>
  );
}
