import { LongJobProgress } from "./LongJob";
import { useCallback, useEffect, useState } from "react";
import { startPoll } from "../useApi";
import { LockKeyhole, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, SharedWifiDriftItem, SharedWifiProfile, SharedWifiRun } from "../types";
import {
  DataTable,
  Button,
  Callout,
  Card,
  Checkbox,
  Field,
  Select,
  TextInput,
  shortTime,
  useConfirm,
} from "./ui";

const bandLabel: Record<string, string> = { "2g": "2.4 GHz", "5g": "5 GHz", "6g": "6 GHz" };
const statusText: Record<string, string> = {
  previewing: "Reading devices",
  previewed: "Previewed",
  applying: "Applying",
  applied: "Done",
  partial: "Stopped part way",
  failed: "Failed",
  expired: "Expired",
  ready: "Will change",
  skipped: "Skipped",
  not_attempted: "Not changed",
  in_sync: "In sync",
  drifted: "Differs",
  no_snapshot: "No snapshot",
};

export default function SharedWifiSettings({
  devices,
  onChanged,
}: {
  devices: Device[];
  onChanged?: () => void;
}) {
  const [profiles, setProfiles] = useState<SharedWifiProfile[]>([]),
    [runs, setRuns] = useState<SharedWifiRun[]>([]),
    [drift, setDrift] = useState<SharedWifiDriftItem[]>([]);
  const [ssid, setSsid] = useState(""),
    [band, setBand] = useState("5g"),
    [encryption, setEncryption] = useState("psk2"),
    [passphrase, setPassphrase] = useState(""),
    [scope, setScope] = useState("all");
  const [preview, setPreview] = useState<SharedWifiRun | null>(null),
    [ack, setAck] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const { confirm, dialog } = useConfirm();
  const load = useCallback(async () => {
    try {
      const [p, rs, d] = await Promise.all([
        apiJSON<{ profiles: SharedWifiProfile[] }>(
          "/api/shared-wifi",
          "GET",
          undefined,
          "Could not load shared Wi-Fi networks",
        ),
        apiJSON<SharedWifiRun[]>(
          "/api/shared-wifi/runs",
          "GET",
          undefined,
          "Could not load shared Wi-Fi history",
        ),
        apiJSON<{ devices: SharedWifiDriftItem[] }>(
          "/api/shared-wifi/drift",
          "GET",
          undefined,
          "Could not read shared Wi-Fi drift",
        ),
      ]);
      setProfiles(p.profiles);
      setRuns(rs);
      setDrift(d.devices);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load shared Wi-Fi settings");
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  const refreshRuns = useCallback(async () => {
    try {
      const rs = await apiJSON<SharedWifiRun[]>(
        "/api/shared-wifi/runs",
        "GET",
        undefined,
        "Could not load shared Wi-Fi history",
      );
      setRuns(rs);
      return rs;
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load shared Wi-Fi history");
      return [] as SharedWifiRun[];
    }
  }, []);
  useEffect(() => {
    if (!runs.some((r) => r.status === "applying")) return;
    return startPoll(() => {
      void refreshRuns().then((rs) => {
        if (!rs.some((r) => r.status === "applying")) void load();
      });
    }, 3000);
  }, [runs.map((r) => r.status).join(), refreshRuns, load]);
  const known = profiles.some((p) => p.ssid === ssid.trim() && p.band === band && p.has_secret);
  const needsPassphrase = scope === "all" || !known;
  const scopeBody = (s: string) =>
    s === "all"
      ? { scope_kind: "all", scope_ref: "" }
      : s === "router" || s === "ap"
        ? { scope_kind: "role", scope_ref: s }
        : { scope_kind: "device", scope_ref: s };
  const scopeName = (p: SharedWifiProfile) =>
    p.scope_kind === "all"
      ? "All devices"
      : p.scope_kind === "role"
        ? p.scope_ref === "router"
          ? "Router"
          : "Access points"
        : (devices.find((d) => d.id === p.scope_ref)?.name ?? "One device");
  const stored = profiles.some(
    (p) =>
      p.ssid === ssid.trim() &&
      p.band === band &&
      p.encryption === encryption &&
      p.scope_kind === scopeBody(scope).scope_kind &&
      p.scope_ref === scopeBody(scope).scope_ref &&
      p.has_secret,
  );
  async function call(fn: () => Promise<unknown>, fallback: string) {
    setBusy(true);
    setError("");
    try {
      await fn();
      await load();
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : fallback);
    } finally {
      setBusy(false);
    }
  }
  const save = () =>
    call(async () => {
      await apiJSON(
        "/api/shared-wifi",
        "PUT",
        { ssid, band, encryption, passphrase, ...scopeBody(scope) },
        "Could not save the shared Wi-Fi network",
      );
      setPassphrase("");
      setPreview(null);
    }, "Could not save the shared Wi-Fi network");
  const remove = (p: SharedWifiProfile) =>
    call(
      () =>
        apiJSON(
          "/api/shared-wifi",
          "DELETE",
          { key: p.key, scope_kind: p.scope_kind, scope_ref: p.scope_ref },
          "Could not remove the shared Wi-Fi network",
        ),
      "Could not remove the shared Wi-Fi network",
    );
  async function doPreview(key: string) {
    setBusy(true);
    setError("");
    setPreview(null);
    setAck(false);
    try {
      const started = await apiJSON<SharedWifiRun>(
        "/api/shared-wifi/preview",
        "POST",
        { key },
        "Could not preview the shared Wi-Fi network",
      );
      let run = started;
      if (started.status === "previewing") {
        const sleep = (ms: number) => new Promise((res) => setTimeout(res, ms));
        for (let i = 0; i < 40 && run.status === "previewing"; i++) {
          await sleep(1500);
          run = (await refreshRuns()).find((r) => r.id === started.id) ?? run;
        }
        if (run.status === "previewing")
          throw Error("The preview is still reading devices. Check History in a moment.");
      }
      if (run.status === "failed")
        throw Error(run.detail || "The preview could not read every device");
      setPreview(run);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the shared Wi-Fi network");
    } finally {
      setBusy(false);
    }
  }
  async function doApply() {
    if (!preview) return;
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        "/api/shared-wifi/runs/" + preview.id + "/apply",
        "POST",
        { acknowledge_disconnect: ack },
        "Could not apply the shared Wi-Fi network",
      );
      setPreview(null);
      setAck(false);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the shared Wi-Fi network");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card
      collapsible={{ id: "shared-wifi" }}
      icon={<Wifi size={16} />}
      tone="violet"
      title="Shared Wi-Fi network"
      subtitle="One SSID and passphrase across every device that carries it. The passphrase is stored encrypted and never returned."
    >
      {error && <Callout tone="error">{error}</Callout>}
      <div className="ui-controls-row">
        <Field label="Network name">
          <TextInput
            value={ssid}
            onChange={setSsid}
            maxLength={32}
            placeholder="e.g. Home"
            disabled={busy}
          />
        </Field>
        <Select
          label="Band"
          value={band}
          onChange={setBand}
          disabled={busy}
          options={[
            { value: "2g", label: "2.4 GHz" },
            { value: "5g", label: "5 GHz" },
            { value: "6g", label: "6 GHz" },
          ]}
        />
        <Select
          label="Security"
          value={encryption}
          onChange={setEncryption}
          disabled={busy}
          options={[
            { value: "psk2", label: "WPA2-PSK" },
            { value: "sae", label: "WPA3-SAE" },
            { value: "sae-mixed", label: "WPA2/WPA3 mixed" },
          ]}
        />
        <Field label="Passphrase" help="Leave blank to keep the saved passphrase.">
          <TextInput
            type="password"
            autoComplete="new-password"
            value={passphrase}
            maxLength={63}
            onChange={setPassphrase}
            disabled={busy}
          />
        </Field>
        <Select
          label="Applies to"
          value={scope}
          onChange={setScope}
          disabled={busy}
          options={[
            { value: "all", label: "All devices" },
            { value: "router", label: "Router only" },
            { value: "ap", label: "Access points only" },
            ...devices.map((d) => ({ value: d.id, label: d.name + " only" })),
          ]}
        />
      </div>
      <div className="tools">
        <Button
          variant="primary"
          onClick={() => save()}
          disabled={
            busy ||
            ssid === "" ||
            (needsPassphrase && passphrase.length < 8) ||
            (stored && passphrase === "")
          }
        >
          Save network
        </Button>
      </div>
      {encryption === "sae" && (
        <Callout tone="info">
          WPA3-only stops older phones and smart-home devices that only support WPA2 from joining.
          Prefer WPA2/WPA3 mixed unless every client supports WPA3.
        </Callout>
      )}
      <small>
        <LockKeyhole size={12} /> 8 to 63 printable characters. The passphrase is never shown again;
        change it on the all-devices entry. A router- or device-scoped entry can reuse the saved
        passphrase.
      </small>
      {runs.some((r) => r.status === "applying") && (
        <LongJobProgress kind="shared_wifi_apply" active liveOnly onSettled={load} />
      )}
      {profiles.length > 0 && (
        <ul>
          {profiles.map((p) => (
            <li key={p.key + p.scope_kind + p.scope_ref}>
              {p.ssid} ({bandLabel[p.band]}) · {p.encryption} · {scopeName(p)}{" "}
              <Button variant="secondary" disabled={busy} onClick={() => doPreview(p.key)}>
                Preview
              </Button>{" "}
              <Button
                variant="secondary"
                disabled={busy}
                onClick={async () => {
                  if (
                    await confirm({
                      title: "Remove shared network?",
                      body:
                        "Remove " +
                        p.ssid +
                        " (" +
                        bandLabel[p.band] +
                        ") for " +
                        scopeName(p) +
                        "? The saved passphrase is erased and cannot be recovered.",
                      confirmLabel: "Remove network",
                      danger: true,
                    })
                  )
                    return remove(p);
                }}
              >
                Remove
              </Button>
            </li>
          ))}
        </ul>
      )}
      {preview && (
        <div className="roaming-network">
          <div className="roaming-head">
            <b>
              {preview.status === "previewed"
                ? "Preview"
                : (statusText[preview.status] ?? preview.status)}
            </b>
          </div>
          {preview.warnings.map((w) => (
            <Callout tone="info" key={w}>
              {w}
            </Callout>
          ))}
          <ul>
            {preview.entries.map((e) => (
              <li key={e.device_id}>
                {e.device_name}: {statusText[e.status] ?? e.status}
                {e.reason ? " — " + e.reason : ""}
              </li>
            ))}
          </ul>
          <Checkbox
            checked={ack}
            onChange={setAck}
            label="I understand these networks restart briefly and their clients disconnect."
          />
          <div className="tools">
            <Button
              variant="primary"
              onClick={() => doApply()}
              disabled={busy || !ack || !preview.entries.some((e) => e.status === "ready")}
            >
              Apply to devices
            </Button>
          </div>
        </div>
      )}
      {drift.length > 0 && (
        <details className="ui-check-list" open>
          <summary>Passphrase drift</summary>
          <DataTable<(typeof drift)[number]>
            rowKey={(d) => d.key + d.device_id}
            rows={drift}
            columns={[
              {
                key: "device",
                label: "Device",
                className: "ui-table-name",
                render: (d) => <span className="ui-table-name-text">{d.device_name}</span>,
              },
              {
                key: "network",
                label: "Network",
                render: (d) => (
                  <>
                    {d.ssid} ({bandLabel[d.band]})
                  </>
                ),
              },
              {
                key: "status",
                label: "Status",
                render: (d) => (
                  <>
                    {statusText[d.status] ?? d.status}
                    {d.reason ? " — " + d.reason : ""}
                  </>
                ),
              },
              {
                key: "actions",
                label: "",
                render: (d) =>
                  d.status === "drifted" ? (
                    <Button
                      variant="secondary"
                      title="This preview covers every device carrying the network"
                      onClick={() => doPreview(d.key)}
                    >
                      Preview correction
                    </Button>
                  ) : null,
              },
            ]}
          />
        </details>
      )}
      {runs.length > 0 && (
        <details className="ui-check-list">
          <summary>History</summary>
          <ul>
            {runs.slice(0, 10).map((r) => (
              <li key={r.id}>
                #{r.id} · {statusText[r.status] ?? r.status} · {shortTime(r.created_at)}
                {r.detail ? " — " + r.detail : ""}
              </li>
            ))}
          </ul>
        </details>
      )}
      {dialog}
    </Card>
  );
}
