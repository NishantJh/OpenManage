import { useEffect, useState } from "react";
import { BarChart3, RefreshCw, Trash2 } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { MonitoringSettings, Role, UsageOverview, UsageSeriesPoint } from "../types";

type RangeKey = "24h" | "7d" | "30d";
const ranges: [RangeKey, string][] = [["24h", "24 hours"], ["7d", "7 days"], ["30d", "30 days"]];

function formatBytes(n: number): string {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return (v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)) + " " + units[i];
}

function UsageChart({ series }: { series: UsageSeriesPoint[] }) {
  const points = series.length > 140 ? series.filter((_, i) => i % Math.ceil(series.length / 140) === 0) : series;
  const w = 760, h = 190, pad = 10;
  const max = Math.max(1, ...points.flatMap(p => [p.rx_bytes, p.tx_bytes]));
  const x = (i: number) => pad + (points.length <= 1 ? 0 : i * (w - 2 * pad) / (points.length - 1));
  const y = (v: number) => h - pad - (v / max) * (h - 2 * pad);
  const path = (key: "rx_bytes" | "tx_bytes") => points.map((p, i) => `${i ? "L" : "M"}${x(i).toFixed(1)} ${y(p[key]).toFixed(1)}`).join(" ");
  const area = points.length ? `${path("rx_bytes")} L${x(points.length - 1)} ${h - pad} L${x(0)} ${h - pad} Z` : "";
  return <div className="usage-chart">
    <div className="usage-legend"><span><i className="rx" /> Down</span><span><i className="tx" /> Up</span></div>
    <svg viewBox={`0 0 ${w} ${h}`} role="img" aria-label="Bandwidth over time" preserveAspectRatio="none">
      <path className="usage-area" d={area} />
      <path className="usage-line rx" d={path("rx_bytes")} />
      <path className="usage-line tx" d={path("tx_bytes")} />
    </svg>
    <div className="usage-axis"><span>{series.length ? new Date(series[0].ts).toLocaleString() : ""}</span><span>{series.length ? new Date(series[series.length - 1].ts).toLocaleString() : ""}</span></div>
  </div>;
}

function Bars({ items, empty }: { items: { label: string; value: number }[]; empty: string }) {
  const max = Math.max(1, ...items.map(i => i.value));
  if (!items.length) return <p className="empty-line">{empty}</p>;
  return <div className="usage-bars">{items.map((i, idx) => <div className="usage-bar" key={i.label + ":" + idx}>
    <div className="usage-bar-head"><b>{i.label}</b><span>{formatBytes(i.value)}</span></div>
    <div className="usage-bar-track"><i style={{ width: Math.max(2, i.value / max * 100) + "%" }} /></div>
  </div>)}</div>;
}

