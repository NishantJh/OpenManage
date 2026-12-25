import { useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, Network, ShieldCheck, Undo2 } from "lucide-react";
import { apiJSON } from "../api";
import type { IGMPSnoopingPlan, IGMPSnoopingStatus } from "../types";
import ConfigDiff from "./ConfigDiff";
import { Button, Callout, Card, Checkbox, Select, StatusPill } from "./ui";
import { validateIGMPPreview } from "./igmpSnoopingHelpers";

// Expert-only Settings > Network (Interfaces) card (L13 / docs/settings-full.md §5.10):
// per-bridge IGMP snooping opt-in with querier check, mDNS acknowledgement, and known issues.
export default function IGMPSnoopingCard({ deviceId }: { deviceId: string }) {
  const [status, setStatus] = useState<IGMPSnoopingStatus | null>(null);
  const [section, setSection] = useState("");
  const [enabled, setEnabled] = useState(false);
  const [querier, setQuerier] = useState(false);
  const [ackMDNS, setAckMDNS] = useState(false);
  const [preview, setPreview] = useState<IGMPSnoopingPlan | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  function selectBridge(st: IGMPSnoopingStatus, secName: string) {
    setSection(secName);
    const b = st.bridges.find((x) => x.section === secName);
    setEnabled(b?.igmp_snooping ?? false);
    setQuerier(b?.multicast_querier ?? st.role === "router");
    setAckMDNS(false);
    setPreview(null);
  }

  async function load() {
    setError("");
    try {
      const st = await apiJSON<IGMPSnoopingStatus>(
        `/api/devices/${deviceId}/igmp-snooping`,
        "GET",
        undefined,
        "Could not load IGMP snooping settings",
      );
      setStatus(st);
      if (st.bridges.length > 0) {
        selectBridge(st, st.bridges[0].section);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load IGMP snooping settings");
    }
  }

  useEffect(() => {
    setPreview(null);
    setNotice("");
    void load();
  }, [deviceId]);

  if (!status || status.bridges.length === 0) return null;

  const selectedBridge = status.bridges.find((b) => b.section === section) ?? status.bridges[0];

  async function onPreview() {
    if (!status) return;
    const v = validateIGMPPreview({
      section: selectedBridge.section,
      enabled,
      multicastQuerier: querier,
      acknowledgeMDNS: ackMDNS,
      status,
    });
    if (!v.ok) {
      setError(v.error);
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const p = await apiJSON<IGMPSnoopingPlan>(
        `/api/devices/${deviceId}/igmp-snooping/preview`,
        "POST",
        v.payload,
        "Could not preview IGMP snooping change",
      );
      setPreview(p);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview IGMP snooping change");
    } finally {
      setBusy(false);
    }
  }

  async function onApply(undo = false) {
    if (!status) return;
    const payload = undo
      ? { section: selectedBridge.section, enabled: false }
      : {
          section: selectedBridge.section,
          enabled,
          multicast_querier: querier,
          acknowledge_mdns: ackMDNS,
          ...(preview?.guards ? { guards: preview.guards } : {}),
        };
    setBusy(true);
    setError("");
    try {
      const res = await apiJSON<{ status: IGMPSnoopingStatus; detail: string }>(
        `/api/devices/${deviceId}/igmp-snooping/${undo ? "undo" : "apply"}`,
        "POST",
        payload,
        undo ? "Could not undo IGMP snooping" : "Could not apply IGMP snooping",
      );
      setStatus(res.status);
      selectBridge(res.status, selectedBridge.section);
      setNotice(res.detail);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply IGMP snooping");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card
      collapsible={{ id: "igmp" }}
      icon={<Network size={18} />}
      title="IGMP snooping (multicast bridge filtering)"
      tone={status.recommended ? "blue" : "indigo"}
      subtitle="Off by default. Sends multicast video streams only to subscribed ports."
    >
      <div className="ui-controls-row">
        <StatusPill tone={selectedBridge.igmp_snooping ? "ok" : "mute"}>
          {selectedBridge.igmp_snooping ? "Snooping on" : "Off"}
        </StatusPill>
        <StatusPill tone={status.has_querier || selectedBridge.multicast_querier ? "ok" : "warn"}>
          {status.has_querier
            ? `Querier: ${status.querier_name || "Router"}`
            : selectedBridge.multicast_querier
              ? "Local querier on"
              : "No querier active"}
        </StatusPill>
      </div>

      {status.recommended && status.recommend_reason && (
        <Callout tone="info" title="Recommended for multicast traffic">
          {status.recommend_reason}
        </Callout>
      )}

      <Callout tone="info" title="Known caveats & Wi-Fi guidance">
        {status.prefer_m2u_note}
        <ul>
          {status.known_issues.map((issue) => (
            <li key={issue}>{issue}</li>
          ))}
        </ul>
      </Callout>

      {error && (
        <Callout tone="error" icon={<AlertTriangle size={16} />}>
          {error}
        </Callout>
      )}
      {notice && (
        <Callout tone="ok" icon={<CheckCircle2 size={16} />}>
          {notice}
        </Callout>
      )}

      <Select
        label="Bridge"
        value={selectedBridge.section}
        onChange={(v) => selectBridge(status, v)}
        options={status.bridges.map((b) => ({
          value: b.section,
          label: `${b.name}${b.igmp_snooping ? " (on)" : " (off)"}`,
        }))}
      />

      <Checkbox
        checked={enabled}
        onChange={(v) => {
          setEnabled(v);
          setPreview(null);
        }}
        label={`Enable IGMP snooping on ${selectedBridge.name}`}
      />
      {enabled && (
        <Checkbox
          checked={querier}
          onChange={(v) => {
            setQuerier(v);
            setPreview(null);
          }}
          label="Act as IGMP querier on this bridge (turn on on one device per network, normally the router)"
        />
      )}
      {enabled && status.mdns_clients.length > 0 && (
        <Checkbox
          checked={ackMDNS}
          onChange={(v) => {
            setAckMDNS(v);
            setPreview(null);
          }}
          label={`I understand mDNS/AirPlay/Chromecast devices (${status.mdns_clients.slice(0, 3).join(", ")}) may stop discovering if snooping drops joins`}
        />
      )}

      <div className="ui-controls-row">
        <Button variant="secondary" disabled={busy} onClick={() => void onPreview()}>
          Preview bridge change
        </Button>
        {selectedBridge.igmp_snooping && (
          <Button
            variant="secondary"
            icon={<Undo2 size={15} />}
            disabled={busy || !!status.busy_reason}
            onClick={() => void onApply(true)}
          >
            Turn off &amp; undo
          </Button>
        )}
      </div>

      {preview && (
        <>
          <p className="muted">{preview.summary}</p>
          <ConfigDiff changes={preview.changes} />
          <Button
            variant="primary"
            icon={<ShieldCheck size={15} />}
            disabled={busy || !!status.busy_reason}
            busy={busy}
            onClick={() => void onApply(false)}
          >
            Apply with 60 s rollback
          </Button>
        </>
      )}
    </Card>
  );
}
