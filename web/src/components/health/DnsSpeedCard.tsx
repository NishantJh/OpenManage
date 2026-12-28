import { useEffect, useState } from "react";
import { Gauge } from "lucide-react";
import { apiJSON } from "../../api";
import type { DnsProtocol, DnsSpeedResult, DnsSpeedRun, DnsTools } from "../../types";
import { Button, Callout, Card, Chips, DataTable, FineTune, Loading } from "../ui";
import DnsOwnServers from "./DnsOwnServers";
import { protocolLabel, rankDns } from "./dnsRank";

type Filter = "all" | DnsProtocol;

// Enough to see the winners; the rest is one tap away.
const TOP = 10;

const ms = (v: number | null) => (v === null ? "–" : v + " ms");

export default function DnsSpeedCard() {
  const [tools, setTools] = useState<DnsTools | null>(null);
  const [loadError, setLoadError] = useState("");
  const [run, setRun] = useState<DnsSpeedRun | null>(null);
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

  async function test() {
    setBusy(true);
    setError("");
    try {
      setRun(
        await apiJSON<DnsSpeedRun>(
          "/api/dns-tools/speed",
          "POST",
          undefined,
          "Could not run the speed test",
        ),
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

  const ranked = rankDns(run?.results ?? []);
  // A plain time is not trustworthy while port 53 is taken over.
  const best = ranked.find(
    (r) => r.uncached_ms !== null && !(run?.intercepted && r.protocol === "plain"),
  );
  const rows = ranked.filter((r) => filter === "all" || r.protocol === filter);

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
        {busy && <Loading label="Timing each server. This takes under a minute…" />}
        {error && <Callout tone="warn">{error}</Callout>}
        {run?.intercepted && (
          <Callout tone="warn" title="Plain DNS is intercepted here">
            Your router or provider answers port 53 itself, so Plain rows do not show the server
            named. HTTPS, TLS and QUIC rows are true.
          </Callout>
        )}
        {run && best && (
          <Callout tone="ok">
            Fastest for new names: {best.name} ({protocolLabel[best.protocol]}),{" "}
            {ms(best.uncached_ms)}.
          </Callout>
        )}
        {run && (
          <>
            <Chips
              items={(["all", "plain", "https", "tls", "quic"] as const).map((k) => ({
                key: k,
                label: k === "all" ? "All" : protocolLabel[k],
              }))}
              value={filter}
              onChange={setFilter}
            />
            <DataTable<DnsSpeedResult>
              ariaLabel="DNS speed results"
              rows={all ? rows : rows.slice(0, TOP)}
              rowKey={(r) => r.name + r.protocol + r.address}
              empty="No server of this type was tested."
              columns={[
                { key: "name", label: "Server", render: (r) => <b>{r.name}</b> },
                { key: "protocol", label: "Type", render: (r) => protocolLabel[r.protocol] },
                { key: "uncached_ms", label: "New name", render: (r) => ms(r.uncached_ms) },
                { key: "median_ms", label: "Cached name", render: (r) => ms(r.median_ms) },
                {
                  key: "error",
                  label: "Result",
                  render: (r) => r.error || `${r.answered} of ${r.total} answered`,
                },
              ]}
            />
            {rows.length > TOP && (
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
