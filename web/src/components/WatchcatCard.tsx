import { useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, RefreshCw, ShieldCheck, Undo2 } from "lucide-react";
import { apiJSON } from "../api";
import type { WatchcatPlan, WatchcatStatus } from "../types";
import ConfigDiff from "./ConfigDiff";
import { Button, Callout, Card, Checkbox, Field, StatusPill, TextInput } from "./ui";
import { validateWatchcatForm, watchcatFormFromStatus } from "./watchcatHelpers";

// Expert-only Settings > System/Services card (L19 / docs/settings-full.md §5.9):
// "Restart if the internet is gone" (watchcat). Hidden in Simple mode.
export default function WatchcatCard({ deviceId }: { deviceId: string }) {
  const [status, setStatus] = useState<WatchcatStatus | null>(null);
  const [enabled, setEnabled] = useState(false);
  const [pingHost, setPingHost] = useState("");
  const [periodMin, setPeriodMin] = useState("30");
  const [pingMin, setPingMin] = useState("1");
  const [forceSec, setForceSec] = useState("60");
  const [preview, setPreview] = useState<WatchcatPlan | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function load() {
    setError("");
    try {
      const st = await apiJSON<WatchcatStatus>(
        `/api/devices/${deviceId}/watchcat`,
        "GET",
        undefined,
        "Could not load watchcat status",
      );
      setStatus(st);
      const f = watchcatFormFromStatus(st);
      setEnabled(f.enabled);
      setPingHost(f.pingHost);
      setPeriodMin(f.periodMinutes);
      setPingMin(f.pingPeriodMinutes);
      setForceSec(f.forceDelaySeconds);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load watchcat status");
    }
  }

  useEffect(() => {
    setPreview(null);
    setNotice("");
    void load();
  }, [deviceId]);

  async function onPreview() {
    if (!status) return;
    const v = validateWatchcatForm(
      {
        enabled,
        pingHost,
        periodMinutes: periodMin,
        pingPeriodMinutes: pingMin,
        forceDelaySeconds: forceSec,
      },
      status,
    );
    if (!v.ok) {
      setError(v.error);
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const p = await apiJSON<WatchcatPlan>(
        `/api/devices/${deviceId}/watchcat/preview`,
        "POST",
        v.payload,
        "Could not preview watchcat changes",
      );
      setPreview(p);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview watchcat changes");
    } finally {
      setBusy(false);
    }
  }

  async function onApply(undo = false) {
    if (!status) return;
    const v = validateWatchcatForm(
      {
        enabled: undo ? false : enabled,
        pingHost,
        periodMinutes: periodMin,
        pingPeriodMinutes: pingMin,
        forceDelaySeconds: forceSec,
      },
      status,
    );
    if (!v.ok) {
      setError(v.error);
      return;
    }
    setBusy(true);
    setError("");
    try {
      const payload =
        !undo && preview?.guards ? { ...v.payload, guards: preview.guards } : v.payload;
      const res = await apiJSON<{ status: WatchcatStatus; detail: string }>(
        `/api/devices/${deviceId}/watchcat/${undo ? "undo" : "apply"}`,
        "POST",
        payload,
        undo ? "Could not remove watchcat" : "Could not apply watchcat",
      );
      setStatus(res.status);
      setPreview(null);
      setNotice(res.detail);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply watchcat");
    } finally {
      setBusy(false);
    }
  }

  if (!status) return null;

  return (
    <Card
      collapsible={{ id: "watchcat" }}
      icon={<RefreshCw size={18} />}
      title="Restart if the internet is gone (watchcat)"
      tone={status.tripped ? "amber" : "indigo"}
      subtitle="Off by default. Restarts this device only when it cannot ping the chosen address for at least 10 minutes, pausing automatically after 3 restarts in 24 hours."
    >
      <div className="ui-controls-row">
        <StatusPill tone={status.enabled ? "ok" : "mute"}>
          {status.enabled ? "Enabled" : "Off"}
        </StatusPill>
        <StatusPill tone={status.tripped ? "bad" : status.restarts_24h > 0 ? "warn" : "mute"}>
          {status.restarts_24h} restart{status.restarts_24h === 1 ? "" : "s"} in 24h
        </StatusPill>
      </div>

      {!status.installed && (
        <Callout tone="info" title="Package required">
          Install the <code>watchcat</code> package on this device&apos;s Updates tab before turning
          outage restarts on.
        </Callout>
      )}
      {status.block_reason && status.installed && (
        <Callout tone="warn" title="Unavailable">
          {status.block_reason}
        </Callout>
      )}
      {status.busy_reason && (
        <Callout tone="warn" title="Paused while busy">
          {status.busy_reason}
        </Callout>
      )}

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

      <Checkbox
        checked={enabled}
        onChange={(next) => {
          setEnabled(next);
          setPreview(null);
        }}
        disabled={!status.installed || busy}
        label="Restart automatically if the ping target stays unreachable"
      />

      {enabled && (
        <div className="ui-controls-row">
          <Field
            label="Ping address"
            help={
              status.role === "access_point" && !status.has_wan
                ? "Must be your router's local IP address."
                : "Gateway or public IPv4/hostname."
            }
          >
            <TextInput value={pingHost} onChange={setPingHost} placeholder="1.1.1.1" />
          </Field>
          <Field label="Wait before restart (minutes)" help="Minimum 10 minutes.">
            <TextInput value={periodMin} onChange={setPeriodMin} />
          </Field>
          <Field label="Check every (minutes)" help="1 to 15 minutes.">
            <TextInput value={pingMin} onChange={setPingMin} />
          </Field>
          <Field label="Reboot delay (seconds)" help="10 to 300 seconds.">
            <TextInput value={forceSec} onChange={setForceSec} />
          </Field>
        </div>
      )}

      <div className="ui-controls-row">
        <Button
          variant="secondary"
          disabled={busy || (!enabled && !status.enabled)}
          onClick={() => void onPreview()}
        >
          Preview watchcat change
        </Button>
        {status.enabled && (
          <Button
            variant="secondary"
            icon={<Undo2 size={15} />}
            disabled={busy || !!status.busy_reason}
            onClick={() => void onApply(true)}
          >
            Turn off &amp; remove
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
