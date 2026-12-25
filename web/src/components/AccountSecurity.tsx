import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { apiJSON } from "../api";
import {
  Callout,
  Button,
  Field,
  Modal,
  SecretOnceCard,
  TextInput,
  shortDate,
  shortTime,
} from "./ui";

// Two-step login (TOTP, optional, off by default) and read-only API tokens. Both re-check the
// password; shown-once secrets use the one kit part.

type Status = { enabled: boolean; recovery_left: number };
type Setup = { secret: string; uri: string; qr_svg: string };

export function TwoStepModal({
  onClose,
  onDone,
}: {
  onClose: () => void;
  onDone: (m: string) => void;
}) {
  const [status, setStatus] = useState<Status | null>(null),
    [setup, setSetup] = useState<Setup | null>(null),
    [codes, setCodes] = useState<string[] | null>(null),
    [saved, setSaved] = useState(false),
    [password, setPassword] = useState(""),
    [code, setCode] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  useEffect(() => {
    apiJSON<Status>("/api/auth/totp", "GET", undefined, "Could not load two-step status")
      .then(setStatus)
      .catch((e: Error) => setError(e.message));
  }, []);
  async function run(fn: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await fn();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Something went wrong");
    } finally {
      setBusy(false);
    }
  }
  const start = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      setSetup(
        await apiJSON<Setup>("/api/auth/totp/setup", "POST", { password }, "Could not start"),
      );
      setPassword("");
    });
  };
  const enable = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      const r = await apiJSON<{ recovery_codes: string[] }>(
        "/api/auth/totp/enable",
        "POST",
        { code },
        "Could not turn on",
      );
      setCodes(r.recovery_codes);
      setCode("");
    });
  };
  const disable = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      await apiJSON("/api/auth/totp/disable", "POST", { password, code }, "Could not turn off");
      onDone("Two-step login is off.");
    });
  };
  let body;
  if (codes) {
    body = (
      <div>
        <p>
          Two-step login is on. Keep these recovery codes safe. Each works once if you lose your
          phone.
        </p>
        <SecretOnceCard
          value={codes.join("\n")}
          saved={saved}
          onSaved={setSaved}
          savedLabel="I saved the codes"
        />
        <Button variant="primary" disabled={!saved} onClick={() => onDone("Two-step login is on.")}>
          Done
        </Button>
      </div>
    );
  } else if (status?.enabled) {
    body = (
      <form className="acct-sec" onSubmit={disable}>
        <p>Two-step login is on. {status.recovery_left} recovery codes left.</p>
        <Field label="Password">
          <TextInput
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={setPassword}
          />
        </Field>
        <Field label="Code from your app, or a recovery code">
          <TextInput required value={code} onChange={setCode} autoComplete="one-time-code" />
        </Field>
        <Button type="submit" variant="danger" disabled={busy}>
          Turn off
        </Button>
      </form>
    );
  } else if (setup) {
    body = (
      <form className="acct-sec" onSubmit={enable}>
        <p>Scan this with an authenticator app, or type the key. Then enter the 6-digit code.</p>
        {setup.qr_svg && (
          <img
            className="acct-qr"
            alt="Two-step setup QR code"
            width={180}
            height={180}
            src={"data:image/svg+xml;utf8," + encodeURIComponent(setup.qr_svg)}
          />
        )}
        <code className="acct-key">{setup.secret}</code>
        <Field label="6-digit code">
          <TextInput
            required
            value={code}
            onChange={setCode}
            autoComplete="one-time-code"
            maxLength={6}
          />
        </Field>
        <Button type="submit" variant="primary" disabled={busy}>
          Turn on
        </Button>
      </form>
    );
  } else if (status) {
    body = (
      <form className="acct-sec" onSubmit={start}>
        <p>Optional. Adds a code from your phone when you sign in. Off by default.</p>
        <Field label="Password">
          <TextInput
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={setPassword}
          />
        </Field>
        <Button type="submit" variant="primary" disabled={busy}>
          Set up
        </Button>
      </form>
    );
  }
  return (
    <Modal
      title="Two-step login"
      onClose={onClose}
      action={
        <Button variant="ghost" size="sm" className="close" ariaLabel="Close" onClick={onClose}>
          ×
        </Button>
      }
    >
      {body}
      {error && <Callout tone="error">{error}</Callout>}
    </Modal>
  );
}

