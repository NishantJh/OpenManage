import { focusAttr } from "../focus";
import { useCallback, useEffect, useState } from "react";
import { Check, Copy, KeyRound, Plus, QrCode, Trash2 } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { GuestPassKey } from "../types";
import type { GuestPassReadyTarget } from "./GuestPassPreview";
import { can } from "../permissions";
import {
  Button,
  Callout,
  FeatureOff,
  Field,
  Modal,
  Select,
  StatusPill,
  shortTime,
  Loading,
} from "./ui";

type TaggedKey = GuestPassKey & { deviceID: string; deviceName: string };

type CreatedPass = {
  id: string;
  device_id: string;
  section: string;
  ssid: string;
  key: string;
  expires_at: string;
  reload: string;
};

type ShownQR = {
  ssid: string;
  expiresAt: string;
  url: string;
  key?: string;
};

const LIFETIME_OPTIONS = [
  { value: "2h", label: "2 hours" },
  { value: "4h", label: "4 hours" },
  { value: "8h", label: "8 hours" },
  { value: "24h", label: "24 hours" },
  { value: "72h", label: "3 days" },
  { value: "168h", label: "7 days" },
  { value: "720h", label: "30 days" },
];

// Creates, lists, shares (QR/key in memory only), and removes temporary guest pass keys.
export default function GuestPassKeys({
  devices,
  readyTargets = [],
  refreshKey = 0,
}: {
  devices: [string, string][];
  readyTargets?: GuestPassReadyTarget[];
  refreshKey?: number;
}) {
  const [keys, setKeys] = useState<TaggedKey[] | null>(null);
  const [error, setError] = useState("");
  const [off, setOff] = useState(false);
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState("");
  const [creating, setCreating] = useState(false);
  const [lifetime, setLifetime] = useState("4h");
  const [targetIdx, setTargetIdx] = useState("0");
  const [shownQR, setShownQR] = useState<ShownQR | null>(null);
  const [copied, setCopied] = useState(false);
  const canCreate = can("create_guest_pass_key");

  const devSig = devices.map(([id, name]) => id + ":" + name).join("|");
  const load = useCallback(async () => {
    if (devices.length === 0) {
      setKeys([]);
      setOff(false);
      return;
    }
    try {
      const results = await Promise.all(
        devices.map(async ([id, name]) => {
          try {
            const d = await apiJSON<{ keys: GuestPassKey[] }>(
              "/api/devices/" + encodeURIComponent(id) + "/guest-pass-keys",
              "GET",
              undefined,
              "Could not load guest passes",
            );
            return {
              off: false,
              items: d.keys.map((k) => ({ ...k, deviceID: id, deviceName: name })),
            };
          } catch (e) {
            const m = e instanceof Error ? e.message : "";
            if (m === "not found") return { off: true, items: [] as TaggedKey[] };
            throw e;
          }
        }),
      );
      if (results.every((r) => r.off)) {
        setOff(true);
        setKeys([]);
      } else {
        setOff(false);
        setKeys(results.flatMap((r) => r.items));
      }
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load guest passes");
    }
  }, [devSig]);

  useEffect(() => {
    setKeys(null);
    setError("");
    setConfirm("");
    void load();
  }, [load, refreshKey]);

  useEffect(() => {
    const url = shownQR?.url;
    return () => {
      if (url) URL.revokeObjectURL(url);
    };
  }, [shownQR]);

  async function fetchQRUrl(deviceID: string, keyID: string): Promise<string> {
    const r = await apiFetch(
      "/api/devices/" +
        encodeURIComponent(deviceID) +
        "/guest-pass-keys/" +
        encodeURIComponent(keyID) +
        "/qr.svg",
    );
    if (!r.ok) {
      let m = "Could not load QR code";
      try {
        m = (await r.json()).error || m;
      } catch {
        /* keep default */
      }
      throw new Error(m);
    }
    const blob = await r.blob();
    return URL.createObjectURL(blob);
  }

  async function createPass() {
    const target = readyTargets[Number(targetIdx)] ?? readyTargets[0];
    if (!target) return;
    setCreating(true);
    setError("");
    setCopied(false);
    try {
      const created = await apiJSON<CreatedPass>(
        "/api/devices/" + encodeURIComponent(target.deviceId) + "/guest-pass-keys",
        "POST",
        { section: target.section, lifetime },
        "Could not create temporary guest pass",
      );
      let qrUrl = "";
      try {
        qrUrl = await fetchQRUrl(created.device_id, created.id);
      } catch {
        /* show key even if QR fetch fails */
      }
      setShownQR({
        ssid: created.ssid || target.ssid,
        expiresAt: created.expires_at,
        url: qrUrl,
        key: created.key,
      });
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not create temporary guest pass");
    } finally {
      setCreating(false);
    }
  }

  async function openQR(k: TaggedKey) {
    setBusy("qr:" + k.deviceID + ":" + k.id);
    setError("");
    setCopied(false);
    try {
      const [url, detail] = await Promise.all([
        fetchQRUrl(k.deviceID, k.id),
        apiJSON<{ key?: string }>(
          "/api/devices/" +
            encodeURIComponent(k.deviceID) +
            "/guest-pass-keys/" +
            encodeURIComponent(k.id),
          "GET",
        ).catch(() => ({ key: undefined })),
      ]);
      setShownQR({
        ssid: k.ssid || "(no name)",
        expiresAt: k.expires_at,
        url,
        key: detail.key,
      });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not open guest pass QR");
    } finally {
      setBusy("");
    }
  }

  async function copyKey(key: string) {
    try {
      await navigator.clipboard.writeText(key);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      /* clipboard may be unavailable */
    }
  }

  async function remove(k: TaggedKey) {
    setBusy(k.deviceID + ":" + k.id);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" +
          encodeURIComponent(k.deviceID) +
          "/guest-pass-keys/" +
          encodeURIComponent(k.id),
        "DELETE",
        undefined,
        "Could not remove the guest pass",
      );
      setConfirm("");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not remove the guest pass");
    } finally {
      setBusy("");
    }
  }

  if (devices.length === 0) return null;
  if (off)
    return canCreate ? (
      <FeatureOff
        title="Temporary guest passes are off"
        does="Gives a visitor their own Wi-Fi password that stops working by itself."
        needs="Turned off on the server. In .env remove OPENMANAGE_GUEST_PASS_KEYS, then restart (Docker: docker compose up -d)."
      />
    ) : null;
  const live = (keys ?? []).filter((k) => k.status === "active");
  const past = (keys ?? []).filter((k) => k.status !== "active");
  // Hide the empty keys list until the guest network is actually enabled for pass keys.
  if (readyTargets.length === 0 && (keys === null || keys.length === 0)) return null;

  const tone = (s: string) => (s === "active" ? "ok" : "warn");
  return (
    <div className="guest-pass-keys" {...focusAttr("guest_keys:" + devices[0][0])}>
      {canCreate && readyTargets.length > 0 && (
        <div className="ui-controls-row guest-pass-create-row">
          {readyTargets.length > 1 && (
            <Field label="Guest network">
              <Select
                value={targetIdx}
                onChange={setTargetIdx}
                options={readyTargets.map((t, i) => ({
                  value: String(i),
                  label: devices.length > 1 ? `${t.ssid || "(no name)"} (${t.deviceName})` : t.ssid,
                }))}
              />
            </Field>
          )}
          <Field label="Pass duration">
            <Select value={lifetime} onChange={setLifetime} options={LIFETIME_OPTIONS} />
          </Field>
          <Button
            variant="primary"
            icon={<Plus size={15} />}
            busy={creating}
            disabled={creating || busy !== ""}
            onClick={() => createPass()}
          >
            {creating ? "Creating…" : "Create temporary pass"}
          </Button>
        </div>
      )}

      {error && <Callout tone="error">{error}</Callout>}
      {keys === null && !error && (
        <small>
          <Loading />
        </small>
      )}
      {keys !== null && keys.length === 0 && readyTargets.length > 0 && (
        <Callout tone="info">
          No temporary passes yet. Create one above to give a visitor time-limited access without
          sharing your main guest Wi-Fi password.
        </Callout>
      )}
      {live.length > 0 && (
        <>
          <h3>
            <KeyRound size={14} aria-hidden="true" /> Active & recent passes
          </h3>
          <Callout tone="info">
            Removing a pass stops new joins with it. Guests already connected stay on until they
            reconnect.
          </Callout>
        </>
      )}
      {[...live, ...past].map((k) => {
        const rowKey = k.deviceID + ":" + k.id;
        return (
          <div className="guest-network-head" key={rowKey}>
            <div>
              <b>{k.ssid || "(no name)"}</b>
              <small>
                {devices.length > 1 ? k.deviceName + " · " : ""}
                {k.source === "bot" ? "Made by chat bot" : "Made in OpenManage"} · made{" "}
                {shortTime(k.created_at)} ·{" "}
                {k.status === "active"
                  ? "ends"
                  : k.status === "removed" && k.removed_at
                    ? "removed"
                    : "ended"}{" "}
                {shortTime(k.status === "removed" && k.removed_at ? k.removed_at : k.expires_at)}
              </small>
            </div>
            <StatusPill tone={tone(k.status)}>{k.status}</StatusPill>
            {k.status === "active" &&
              (confirm === rowKey ? (
                <span className="tools">
                  <Button
                    busy={busy === rowKey}
                    variant="danger"
                    size="sm"
                    disabled={busy !== ""}
                    onClick={() => remove(k)}
                  >
                    {busy === rowKey ? "Removing…" : "Yes, remove"}
                  </Button>
                  <Button
                    variant="secondary"
                    size="sm"
                    disabled={busy !== ""}
                    onClick={() => setConfirm("")}
                  >
                    Keep
                  </Button>
                </span>
              ) : (
                <span className="tools">
                  <Button
                    variant="secondary"
                    size="sm"
                    icon={<QrCode size={14} />}
                    disabled={busy !== ""}
                    onClick={() => openQR(k)}
                  >
                    Show QR
                  </Button>
                  <Button
                    variant="secondary"
                    size="sm"
                    icon={<Trash2 size={14} />}
                    disabled={busy !== ""}
                    onClick={() => setConfirm(rowKey)}
                  >
                    Remove
                  </Button>
                </span>
              ))}
          </div>
        );
      })}
      {shownQR && (
        <Modal
          title={`Temporary pass for ${shownQR.ssid}`}
          subtitle={`Valid until ${shortTime(shownQR.expiresAt)}`}
          onClose={() => setShownQR(null)}
        >
          {shownQR.url && (
            <div className="guest-pass-qr-wrap">
              <img
                src={shownQR.url}
                alt={`Guest pass QR for ${shownQR.ssid}`}
                className="guest-pass-qr-img"
              />
            </div>
          )}
          {shownQR.key && (
            <div className="ui-controls-row guest-pass-secret-row">
              <div>
                <small>Temporary password</small>
                <div>
                  <code className="guest-pass-secret-code">{shownQR.key}</code>
                </div>
              </div>
              <Button
                variant="secondary"
                size="sm"
                icon={copied ? <Check size={14} /> : <Copy size={14} />}
                onClick={() => copyKey(shownQR.key!)}
              >
                {copied ? "Copied" : "Copy"}
              </Button>
            </div>
          )}
          <div className="modal-actions">
            <Button variant="primary" onClick={() => setShownQR(null)}>
              Done
            </Button>
          </div>
        </Modal>
      )}
    </div>
  );
}
