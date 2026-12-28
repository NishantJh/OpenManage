import { useEffect, useState } from "react";
import { Gauge } from "lucide-react";
import { apiJSON, apiStream } from "../../api";
import type {
  DnsInterceptCause,
  DnsProtocol,
  DnsServer,
  DnsSpeedEvent,
  DnsSpeedResult,
  DnsTools,
} from "../../types";
import { Button, Callout, Card, Chips, DataTable, FineTune, Loading } from "../ui";
import DnsOwnServers from "./DnsOwnServers";
import { protocolLabel, rankDns } from "./dnsRank";

type Filter = "all" | DnsProtocol;
const PROTOCOLS = ["plain", "https", "tls", "quic"] as const;

// Enough to see the winners; the rest is one tap away.
const TOP = 10;

type Row = DnsServer & { now?: boolean; result?: DnsSpeedResult };
type Run = {
  rows: Row[];
  intercepted: boolean;
  cause: DnsInterceptCause;
  to: string;
  done: boolean;
};

const time = (r: Row, pick: "uncached_ms" | "median_ms") => {
  const v = r.result?.hijacked ? null : r.result?.[pick];
  return v === null || v === undefined ? "–" : v + " ms";
};

function resultText(r: Row, running: boolean) {
  const out = r.result;
  if (!out) return r.now && running ? "Trying now…" : running ? "Waiting" : "Not tested";
  if (out.hijacked) return "Not tested: port 53 is taken over";
  return out.error || `${out.answered} of ${out.total} answered`;
}

function interceptText(run: Run) {
  if (run.cause === "router")
    return `Your router sends all plain DNS to ${run.to ? "the DNS server at " + run.to : "its own DNS server"}. This is normal for ad blocking or AdGuard Home.`;
  if (run.cause === "beyond")
    return "Your router has no rule that takes over port 53, so it is likely your internet provider or another box in between.";
  return "Your router or provider answers port 53 itself.";
}

// What a run will ask, shown before the first one.
function TestPlan({ tools }: { tools: DnsTools }) {
  const router: DnsServer[] = tools.router_address
    ? [{ name: "Your router", protocol: "plain", address: tools.router_address }]
    : [];
  const servers = [...router, ...tools.custom, ...tools.servers];
  return (
    <div>
      <p>
        <b>Will be tested</b>
        {tools.router_address && " (plus your internet provider's servers, read from your router)"}
      </p>
      {PROTOCOLS.map((p) => {
        const names = servers.filter((s) => s.protocol === p).map((s) => s.name);
        return names.length ? (
          <p key={p} className="field-help">
            <b>
              {protocolLabel[p]} ({names.length}):
            </b>{" "}
            {[...new Set(names)].join(", ")}
          </p>
        ) : null;
      })}
    </div>
  );
}