type Token = {
  id: string;
  name: string;
  created_at: string;
  expires_at: string;
  last_used_at: string | null;
  last_used_ip?: string | null;
};

export function ApiTokensModal({ onClose }: { onClose: () => void }) {
  const [tokens, setTokens] = useState<Token[]>([]),
    [name, setName] = useState(""),
    [days, setDays] = useState("90"),
    [password, setPassword] = useState(""),
    [code, setCode] = useState(""),
    [fresh, setFresh] = useState<string | null>(null),
    [saved, setSaved] = useState(false),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const load = () =>
    apiJSON<Token[]>("/api/api-tokens", "GET", undefined, "Could not load tokens")
      .then(setTokens)
      .catch((e: Error) => setError(e.message));
  useEffect(() => {
    void load();
  }, []);
  async function create(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const r = await apiJSON<{ token: string }>(
        "/api/api-tokens",
        "POST",
        { name, days: Number(days), password, code },
        "Could not create the token",
      );
      setFresh(r.token);
      setSaved(false);
      setName("");
      setPassword("");
      setCode("");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not create the token");
    } finally {
      setBusy(false);
    }
  }
  const [revokingId, setRevokingId] = useState("");
  async function revoke(id: string) {
    if (revokingId) return;
    setRevokingId(id);
    try {
      await apiJSON("/api/api-tokens/" + id, "DELETE", undefined, "Could not revoke");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not revoke");
    } finally {
      setRevokingId("");
    }
  }
  return (
    <Modal
      title="API tokens"
      subtitle="Read-only. Shown once. Never reach passwords or backups."
      onClose={onClose}
      action={
        <Button variant="ghost" size="sm" className="close" ariaLabel="Close" onClick={onClose}>
          ×
        </Button>
      }
    >
      {fresh && (
        <div>
          <p>
            Copy it now. It is never shown again. Send it as <code>Authorization: Bearer …</code>.
          </p>
          <SecretOnceCard
            value={fresh}
            saved={saved}
            onSaved={setSaved}
            savedLabel="I saved the token"
          />
          {saved && (
            <Button variant="secondary" onClick={() => setFresh(null)}>
              Hide
            </Button>
          )}
        </div>
      )}
      <ul className="acct-list">
        {tokens.map((t) => (
          <li key={t.id}>
            <span className="acct-list-main">
              <b>{t.name}</b>
              <small>
                Expires {shortDate(t.expires_at)} ·{" "}
                {t.last_used_at
                  ? "used " +
                    shortTime(t.last_used_at) +
                    (t.last_used_ip ? " from " + t.last_used_ip : "")
                  : "never used"}
              </small>
            </span>
            <Button
              busy={revokingId === t.id}
              variant="ghost"
              disabled={revokingId === t.id}
              onClick={() => revoke(t.id)}
            >
              {revokingId === t.id ? "Revoking…" : "Revoke"}
            </Button>
          </li>
        ))}
        {tokens.length === 0 && <li>No tokens yet.</li>}
      </ul>
      <form className="acct-sec" onSubmit={create}>
        <Field label="Name">
          <TextInput required value={name} onChange={setName} maxLength={64} />
        </Field>
        <Field label="Expires in days (1 to 365)">
          <TextInput required type="number" min={1} max={365} value={days} onChange={setDays} />
        </Field>
        <Field label="Your password">
          <TextInput
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={setPassword}
          />
        </Field>
        <Field label="Two-step code (only if you turned it on)">
          <TextInput value={code} onChange={setCode} autoComplete="one-time-code" />
        </Field>
        <Button type="submit" variant="primary" disabled={busy}>
          Create token
        </Button>
      </form>
      {error && <Callout tone="error">{error}</Callout>}
    </Modal>
  );
}
