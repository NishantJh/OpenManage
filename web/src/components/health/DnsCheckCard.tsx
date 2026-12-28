import { useEffect, useState } from "react";
import { ShieldCheck } from "lucide-react";
import { apiJSON } from "../../api";
import type { DnsCheckRun, DnsTools } from "../../types";
import { Button, Callout, Card, Loading, TextInput } from "../ui";

const tone = { ok: "ok", warn: "warn", unknown: "info" } as const;

export default function DnsCheckCard() {
  const [network, setNetwork] = useState("");
  const [run, setRun] = useState<DnsCheckRun | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let live = true;
    apiJSON<DnsTools>("/api/dns-tools", "GET", undefined, "Could not load the router address")
      // Keep an address the person already typed. With no router the field stays empty.
      .then((d) => live && setNetwork((typed) => typed || d.router_address))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, []);

  async function check() {
    setBusy(true);
    setError("");
    try {
      setRun(
        await apiJSON<DnsCheckRun>(
          "/api/dns-tools/check",
          "POST",
          { network },
          "Could not check DNS",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not check DNS");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card
      icon={<ShieldCheck size={16} />}
      tone="slate"
      title="DNS leak and hijack check"
      subtitle="Runs from the OpenManage server. Browsers with their own secure DNS are not checked."
    >
      <div className="ui-page-stack">
        <div className="ui-controls-row">
          <TextInput
            label="Your DNS server"
            value={network}
            onChange={setNetwork}
            placeholder="192.168.1.1"
            help="The address your devices use, usually your router."
          />
          <Button variant="primary" busy={busy} onClick={check}>
            {busy ? "Checking…" : "Check DNS"}
          </Button>
        </div>
        {busy && <Loading label="Asking test questions…" />}
        {error && <Callout tone="warn">{error}</Callout>}
        {run?.findings.map((f) => (
          <Callout key={f.key} tone={tone[f.status]} title={f.title}>
            {f.detail}
          </Callout>
        ))}
        {run && (
          <p className="field-help">
            Owner names:{" "}
            <a href="https://db-ip.com" target="_blank" rel="noreferrer">
              IP Geolocation by DB-IP
            </a>
            .
          </p>
        )}
      </div>
    </Card>
  );
}