export default function DnsSpeedCard() {
  const [tools, setTools] = useState<DnsTools | null>(null);
  const [loadError, setLoadError] = useState("");
  const [run, setRun] = useState<Run | null>(null);
  const [step, setStep] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [filter, setFilter] = useState<Filter>("all");
  const [all, setAll] = useState(false);

  function load() {
    setLoadError("");
    return apiJSON<DnsTools>("/api/dns-tools", "GET", undefined, "Could not load the DNS list")
      .then(setTools)
      .catch((e: Error) => setLoadError(e.message));
  }
  useEffect(() => {
    void load();
  }, []);

  function hear(e: DnsSpeedEvent) {
    if (e.type === "step") return setStep(e.text);
    if (e.type === "plan")
      return setRun({
        rows: e.servers,
        intercepted: e.intercepted,
        cause: e.cause,
        to: e.to,
        done: false,
      });
    if (e.type === "done") return setRun((r) => r && { ...r, done: true });
    const patch = e.type === "start" ? { now: true } : { now: false, result: e.result };
    setRun(
      (r) => r && { ...r, rows: r.rows.map((x, i) => (i === e.index ? { ...x, ...patch } : x)) },
    );
  }

  async function test() {
    setBusy(true);
    setError("");
    setRun(null);
    setStep("Starting the test");
    try {
      await apiStream<DnsSpeedEvent>(
        "/api/dns-tools/speed",
        "POST",
        undefined,
        hear,
        "Could not run the speed test",
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not run the speed test");
    } finally {
      setBusy(false);
    }
  }

  async function save(servers: { name: string; address: string }[]) {
    const out = await apiJSON<{ custom: DnsTools["custom"] }>(
      "/api/dns-tools/servers",
      "PUT",
      { servers },
      "Could not save your DNS servers",
    );
    setTools((t) => (t ? { ...t, custom: out.custom } : t));
  }

  const finished = !!run?.done;
  // While it runs the list keeps its order, so a row never jumps; the ranking comes at the end.
  let ordered = run?.rows ?? [];
  if (finished) {
    const byResult = new Map(ordered.map((r) => [r.result!, r]));
    ordered = rankDns([...byResult.keys()]).map((r) => byResult.get(r)!);
  }
  const rows = ordered.filter((r) => filter === "all" || r.protocol === filter);
  const shown = finished && !all ? rows.slice(0, TOP) : rows;
  const best = finished
    ? ordered.find((r) => !r.result?.hijacked && r.result?.uncached_ms != null)
    : undefined;
  const tested = run?.rows.filter((r) => r.result).length ?? 0;
  const trying = run?.rows
    .filter((r) => r.now)
    .map((r) => `${r.name} (${protocolLabel[r.protocol]})`)
    .join(", ");
  const progress = run
    ? `${tested} of ${run.rows.length} done.${trying ? " Trying " + trying : ""}`
    : step + "…";

  return (
    <Card
      icon={<Gauge size={16} />}
      tone="indigo"
      title="DNS speed test"
      subtitle="The OpenManage server asks each DNS server directly, skipping your current DNS setup."
      action={
        <Button variant="primary" size="sm" busy={busy} onClick={test}>
          {busy ? "Testing…" : run ? "Test again" : "Test speed"}
        </Button>
      }
    >
      <div className="ui-page-stack">
        {busy && <Loading label={progress} />}
        {error && <Callout tone="warn">{error}</Callout>}
        {run?.intercepted && (
          <Callout
            tone={run.cause === "router" ? "info" : "warn"}
            title={
              run.cause === "router"
                ? "Your router handles all plain DNS"
                : "Plain DNS is intercepted here"
            }
          >
            {interceptText(run)} Plain internet servers are not tested: the same server would answer
            them all. HTTPS, TLS and QUIC results are true.
          </Callout>
        )}
        {best && (
          <Callout tone="ok">
            Fastest for new names: {best.name} ({protocolLabel[best.protocol]}),{" "}
            {time(best, "uncached_ms")}.
          </Callout>
        )}
        {!run && !busy && tools && <TestPlan tools={tools} />}
        {run && (
          <>
            <Chips
              items={(["all", ...PROTOCOLS] as const).map((k) => ({
                key: k,
                label: k === "all" ? "All" : protocolLabel[k],
              }))}
              value={filter}
              onChange={setFilter}
            />
            <DataTable<Row>
              ariaLabel="DNS speed results"
              rows={shown}
              rowKey={(r) => r.name + r.protocol + r.address}
              empty="No server of this type was tested."
              columns={[
                { key: "name", label: "Server", render: (r) => <b>{r.name}</b> },
                { key: "protocol", label: "Type", render: (r) => protocolLabel[r.protocol] },
                { key: "uncached_ms", label: "New name", render: (r) => time(r, "uncached_ms") },
                { key: "median_ms", label: "Cached name", render: (r) => time(r, "median_ms") },
                { key: "error", label: "Result", render: (r) => resultText(r, busy) },
              ]}
            />
            {finished && rows.length > TOP && (
              <Button variant="secondary" size="sm" onClick={() => setAll((v) => !v)}>
                {all ? "Show the fastest " + TOP : "Show all " + rows.length}
              </Button>
            )}
          </>
        )}
        <p className="field-help">
          New name is real lookup speed: no cache can hold it. Times are from the OpenManage server,
          so a phone on Wi-Fi adds its own delay.
          {tools && ` Popular server list from ${tools.list_updated}, checked monthly.`}
        </p>
        {loadError && (
          <Callout tone="warn">
            {loadError}
            <Button variant="secondary" size="sm" onClick={() => load()}>
              Retry
            </Button>
          </Callout>
        )}
        {!tools && !loadError && <Loading label="Loading the server list…" />}
        {tools && (
          <FineTune items={["Your own servers"]} count={tools.custom.length}>
            <DnsOwnServers servers={tools.custom} onSave={save} />
          </FineTune>
        )}
      </div>
    </Card>
  );
}