// View-only usage page (B1). Interface and per-client bytes come from the monitoring loop;
// turning collection on is an administrator setting. No device is changed here.
export default function Usage({ role, onChanged }: { role: Role; onChanged: () => void }) {
  const [range, setRange] = useState<RangeKey>("24h");
  const [data, setData] = useState<UsageOverview | null>(null), [mon, setMon] = useState<MonitoringSettings | null>(null);
  const [error, setError] = useState(""), [busy, setBusy] = useState(false), [message, setMessage] = useState("");
  async function load() {
    setBusy(true); setError("");
    try { setData(await apiJSON<UsageOverview>("/api/usage?range=" + range, "GET", undefined, "Could not load usage")) }
    catch (e) { setError(e instanceof Error ? e.message : "Could not load usage") }
    finally { setBusy(false) }
  }
  async function loadMon() {
    if (role !== "admin") return;
    try { setMon(await apiJSON<MonitoringSettings>("/api/monitoring/settings", "GET", undefined, "Could not load usage settings")) } catch { setMon(null) }
  }
  useEffect(() => { void load(); void loadMon() }, [range]);// eslint-disable-line react-hooks/exhaustive-deps
  async function saveUsage(enabled: boolean, interval?: number) {
    if (!mon) return;
    setBusy(true); setError(""); setMessage("");
    try {
      const next = await apiJSON<MonitoringSettings>("/api/monitoring/settings", "PUT", {
        enabled: mon.enabled, interval_seconds: mon.interval_seconds,
        usage_enabled: enabled, usage_interval_seconds: interval ?? mon.usage_interval_seconds,
      }, "Could not change usage collection");
      setMon(next); setMessage(enabled ? "Usage collection is on. The first sample arrives within a few minutes." : "Usage collection is off.");
      onChanged(); await load();
    } catch (e) { setError(e instanceof Error ? e.message : "Could not change usage collection") }
    finally { setBusy(false) }
  }
  async function clear() {
    if (!window.confirm("Delete every usage sample and rollup? This cannot be undone.")) return;
    setBusy(true); setError(""); setMessage("");
    try {
      const res = await apiFetch("/api/usage", "DELETE");
      if (!res.ok) { let m = "Could not delete usage data"; try { m = (await res.json()).error || m } catch { /* keep default */ } throw Error(m) }
      setMessage("Usage data deleted."); onChanged(); await load();
    } catch (e) { setError(e instanceof Error ? e.message : "Could not delete usage data") }
    finally { setBusy(false) }
  }
  if (role === "readonly") return <div className="notice">Usage is available to operators and administrators.</div>;
  return <div className="usage-page">
    <div className="table-card">
      <div className="table-meta"><span>Interface and Wi-Fi client bytes from the monitoring loop. View-only.</span><div className="tools">
        <select aria-label="Time range" className="secondary" value={range} onChange={e => setRange(e.target.value as RangeKey)}>{ranges.map(([k, l]) => <option key={k} value={k}>{l}</option>)}</select>
        <button className="secondary" onClick={() => void load()} disabled={busy}><RefreshCw size={14} /> Refresh</button>
      </div></div>
      {error && <div className="error">{error}</div>}
      {message && <div className="notice">{message}</div>}
      {!data && busy && <p className="empty-line">Loading usage…</p>}
      {data && !data.enabled && <div className="info-card blue"><BarChart3 size={20} /><div><b>Usage collection is off</b><p>OpenManage can read interface and per-client byte counters from your devices and keep hourly totals for 30 days. Nothing is changed on a device.</p>{role === "admin" && (mon ? <button className="primary" disabled={busy} onClick={() => void saveUsage(true)}>Turn on usage collection</button> : <p>Could not load the usage setting.</p>)}<span>OPT-IN</span></div></div>}
      {data && data.enabled && <>
        <div className="home-counts usage-summary">
          <div className="home-count"><strong>{formatBytes(data.totals.rx_bytes + data.totals.tx_bytes)}</strong><span>total</span></div>
          <div className="home-count"><strong>{formatBytes(data.totals.rx_bytes)}</strong><span>down</span></div>
          <div className="home-count"><strong>{formatBytes(data.totals.tx_bytes)}</strong><span>up</span></div>
          <div className="home-count"><strong>{data.samples}</strong><span>samples</span></div>
        </div>
        {data.samples === 0 && <div className="notice">Collecting data. The first sample arrives within {Math.round(data.interval_seconds / 60)} minutes.</div>}
        {data.samples > 0 && data.series.length === 0 && <div className="notice">No traffic recorded in this range yet.</div>}
        {data.last_sample_at && <p className="field-help">Last sample {new Date(data.last_sample_at).toLocaleString()}{data.collecting_since && <> · collecting since {new Date(data.collecting_since).toLocaleString()}</>}.</p>}
        {data.devices_without_samples.length > 0 && <div className="notice">No usage sample yet from: {data.devices_without_samples.join(", ")}.</div>}
        {!data.client_tracking_enabled && <div className="notice">Per-client usage needs client tracking. Interface totals are still shown. Turn client tracking on under Checks.</div>}
        {data.attribution_note && <p className="field-help">{data.attribution_note}</p>}
        <div className="audit-section"><div className="section-head"><div><h2>Traffic over time</h2><p>Hourly totals for the last {ranges.find(r => r[0] === range)?.[1]}.</p></div></div><UsageChart series={data.series} /></div>
        <div className="usage-grid">
          <div className="audit-section"><div className="section-head"><div><h2>Top devices</h2><p>Interface bytes by device.</p></div></div><Bars items={data.devices.map(d => ({ label: d.device_name, value: d.rx_bytes + d.tx_bytes }))} empty="No interface samples yet." /></div>
          <div className="audit-section"><div className="section-head"><div><h2>Top interfaces</h2><p>Radios, bridges and WAN interfaces.</p></div></div><Bars items={data.interfaces.map(i => ({ label: i.device_name + " · " + i.interface, value: i.rx_bytes + i.tx_bytes }))} empty="No interface samples yet." /></div>
        </div>
        <div className="audit-section"><div className="section-head"><div><h2>Top Wi-Fi clients</h2><p>Bytes reported by hostapd, with names from client tracking.</p></div></div>
          {data.client_tracking_enabled ? (data.clients.length ? <div className="table-scroll"><table><thead><tr><th>CLIENT</th><th>MAC</th><th>DOWN</th><th>UP</th></tr></thead><tbody>{data.clients.map(c => <tr key={c.client_id}><td><b>{c.label || c.name || "Unnamed client"}</b></td><td><code>{c.mac_hint}</code></td><td>{formatBytes(c.rx_bytes)}</td><td>{formatBytes(c.tx_bytes)}</td></tr>)}</tbody></table></div> : <p className="empty-line">No per-client samples yet.</p>) : <p className="empty-line">Per-client usage is collected only when client tracking is on.</p>}
        </div>
        {role === "admin" && mon && <div className="audit-section"><div className="section-head"><div><h2>Collection</h2><p>Usage data is view-only and kept for 30 days. Deleting it cannot be undone.</p></div></div>
          <div className="tools">
            <select aria-label="Usage interval" className="secondary" value={mon.usage_interval_seconds} onChange={e => void saveUsage(true, Number(e.target.value))} disabled={busy}><option value={60}>Every minute</option><option value={300}>Every 5 minutes</option><option value={600}>Every 10 minutes</option><option value={900}>Every 15 minutes</option><option value={1800}>Every 30 minutes</option><option value={3600}>Every hour</option></select>
            <button className="secondary" disabled={busy} onClick={() => void saveUsage(false)}>Turn off usage collection</button>
            <button className="secondary" disabled={busy} onClick={() => void clear()}><Trash2 size={14} /> Delete usage data</button>
          </div>
        </div>}
      </>}
    </div>
  </div>;
}
