import { useId } from "react";
import { RefreshCw, X } from "lucide-react";
import type { Device, HealthDetail, HealthNet, HealthResponse, HealthStorage } from "../types";
import { netRows } from "./healthNet";
import { plainError } from "../plainError";
import { Loading, Button, FineTune, useDialog, shortTime } from "./ui";

const mb = (kb: number) => (kb / 1024).toFixed(kb >= 10240 ? 0 : 1) + " MB";
const store = (s: HealthStorage) => s.used_percent + "% of " + mb(s.size_kb);

function DetailPanel({ d }: { d: HealthDetail }) {
  const rows: [string, string][] = [];
  if (d.mem_total_kb > 0)
    rows.push(["Memory", d.mem_used_percent + "% used of " + mb(d.mem_total_kb)]);
  if (d.load && d.load.length === 3)
    rows.push([
      "CPU load (1/5/15 min)",
      d.load.map((v) => v.toFixed(2)).join(" / ") + (d.cpus ? " · " + d.cpus + " cores" : ""),
    ]);
  if (d.temperature_c !== undefined) rows.push(["Temperature", d.temperature_c.toFixed(1) + " °C"]);
  if (d.overlay) rows.push(["Flash (overlay)", store(d.overlay)]);
  if (d.tmp) rows.push(["/tmp", store(d.tmp)]);
  return (
    <section className="health-result">
      <div className="health-result-head">
        <div>
          <b>Resources</b>
        </div>
      </div>
      {d.warnings && d.warnings.length > 0 && (
        <p className="health-error">{d.warnings.join(" · ")}</p>
      )}
      <dl className="health-detail">
        {rows.map(([k, v]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
        {d.services && d.services.length > 0 && (
          <div>
            <dt>Services</dt>
            <dd>
              {d.services
                .map((s) => s.name + ": " + (s.running ? "running" : "stopped"))
                .join(" · ")}
            </dd>
          </div>
        )}
      </dl>
    </section>
  );
}

function NetworkPanel({
  net,
  busy,
  failed,
}: {
  net: HealthNet | null;
  busy: boolean;
  failed: boolean;
}) {
  return (
    <section className="health-result" aria-label="Network checks">
      <div className="health-result-head">
        <div>
          <b>Network</b>
        </div>
      </div>
      {busy && (
        <p className="health-net-wait">
          <Loading label="Checking the internet, name lookups and clock…" />
        </p>
      )}
      {failed && !busy && (
        <p className="health-error">The network checks could not run on this device.</p>
      )}
      {net && (net.findings ?? []).length === 0 && !busy && (
        <p className="muted">Nothing to report.</p>
      )}
      {net && (
        <ul className="health-net">
          {(net.findings ?? []).map((f) => (
            <li key={f.id} className={"health-net-" + f.severity}>
              <span className="health-net-dot" aria-hidden />
              <div>
                <b>{f.title}</b>
                {f.fix && <small>{f.fix}</small>}
              </div>
            </li>
          ))}
        </ul>
      )}
      {net && (
        <FineTune items={netRows(net).map(([k]) => k)}>
          <dl className="health-detail">
            {netRows(net).map(([k, v]) => (
              <div key={k}>
                <dt>{k}</dt>
                <dd>{v}</dd>
              </div>
            ))}
          </dl>
        </FineTune>
      )}
    </section>
  );
}

export default function HealthModal({
  healthDevice,
  healthResult,
  healthBusy,
  net,
  netBusy,
  netFailed,
  onClose,
  onRunAgain,
}: {
  healthDevice: Device;
  healthResult: HealthResponse | null;
  healthBusy: boolean;
  net: HealthNet | null;
  netBusy: boolean;
  netFailed: boolean;
  onClose: () => void;
  onRunAgain: () => void;
}) {
  const titleId = useId(),
    dialogRef = useDialog<HTMLDivElement>(onClose);
  return (
    <div
      className="overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="modal health-modal"
      >
        <div className="modal-head">
          <div>
            <div className="eyebrow">READ-ONLY DEVICE DIAGNOSTICS</div>
            <h2 id={titleId}>
              {healthResult ? "Health check results" : "Checking " + healthDevice.name}
            </h2>
            <p>
              {healthDevice.name} · {healthDevice.address} · SSH only, no configuration changes
            </p>
          </div>
          <Button variant="icon" ariaLabel="Close" icon={<X size={16} />} onClick={onClose} />
        </div>
        {healthBusy ? (
          <div className="health-loading">
            <Loading label="Connecting to the enrolled device and collecting diagnostics…" />
          </div>
        ) : healthResult ? (
          <>
            <div
              className={
                "health-summary " + (healthResult.status === "online" ? "healthy" : "degraded")
              }
            >
              <span className="health-dot" />
              <b>
                {healthResult.status === "online"
                  ? "Device reachable"
                  : "Some checks need attention"}
              </b>
              <small>Checked {shortTime(healthResult.checked_at)}</small>
            </div>
            <div className="health-results">
              {healthResult.detail && <DetailPanel d={healthResult.detail} />}
              <NetworkPanel net={net} busy={netBusy} failed={netFailed} />
              {healthResult.results.map((item) => (
                <section className="health-result" key={item.name}>
                  <div className="health-result-head">
                    <div>
                      <b>{item.label}</b>
                    </div>
                    <span className={"health-pill " + item.status}>
                      {item.status === "ok" ? "Passed" : "Failed"} · {item.duration_ms} ms
                    </span>
                  </div>
                  {item.output && (
                    <details className="health-raw">
                      <summary>Technical details</summary>
                      <pre>{item.output}</pre>
                    </details>
                  )}
                  {item.error && <p className="health-error">{plainError(item.error)}</p>}
                </section>
              ))}
            </div>
          </>
        ) : (
          <p>No results are available.</p>
        )}
        <div className="modal-actions">
          <Button variant="secondary" onClick={onClose}>
            Close
          </Button>
          {healthResult && (
            <Button
              variant="primary"
              icon={<RefreshCw size={15} />}
              onClick={onRunAgain}
              disabled={healthBusy}
            >
              Run again
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}
