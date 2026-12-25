import { useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, Lock, ShieldCheck } from "lucide-react";
import { apiJSON } from "../api";
import type { HTTPSCertPreview, HTTPSCertStatus } from "../types";
import { validateACMEForm, validateCustomCertForm } from "./httpsCertHelpers";
import {
  Button,
  Callout,
  Card,
  Field,
  Segmented,
  Select,
  StatusPill,
  TextArea,
  TextInput,
  shortTime,
} from "./ui";

// Expert-only Settings > System/Access card (L11 / docs/settings-full.md §5.8):
// "Trusted certificate" (Own certificate upload or free ACME certificate), gated on
// admin password recheck + typed device name, pinned backup, 60 s rollback, and TLS probe
// before offering "HTTPS only". Hidden in Simple mode.
export default function TrustedCertCard({ deviceId }: { deviceId: string }) {
  const [status, setStatus] = useState<HTTPSCertStatus | null>(null);
  const [tab, setTab] = useState<"custom" | "acme">("custom");
  const [certPEM, setCertPEM] = useState("");
  const [keyPEM, setKeyPEM] = useState("");
  const [domain, setDomain] = useState("");
  const [validationMethod, setValidationMethod] = useState<"webroot" | "dns">("webroot");
  const [confirmName, setConfirmName] = useState("");
  const [adminPassword, setAdminPassword] = useState("");
  const [preview, setPreview] = useState<HTTPSCertPreview | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function load() {
    setError("");
    try {
      const st = await apiJSON<HTTPSCertStatus>(
        `/api/devices/${deviceId}/https-cert`,
        "GET",
        undefined,
        "Could not load HTTPS certificate status",
      );
      setStatus(st);
      setDomain(st.acme_domain ?? "");
      if (st.acme_method === "dns" || st.acme_method === "webroot") {
        setValidationMethod(st.acme_method);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load HTTPS certificate status");
    }
  }

  useEffect(() => {
    setPreview(null);
    setCertPEM("");
    setKeyPEM("");
    setConfirmName("");
    setAdminPassword("");
    setNotice("");
    void load();
  }, [deviceId]);

  if (!status) return null;

  async function onPreviewCustom() {
    setError("");
    setNotice("");
    try {
      const p = await apiJSON<HTTPSCertPreview>(
        `/api/devices/${deviceId}/https-cert/preview`,
        "POST",
        { cert_pem: certPEM, key_pem: keyPEM },
        "Could not validate certificate and key",
      );
      setPreview(p);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not validate certificate and key");
    }
  }

  async function onApplyCustom() {
    if (!status) return;
    const v = validateCustomCertForm({
      certPEM,
      keyPEM,
      confirmName,
      adminPassword,
      deviceName: status.device_name,
    });
    if (!v.ok) {
      setError(v.error);
      return;
    }
    setBusy(true);
    setError("");
    try {
      const res = await apiJSON<{ status: HTTPSCertStatus; detail: string }>(
        `/api/devices/${deviceId}/https-cert/apply`,
        "POST",
        v.payload,
        "Could not install certificate",
      );
      setStatus(res.status);
      setKeyPEM("");
      setAdminPassword("");
      setConfirmName("");
      setPreview(null);
      setNotice(res.detail);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not install certificate");
    } finally {
      setBusy(false);
    }
  }

  async function onApplyACME(enable: boolean) {
    if (!status) return;
    const v = validateACMEForm({
      enabled: enable,
      domain,
      validationMethod,
      confirmName,
      adminPassword,
      status,
    });
    if (!v.ok) {
      setError(v.error);
      return;
    }
    setBusy(true);
    setError("");
    try {
      const res = await apiJSON<{ status: HTTPSCertStatus; detail: string }>(
        `/api/devices/${deviceId}/https-cert/acme`,
        "POST",
        v.payload,
        "Could not update ACME certificate settings",
      );
      setStatus(res.status);
      setAdminPassword("");
      setConfirmName("");
      setNotice(res.detail);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not update ACME certificate settings");
    } finally {
      setBusy(false);
    }
  }

  async function onToggleRedirect(enable: boolean) {
    setBusy(true);
    setError("");
    try {
      const res = await apiJSON<{ status: HTTPSCertStatus; detail: string }>(
        `/api/devices/${deviceId}/https-cert/redirect`,
        "POST",
        { redirect_https: enable },
        "Could not update HTTPS redirect",
      );
      setStatus(res.status);
      setNotice(res.detail);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not update HTTPS redirect");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card
      collapsible={{ id: "https-cert" }}
      icon={<Lock size={18} />}
      title="Trusted certificate (device HTTPS)"
      tone={status.expired ? "amber" : "indigo"}
      subtitle="Optional, off by default: devices keep their built-in certificate until changed. OpenManage uses SSH, so certificate changes never cut management."
    >
      <div className="ui-controls-row">
        <StatusPill tone={status.source === "self_signed" ? "mute" : "ok"}>
          Source: {status.source}
        </StatusPill>
        <StatusPill tone={status.redirect_https ? "ok" : "mute"}>
          {status.redirect_https ? "HTTPS only" : "HTTP + HTTPS"}
        </StatusPill>
        {status.not_after && (
          <StatusPill tone={status.expired ? "bad" : status.expiring_soon ? "warn" : "ok"}>
            Expires {shortTime(status.not_after)}
          </StatusPill>
        )}
      </div>

      {status.expiring_soon && (
        <Callout tone="warn" title="Certificate expires within 14 days">
          Upload a renewed certificate or check ACME renewal on this device.
        </Callout>
      )}
      {status.expired && (
        <Callout tone="warn" title="Certificate expired">
          Browsers will reject this certificate until it is replaced.
        </Callout>
      )}
      {status.busy_reason && (
        <Callout tone="warn" title="Device busy">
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

      <Segmented
        label="Certificate mode"
        value={tab}
        onChange={(v) => {
          setTab(v === "acme" ? "acme" : "custom");
          setError("");
        }}
        options={[
          { value: "custom", label: "Own certificate" },
          { value: "acme", label: "Free certificate (ACME)" },
        ]}
      />

      {tab === "custom" ? (
        <>
          <Field
            label="Certificate PEM"
            help={`Matches ${status.address}${status.hostname ? ` or ${status.hostname}` : ""}.`}
          >
            <TextArea
              value={certPEM}
              onChange={(v) => {
                setCertPEM(v);
                setPreview(null);
              }}
              placeholder="-----BEGIN CERTIFICATE-----"
              rows={4}
            />
          </Field>
          <Field
            label="Private key PEM (write-only)"
            help="Sealed in memory during install and never stored in backups, changes, or logs."
          >
            <TextArea
              value={keyPEM}
              onChange={(v) => {
                setKeyPEM(v);
                setPreview(null);
              }}
              placeholder="-----BEGIN PRIVATE KEY-----"
              rows={4}
            />
          </Field>
          <Button variant="secondary" disabled={busy} onClick={() => void onPreviewCustom()}>
            Check certificate &amp; key
          </Button>
          {preview && (
            <Callout tone="info" title="Certificate verified">
              {preview.summary}
            </Callout>
          )}
        </>
      ) : (
        <>
          {!status.acme_installed && (
            <Callout tone="info" title="ACME package required">
              Install the <code>acme</code> package on this device&apos;s Updates tab to use
              Let&apos;s Encrypt.
            </Callout>
          )}
          <div className="ui-controls-row">
            <Field label="Public DNS hostname" help="Requires a real DNS name (not .lan).">
              <TextInput
                value={domain}
                onChange={setDomain}
                placeholder="router.example.com"
                disabled={!status.acme_installed}
              />
            </Field>
            <Select
              label="Validation method"
              value={validationMethod}
              onChange={(v) => setValidationMethod(v === "dns" ? "dns" : "webroot")}
              disabled={!status.acme_installed}
              options={[
                { value: "webroot", label: "HTTP port 80 (webroot)" },
                { value: "dns", label: "DNS challenge" },
              ]}
            />
          </div>
        </>
      )}

      <div className="ui-controls-row">
        <Field label={`Type "${status.device_name}" to confirm`}>
          <TextInput
            value={confirmName}
            onChange={setConfirmName}
            placeholder={status.device_name}
          />
        </Field>
        <Field label="Your OpenManage password">
          <TextInput
            type="password"
            value={adminPassword}
            onChange={setAdminPassword}
            placeholder="Password re-check"
          />
        </Field>
      </div>

      <div className="ui-controls-row">
        {tab === "custom" ? (
          <Button
            variant="primary"
            icon={<ShieldCheck size={15} />}
            disabled={busy || !!status.busy_reason}
            busy={busy}
            onClick={() => void onApplyCustom()}
          >
            Install certificate with 60 s rollback
          </Button>
        ) : (
          <Button
            variant="primary"
            icon={<ShieldCheck size={15} />}
            disabled={busy || !status.acme_installed || !!status.busy_reason}
            busy={busy}
            onClick={() => void onApplyACME(!status.acme_enabled)}
          >
            {status.acme_enabled ? "Disable ACME" : "Save ACME settings with 60 s rollback"}
          </Button>
        )}

        <Button
          variant="secondary"
          disabled={
            busy ||
            !!status.busy_reason ||
            (!status.redirect_https &&
              !status.https_verified &&
              !status.source.match(/custom|acme/))
          }
          onClick={() => void onToggleRedirect(!status.redirect_https)}
        >
          {status.redirect_https ? "Allow HTTP + HTTPS" : "Require HTTPS only"}
        </Button>
      </div>
      {status.redirect_block_msg && !status.redirect_https && (
        <p className="muted">{status.redirect_block_msg}</p>
      )}
    </Card>
  );
}
