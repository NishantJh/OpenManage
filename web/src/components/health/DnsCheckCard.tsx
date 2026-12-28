import { useEffect, useState } from "react";
import { ShieldCheck } from "lucide-react";
import { apiJSON, apiStream } from "../../api";
import type { DnsCheckEvent, DnsFinding, DnsTools } from "../../types";
import { Button, Callout, Card, Loading, TextInput } from "../ui";

const tone = { ok: "ok", warn: "warn", unknown: "info" } as const;

// What one run asks, in order.
const CHECKS =
  "Checks: whether something takes over plain DNS, whether Cloudflare and Google are really the ones answering, where your DNS server's questions reach the internet, and whether made-up names get an address.";

export default function DnsCheckCard() {
  const [network, setNetwork] = useState("");
  const [found, setFound] = useState<DnsFinding[]>([]);
  const [step, setStep] = useState("");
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
    setFound([]);
    setStep("Starting the check");
    try {
      await apiStream<DnsCheckEvent>(
        "/api/dns-tools/check",
        "POST",
        { network },
        (e) => {
          if (e.type === "step") setStep(e.text);
          if (e.type === "finding") setFound((f) => [...f, e.finding]);
        },
        "Could not check DNS",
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
        {busy && <Loading label={`${step}… (${found.length} of 4 done)`} />}
        {error && <Callout tone="warn">{error}</Callout>}
        {!busy && !found.length && <p className="field-help">{CHECKS}</p>}
        {found.map((f) => (
          <Callout key={f.key} tone={tone[f.status]} title={f.title}>
            {f.detail}
          </Callout>
        ))}
        {found.length > 0 && (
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
