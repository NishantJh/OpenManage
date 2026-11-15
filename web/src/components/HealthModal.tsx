import { useId } from "react";
import { RefreshCw } from "lucide-react";
import type { Device, HealthDetail, HealthResponse, HealthStorage } from "../types";
import { plainError } from "../plainError";
import { useDialog, shortTime } from "./ui";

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
          <small>health_detail</small>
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

export default function HealthModal({
  healthDevice,
  healthResult,
  healthBusy,
  onClose,
  onRunAgain,
}: {
  healthDevice: Device;
  healthResult: HealthResponse | null;
  healthBusy: boolean;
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
          <button type="button" className="close" aria-label="Close" onClick={() => onClose()}>
            ×
          </button>
        </div>
        {healthBusy ? (
          <div className="health-loading">
            <RefreshCw size={18} /> Connecting to the enrolled device and collecting diagnostics…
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
              {healthResult.results.map((item) => (
                <section className="health-result" key={item.name}>
                  <div className="health-result-head">
                    <div>
                      <b>{item.label}</b>
                      <small>{item.name}</small>
                    </div>
                    <span className={"health-pill " + item.status}>
                      {item.status === "ok" ? "Passed" : "Failed"} · {item.duration_ms} ms
                    </span>
                  </div>
                  {item.output && <pre>{item.output}</pre>}
                  {item.error && <p className="health-error">{plainError(item.error)}</p>}
                </section>
              ))}
            </div>
          </>
        ) : (
          <p>No results are available.</p>
        )}
        <div className="modal-actions">
          <button className="secondary" onClick={() => onClose()}>
            Close
          </button>
          {healthResult && (
            <button className="primary" onClick={onRunAgain} disabled={healthBusy}>
              <RefreshCw size={15} /> Run again
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
